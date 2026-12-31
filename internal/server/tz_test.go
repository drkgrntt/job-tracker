package server_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
)

// zoned is a signed-in browser whose clock says 03:00 UTC on 2 March 2030. The
// server is configured six hours west, where it is still 1 March. Neither is
// UTC, so falling back to UTC would be caught.
func zoned(t *testing.T) (client, deps.Deps) {
	t.Helper()
	d := deps.New(testutil.NewDB(t), true, time.FixedZone("west", -6*60*60))
	d.Now = func() time.Time { return time.Date(2030, 3, 2, 3, 0, 0, 0, time.UTC) }
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := do(t, app, "POST", "/login", opts{form: addUser(t, d)})
	return client{t, app, cookieFrom(res).Value}, d
}

// send is a request from a browser that reports the zone tz.
func send(t *testing.T, app *fiber.App, c client, tz, method, path string, form url.Values) string {
	t.Helper()
	o := opts{cookie: c.cookie, form: form}
	if tz != "" {
		o.headers = map[string]string{"Cookie": "tz=" + tz}
	}
	res, body := do(t, app, method, path, o)
	if res.StatusCode != 200 && res.StatusCode != 303 {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, body)
	}
	if method == "POST" {
		return res.Header.Get("Location")
	}
	return body
}

func TestTodayFollowsTheBrowserZone(t *testing.T) {
	c, _ := zoned(t)
	for i, tc := range []struct{ name, tz, today string }{
		{"valid", "Asia/Tokyo", "2030-03-02"},
		{"missing", "", "2030-03-01"},
		{"unknown", "Nope/Zone", "2030-03-01"},
		{"Local", "Local", "2030-03-01"},
		{"path", "../../etc/passwd", "2030-03-01"},
		{"too long", strings.Repeat("a", 65), "2030-03-01"},
		{"markup", "<script>", "2030-03-01"},
	} {
		field := inputTag(t, send(t, c.app, c, tc.tz, "GET", "/applications/new", nil), "applied_on")
		if !strings.Contains(field, `data-today="`+tc.today+`"`) {
			t.Errorf("%s: new form: %s", tc.name, field)
		}
		company := string(rune('A' + i))
		// Created as applied, and moved to applied later.
		created := send(t, c.app, c, tc.tz, "POST", "/applications",
			url.Values{"company": {company}, "role": {"Dev"}, "status": {"applied"}})
		moved := send(t, c.app, c, tc.tz, "POST", "/applications", url.Values{"company": {company}, "role": {"Ops"}})
		send(t, c.app, c, tc.tz, "POST", moved+"/status", url.Values{"status": {"applied"}})
		for _, where := range []string{created, moved} {
			if page := send(t, c.app, c, "", "GET", where, nil); !strings.Contains(page, "<dd>"+tc.today+"</dd>") {
				t.Errorf("%s: applied date is not %s", tc.name, tc.today)
			}
		}
	}
}

func TestFollowUpsAreLateByTheBrowserZone(t *testing.T) {
	c, _ := zoned(t)
	c.post("/applications", url.Values{"company": {"Dueco"}, "role": {"Dev"}, "status": {"applied"}, "follow_up_on": {"2030-03-01"}})
	if body := send(t, c.app, c, "Asia/Tokyo", "GET", "/", nil); !strings.Contains(body, "(late)") {
		t.Error("1 March is past in Tokyo")
	}
	if body := send(t, c.app, c, "", "GET", "/", nil); strings.Contains(body, "(late)") {
		t.Error("1 March is today in the configured zone")
	}
}

func TestTimestampsShowInTheBrowserZone(t *testing.T) {
	c, d := zoned(t)
	where := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	c.upload(where+"/pdfs", "r.pdf", []byte("%PDF-1.7\n"))
	c.post("/searches", url.Values{"name": {"Next"}})
	send(t, c.app, c, "", "POST", "/tokens", url.Values{"name": {"laptop"}})
	for _, q := range []string{
		`UPDATE application_events SET created_at = '2030-01-01 20:00:00+00'`,
		`UPDATE resume_pdfs SET created_at = '2030-01-03 20:00:00+00'`,
		`UPDATE searches SET created_at = '2030-01-05 20:00:00+00'`,
		`UPDATE searches SET ended_at = '2030-01-07 20:00:00+00' WHERE ended_at IS NOT NULL`,
		`UPDATE api_tokens SET last_used_at = '2030-01-09 20:00:00+00', expires_at = '2030-01-11 20:00:00+00'`,
	} {
		// resume_pdfs refuses changes, so its trigger is set aside.
		if strings.Contains(q, "resume_pdfs") {
			q = `ALTER TABLE resume_pdfs DISABLE TRIGGER USER; ` + q
		}
		if _, err := d.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var oldID string
	if err := d.DB.QueryRow(`SELECT id FROM searches WHERE ended_at IS NOT NULL`).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tz, path string
		want     []string
	}{
		{"Asia/Tokyo", where, []string{"2030-01-02 05:00", "2030-01-04 05:00"}},
		{"", where, []string{"2030-01-01 14:00", "2030-01-03 14:00"}},
		{"Asia/Tokyo", "/searches", []string{"2030-01-06", "2030-01-08"}},
		{"", "/searches", []string{"2030-01-05", "2030-01-07"}},
		{"Asia/Tokyo", "/?search=" + oldID, []string{"closed 2030-01-08"}},
		{"", "/?search=" + oldID, []string{"closed 2030-01-07"}},
		{"Asia/Tokyo", "/tokens", []string{"2030-01-10 05:00", "expired 2030-01-12"}},
		{"", "/tokens", []string{"2030-01-09 14:00", "expired 2030-01-11"}},
	} {
		body := send(t, c.app, c, tc.tz, "GET", tc.path, nil)
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Errorf("zone %q, %s: missing %q", tc.tz, tc.path, want)
			}
		}
	}
}
