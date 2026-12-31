package server_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
)

// inputTag is the <input> with the given id, so a test can check one field.
func inputTag(t *testing.T, body, id string) string {
	t.Helper()
	start := strings.Index(body, `<input id="`+id+`"`)
	if start < 0 {
		t.Fatalf("no input %q", id)
	}
	return body[start : start+strings.Index(body[start:], ">")]
}

func TestNewApplicationOffersTodayForAppliedOn(t *testing.T) {
	d := deps.New(testutil.NewDB(t), true, time.FixedZone("west", -6*60*60))
	// Already the 2nd in UTC, still the 1st where the user is.
	d.Now = func() time.Time { return time.Date(2030, 3, 2, 3, 0, 0, 0, time.UTC) }
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := do(t, app, "POST", "/login", opts{form: addUser(t, d)})
	c := client{t, app, cookieFrom(res).Value}

	// The status starts as "applied", so app.js fills the date as the page opens
	// from data-today.
	field := inputTag(t, c.get("/applications/new"), "applied_on")
	if !strings.Contains(field, `data-today="2030-03-01"`) || !strings.Contains(field, `value=""`) {
		t.Errorf("new form: %s", field)
	}
	if page := c.get("/applications/new"); !strings.Contains(page, `value="applied" selected`) {
		t.Error("new form does not start as applied")
	}
	// A form sent back with a mistake still offers it.
	_, body := do(t, app, "POST", "/applications", opts{cookie: c.cookie, form: url.Values{"status": {"applied"}}})
	if f := inputTag(t, body, "applied_on"); !strings.Contains(f, `data-today="2030-03-01"`) {
		t.Errorf("refused form: %s", f)
	}
	// An existing record is never filled in.
	where := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	if f := inputTag(t, c.get(where+"/edit"), "applied_on"); strings.Contains(f, "data-today") {
		t.Errorf("edit form: %s", f)
	}
}

func TestCreateFormsFocusTheMainFieldAndEditFormsDoNot(t *testing.T) {
	c := signIn(t)
	application := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	job := c.post("/jobs", url.Values{"employer": {"Old Co"}})
	c.post("/wins", url.Values{"title": {"Shipped it"}})
	win := "/wins/" + firstID(t, c.get("/wins"), `href="/wins/`)
	for _, tc := range []struct {
		path, id string
		want     bool
	}{
		{"/applications/new", "company", true},
		{application + "/edit", "company", false},
		{"/jobs/new", "employer", true},
		{job + "/edit", "employer", false},
		{"/wins/new", "title", true},
		{win + "/edit", "title", false},
	} {
		if got := strings.Contains(inputTag(t, c.get(tc.path), tc.id), "autofocus"); got != tc.want {
			t.Errorf("%s: autofocus = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestARefusedCoverLetterOrAnswerKeepsWhatWasTyped(t *testing.T) {
	c := signIn(t)
	where := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	if strings.Contains(c.get(where), "<details open") {
		t.Error("the form should start closed")
	}
	res, body := do(t, c.app, "POST", where+"/documents",
		opts{cookie: c.cookie, form: url.Values{"kind": {"answer"}, "body": {"A long answer I typed."}}})
	if res.StatusCode != 422 {
		t.Fatalf("status %d", res.StatusCode)
	}
	for _, want := range []string{"needs its question", "<details open", "A long answer I typed.</textarea>", `value="answer" selected`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestAPastJobPageStartsAWinForThatJob(t *testing.T) {
	c := signIn(t)
	job := c.post("/jobs", url.Values{"employer": {"Old Co"}})
	link := "/wins/new?past_job_id=" + idOf(job)
	c.get(job, `href="`+link+`"`)
	c.get(link, `value="`+idOf(job)+`" selected`)
}

func TestEmptyWritingPageSaysWhereToAddOne(t *testing.T) {
	c := signIn(t)
	c.get("/library", "from an application", `href="/"`)
	if strings.Contains(c.get("/library?q=nothing"), "from an application") {
		t.Error("an empty search result is not an empty library")
	}
}

func TestDeletingASearchAsksFirst(t *testing.T) {
	c := signIn(t)
	c.post("/searches", url.Values{"name": {"Oops"}})
	c.get("/searches", `data-confirm="Delete the search Oops?"`)
}

func TestSkillLinksSurvivePunctuation(t *testing.T) {
	c := signIn(t)
	c.post("/wins", url.Values{"title": {"Rewrote the engine"}, "skills": {"c++"}})
	c.get("/wins", `href="/wins?skill=c%2B%2B"`)
	c.get("/wins?skill=c%2B%2B", "Rewrote the engine")
}
