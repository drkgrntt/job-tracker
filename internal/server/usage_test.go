package server_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/drkgrntt/appkit/usage"
	"github.com/google/uuid"

	"job-tracker/internal/auth"
	"job-tracker/internal/server/deps"
)

// stored returns the names counted and the whole table as text.
func stored(t *testing.T, d deps.Deps) (names []string, dump string) {
	t.Helper()
	if err := d.Usage.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := d.DB.Query(`SELECT kind || ' ' || name, u::text FROM usage_counts u ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, row string
		if err := rows.Scan(&name, &row); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
		dump += row + "\n"
	}
	return names, dump
}

func TestUsageStoresNoIDsQueriesOrRefusedRequests(t *testing.T) {
	app, d := newApp(t)
	me := signInAs(t, app, addUserNamed(t, d, "a@example.com"))
	record := idOf(me.post("/applications", url.Values{"company": {"SecretCorp"}, "role": {"Staff"}, "status": {"applied"}}))
	token := newTokenFor(t, d, "a@example.com", true)
	// Start from nothing: setting up was itself usage.
	if err := d.Usage.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.DB.Exec(`DELETE FROM usage_counts`); err != nil {
		t.Fatal(err)
	}
	get := func(path, cookie string, want int) {
		t.Helper()
		res, _ := do(t, app, "GET", path, opts{cookie: cookie, headers: map[string]string{"User-Agent": "SecretBrowser", "X-Real-IP": "203.0.113.9"}})
		if res.StatusCode != want {
			t.Fatalf("GET %s = %d, want %d", path, res.StatusCode, want)
		}
	}
	get("/?q=SecretQuery", me.cookie, 200)
	get("/applications/"+record, me.cookie, 200)
	get("/applications/"+record+"?from=SecretQuery", me.cookie, 200)
	get("/applications/"+uuid.NewString(), me.cookie, 404)
	get("/nothing/"+record, me.cookie, 404)
	get("/static/nothing.css", me.cookie, 404)
	get("/health", me.cookie, 200)
	get("/", "", 303)
	if status, _, _ := mcpSend(t, app, "jobs_wrong", toolCall("list_skills", `{}`)); status != 401 {
		t.Fatalf("bad token: %d", status)
	}
	mcpSend(t, app, token, toolCall("list_skills", `{}`))
	mcpSend(t, app, token, toolCall("SecretToolName", `{}`))
	names, dump := stored(t, d)
	if !slices.Equal(names, []string{"page GET /", "page GET /applications/:id", "tool list_skills"}) {
		t.Fatalf("stored %q", names)
	}
	for _, secret := range []string{record, "Secret", "203.0.113.9", "?"} {
		if strings.Contains(dump, secret) {
			t.Errorf("the table holds %q:\n%s", secret, dump)
		}
	}
	var n int
	if err := d.DB.QueryRow(`SELECT sum(count) FROM usage_counts WHERE name = 'GET /applications/:id'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("detail page count %d, %v; want 2", n, err)
	}
}

func TestUsageReportShowsOnlyYourOwn(t *testing.T) {
	app, d := newApp(t)
	a := newTokenFor(t, d, "a@example.com", false)
	addUserNamed(t, d, "b@example.com")
	var aID, bID uuid.UUID
	for email, id := range map[string]*uuid.UUID{"a@example.com": &aID, "b@example.com": &bID} {
		if err := d.DB.QueryRow(`SELECT id FROM users WHERE email = $1`, email).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	d.Usage.Add(usage.Who{User: aID}, usage.Page, "GET /alpha-only")
	d.Usage.Add(usage.Who{User: bID}, usage.Page, "GET /bravo-only")
	status, body, _ := mcpSend(t, app, a, toolCall("usage_report", `{"days":7,"by_day":true}`))
	if status != 200 || !strings.Contains(body, "GET /alpha-only") || strings.Contains(body, "bravo") {
		t.Fatalf("report %d: %s", status, body)
	}
}

func TestUsageSkipsTheDemo(t *testing.T) {
	app, d := newApp(t)
	form := addUserNamed(t, d, "demo@example.com")
	if _, err := d.DB.Exec(`UPDATE users SET id = $1 WHERE email = 'demo@example.com'`, auth.DemoUserID); err != nil {
		t.Fatal(err)
	}
	signInAs(t, app, form).get("/")
	if names, _ := stored(t, d); len(names) != 0 {
		t.Fatalf("the demo was counted: %q", names)
	}
}
