package server_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// client is a signed-in browser.
type client struct {
	t      *testing.T
	app    *fiber.App
	cookie string
}

func signIn(t *testing.T) client {
	app, d := newApp(t)
	res, _ := do(t, app, "POST", "/login", opts{form: addUser(t, d)})
	return client{t, app, cookieFrom(res).Value}
}

func (c client) get(path string, want ...string) string {
	c.t.Helper()
	res, body := do(c.t, c.app, "GET", path, opts{cookie: c.cookie})
	if res.StatusCode != 200 {
		c.t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
	}
	for _, w := range want {
		if !strings.Contains(body, w) {
			c.t.Errorf("GET %s: missing %q", path, w)
		}
	}
	return body
}

// post submits a form that should succeed and returns where it redirects.
func (c client) post(path string, form url.Values) string {
	c.t.Helper()
	res, body := do(c.t, c.app, "POST", path, opts{cookie: c.cookie, form: form})
	if res.StatusCode != 303 {
		c.t.Fatalf("POST %s: %d %s", path, res.StatusCode, body)
	}
	return res.Header.Get("Location")
}

// refused submits a form that should be sent back with a message.
func (c client) refused(path string, form url.Values, message string) {
	c.t.Helper()
	res, body := do(c.t, c.app, "POST", path, opts{cookie: c.cookie, form: form})
	if res.StatusCode != 422 || !strings.Contains(body, message) {
		c.t.Errorf("POST %s: %d, want 422 with %q", path, res.StatusCode, message)
	}
}

// upload posts a file as multipart form data.
func (c client) upload(path, name string, data []byte) (status int, body string) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("pdf", name)
	part.Write(data)
	w.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", base)
	req.AddCookie(&http.Cookie{Name: "jobs_session", Value: c.cookie})
	res, err := c.app.Test(req, -1)
	if err != nil {
		c.t.Fatal(err)
	}
	b := new(bytes.Buffer)
	b.ReadFrom(res.Body)
	return res.StatusCode, b.String()
}

func idOf(path string) string { return path[strings.LastIndex(path, "/")+1:] }

func TestApplicationFromListingToResume(t *testing.T) {
	c := signIn(t)
	where := c.post("/applications", url.Values{
		"company": {"Acme"}, "role": {"Staff Engineer"}, "listing_url": {"https://acme.example/jobs/1"},
		"listing_text": {"Build the platform. Go and Postgres."}, "status": {"applied"},
	})
	if !strings.HasPrefix(where, "/applications/") {
		t.Fatalf("redirect = %q", where)
	}
	c.get(where, "Staff Engineer", "Applied", "Build the platform.", "https://acme.example/jobs/1")
	c.get("/", "Acme", "Staff Engineer")
	c.get("/?q=postgres", "Acme")
	if body := c.get("/?status=rejected"); strings.Contains(body, "Acme") {
		t.Error("status filter kept an application of another status")
	}
	// A made-up status in the address bar goes back to the list.
	if res, _ := do(t, c.app, "GET", "/?status=junk", opts{cookie: c.cookie}); res.StatusCode != 303 {
		t.Errorf("junk status: %d", res.StatusCode)
	}

	c.post(where+"/status", url.Values{"status": {"screening"}, "note": {"Call on Friday"}})
	c.get(where, "Screening", "Call on Friday")

	// The saved listing shows as read-only on the edit form, and survives an edit.
	c.get(where+"/edit", "Saved as it was")
	c.post(where, url.Values{"company": {"Acme"}, "role": {"Staff Engineer"}, "listing_text": {"Tampered"}, "notes": {"Met Sam"}})
	body := c.get(where, "Met Sam", "Build the platform.")
	if strings.Contains(body, "Tampered") {
		t.Error("the listing snapshot was changed from the form")
	}

	// Cover letters keep their headings, and the copy button holds the raw text.
	c.post(where+"/documents", url.Values{"kind": {"cover_letter"}, "body": {"## Why Acme\n\nI like **platforms**."}})
	c.post(where+"/documents", url.Values{"kind": {"answer"}, "title": {"Why this role?"}, "body": {"It fits."}})
	body = c.get(where, "<h2>Why Acme</h2>", "<strong>platforms</strong>", "Why this role?")
	if !strings.Contains(body, `data-copy="## Why Acme`) {
		t.Error("the copy button does not hold the raw markdown")
	}
	c.get("/library?q=platforms", "Cover letter", "Acme, Staff Engineer")
	c.get("/library?kind=answer", "Why this role?")

	// Resume PDFs: saved as versions, downloaded as an attachment.
	pdf := []byte("%PDF-1.7\nresume one")
	if status, body := c.upload(where+"/pdfs", "resume.pdf", pdf); status != 303 {
		t.Fatalf("upload: %d %s", status, body)
	}
	if status, _ := c.upload(where+"/pdfs", "resume2.pdf", append(pdf, '2')); status != 303 {
		t.Fatalf("second upload: %d", status)
	}
	page := c.get(where, "Version 2: resume2.pdf", "Version 1: resume.pdf")
	start := strings.Index(page, `href="/pdfs/`)
	pdfPath := page[start+len(`href="`) : start+len(`href="`)+len("/pdfs/")+36]
	res, got := do(t, c.app, "GET", pdfPath, opts{cookie: c.cookie})
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") || got == "" {
		t.Errorf("download: %d %q %q", res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"))
	}
}

func TestApplicationRefusals(t *testing.T) {
	c := signIn(t)
	c.refused("/applications", url.Values{"role": {"Dev"}}, "Company is required.")
	c.refused("/applications", url.Values{"company": {"A"}, "role": {"B"}, "listing_url": {"javascript:alert(1)"}}, "must start with http")
	c.refused("/applications", url.Values{"company": {"A"}, "role": {"B"}, "applied_on": {"soon"}}, "must be a date")
	where := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	c.refused("/applications", url.Values{"company": {"a"}, "role": {"b"}}, "already saved")
	c.refused(where+"/status", url.Values{"status": {"ghosted"}}, "Unknown status")
	c.refused(where+"/documents", url.Values{"kind": {"answer"}, "body": {"x"}}, "needs its question")
	if status, body := c.upload(where+"/pdfs", "x.pdf", []byte("not a pdf")); status != 422 || !strings.Contains(body, "not a PDF") {
		t.Errorf("non-PDF upload: %d", status)
	}
	if res, _ := do(t, c.app, "GET", "/applications/junk", opts{cookie: c.cookie}); res.StatusCode != 404 {
		t.Errorf("junk id: %d", res.StatusCode)
	}
	if res, _ := do(t, c.app, "GET", "/pdfs/00000000-0000-0000-0000-000000000001", opts{cookie: c.cookie}); res.StatusCode != 404 {
		t.Errorf("missing pdf: %d", res.StatusCode)
	}
}

func TestWinsAndPastJobs(t *testing.T) {
	c := signIn(t)
	job := c.post("/jobs", url.Values{"employer": {"Old Co"}, "title": {"Senior dev"}, "pros": {"Great team"}, "cons": {"No growth"},
		"started_on": {"2019-01-01"}, "ended_on": {"2022-06-30"}})
	c.get(job, "Old Co", "Great team", "No growth", "2022-06-30")
	c.post("/wins", url.Values{"title": {"Cut deploys to 5 minutes"}, "story": {"Moved CI to caching."},
		"skills": {"CI/CD, Go"}, "past_job_id": {idOf(job)}})
	c.get("/wins", "Cut deploys to 5 minutes", "Old Co", "ci/cd, go")
	c.get("/wins?skill=go", "Cut deploys")
	if body := c.get("/wins?skill=rust"); strings.Contains(body, "Cut deploys") {
		t.Error("skill filter kept a win without the skill")
	}
	c.get(job, "Cut deploys to 5 minutes")
	c.get("/jobs?q=growth", "Old Co")
	c.refused("/jobs", url.Values{"employer": {""}}, "Employer is required.")
	c.refused("/jobs", url.Values{"employer": {"X"}, "started_on": {"later"}}, "must be a date")
	c.refused("/wins", url.Values{"title": {"x"}, "past_job_id": {"not-an-id"}}, "Pick an entry")
}

func TestPastedHTMLInWritingIsNotRendered(t *testing.T) {
	c := signIn(t)
	where := c.post("/applications", url.Values{"company": {"A"}, "role": {"B"}})
	c.post(where+"/documents", url.Values{"kind": {"cover_letter"},
		"body": {"Hello <script>alert(1)</script> <img src=x onerror=alert(2)>\n\n[click](javascript:alert(3))"}})
	body := c.get(where, "Hello")
	for _, bad := range []string{"<script>alert(1)", "<img src=x", `href="javascript:`} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
}

func TestFollowUpsShowOnTheFormDetailAndHomePage(t *testing.T) {
	c := signIn(t)
	// The test clock decides what "due" means, so use a date far in the past.
	path := c.post("/applications", url.Values{
		"company": {"Dueco"}, "role": {"Dev"}, "status": {"applied"},
		"follow_up_on": {"2000-01-02"}, "contact": {"Pat Recruiter"}, "priority": {"hot"},
	})
	c.post("/applications", url.Values{"company": {"Quietco"}, "role": {"Dev"}, "status": {"applied"}, "priority": {"cold"}})
	c.get(path, "Pat Recruiter", "2000-01-02", "Hot")
	c.get(path+"/edit", `value="Pat Recruiter"`, `value="2000-01-02"`, `value="hot" selected`)

	home := c.get("/", "Follow up", "Pat Recruiter", "(late)")
	if strings.Count(home, "Dueco") < 2 {
		t.Errorf("Dueco should be in the due list and the table")
	}
	hot := c.get("/?priority=hot")
	if !strings.Contains(hot, "Dueco") || strings.Contains(hot, "Quietco") {
		t.Errorf("priority filter did not narrow the list")
	}
	c.get("/?sort=priority")
	c.refused(path, url.Values{"company": {"Dueco"}, "role": {"Dev"}, "priority": {"urgent"}}, "Priority must be")
	c.refused(path, url.Values{"company": {"Dueco"}, "role": {"Dev"}, "follow_up_on": {"soon"}}, "Follow up on must be a date")
}

func TestSearchesKeepOldApplicationsAndStartClean(t *testing.T) {
	c := signIn(t)
	appPath := c.post("/applications", url.Values{"company": {"Oldco"}, "role": {"Dev"}, "status": {"applied"}})
	home := c.get("/", "Oldco", "My job search")
	oldID := firstID(t, c.get("/searches"), "/?search=")

	c.post("/searches", url.Values{"name": {"Spring 2030"}})
	fresh := c.get("/", "Spring 2030")
	if strings.Contains(fresh, "Oldco") {
		t.Error("the new search still shows the old application")
	}
	_ = home
	// The old search is still there, marked closed, with a pointer back to the active one.
	old := c.get("/?search="+oldID, "Oldco", "closed", "New applications go into")
	if !strings.Contains(old, "My job search") {
		t.Error("closed search lost its name")
	}
	c.get(appPath, "Oldco")
	// Writing search shows which search a letter came from.
	c.post(appPath+"/documents", url.Values{"kind": {"cover_letter"}, "body": {"Hello from the first round."}})
	c.get("/library?q=first+round", "My job search")

	c.post("/applications", url.Values{"company": {"Newco"}, "role": {"Dev"}, "status": {"applied"}})
	c.get("/", "Newco")
	if strings.Contains(c.get("/?search="+oldID), "Newco") {
		t.Error("a new application landed in the closed search")
	}

	c.post("/searches/"+oldID, url.Values{"name": {"Fall 2026"}})
	c.get("/searches", "Fall 2026", "Spring 2030")
	c.refused("/searches", url.Values{"name": {" "}}, "Name is required")
	// A made-up or malformed search id never crashes the home page.
	res, _ := do(t, c.app, "GET", "/?search=nope", opts{cookie: c.cookie})
	if res.StatusCode != 303 {
		t.Errorf("malformed search id: %d", res.StatusCode)
	}
	res, _ = do(t, c.app, "GET", "/?search=00000000-0000-0000-0000-000000000001", opts{cookie: c.cookie})
	if res.StatusCode != 404 {
		t.Errorf("unknown search id: %d", res.StatusCode)
	}
}

func TestAMistakenSearchCanBeUndoneOnTheSearchesPage(t *testing.T) {
	c := signIn(t)
	c.post("/applications", url.Values{"company": {"Keepco"}, "role": {"Dev"}, "status": {"applied"}})
	oldID := firstID(t, c.get("/searches"), "/?search=")
	c.post("/searches", url.Values{"name": {"Oops"}})
	if strings.Contains(c.get("/"), "Keepco") {
		t.Fatal("the new search should be empty")
	}
	// Make the old one active again.
	c.post("/searches/"+oldID+"/activate", nil)
	c.get("/", "Keepco")
	// Delete the empty one; one with applications is refused with a message.
	page := c.get("/searches")
	oopsID := firstID(t, page[strings.Index(page, "Oops"):], "/searches/")
	c.post("/searches/"+oopsID+"/delete", nil)
	if strings.Contains(c.get("/searches"), "Oops") {
		t.Error("the empty search was not deleted")
	}
	c.refused("/searches/"+oldID+"/delete", nil, "Only an empty search")
}
