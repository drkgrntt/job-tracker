package server_test

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// Two signed-in users on one server. A owns data; B asks for it by id.

const (
	otherCompany = "AcmeSecretCorp"
	otherLetter  = "SecretCoverLetterText"
	otherJob     = "SecretOldEmployer"
	otherWin     = "SecretWinTitle"
	otherNotes   = "SecretPrivateNotes"
)

type tenants struct {
	app  *fiber.App
	a, b client
	ids  map[string]string // application, document, pdf, win, job, token
}

func signInAs(t *testing.T, app *fiber.App, form url.Values) client {
	t.Helper()
	res, _ := do(t, app, "POST", "/login", opts{form: form})
	c := cookieFrom(res)
	if c == nil {
		t.Fatalf("login failed for %s: %d", form.Get("email"), res.StatusCode)
	}
	return client{t, app, c.Value}
}

var uuidRE = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// firstID is the first id in the page that follows prefix.
func firstID(t *testing.T, page, prefix string) string {
	t.Helper()
	i := strings.Index(page, prefix)
	if i < 0 {
		t.Fatalf("no %q on the page", prefix)
	}
	return uuidRE.FindString(page[i:])
}

func newTenants(t *testing.T) tenants {
	t.Helper()
	app, d := newApp(t)
	x := tenants{app: app, ids: map[string]string{}}
	x.a = signInAs(t, app, addUserNamed(t, d, "a@example.com"))
	x.b = signInAs(t, app, addUserNamed(t, d, "b@example.com"))

	appPath := x.a.post("/applications", url.Values{
		"company": {otherCompany}, "role": {"Staff"}, "listing_url": {"https://acme.example/1"},
		"listing_text": {"The listing as saved."}, "notes": {otherNotes}, "status": {"applied"},
	})
	x.ids["application"] = idOf(appPath)
	x.ids["search"] = firstID(t, x.a.get("/searches"), "/?search=")
	x.a.post(appPath+"/documents", url.Values{"kind": {"cover_letter"}, "body": {otherLetter}})
	if s, body := x.a.upload(appPath+"/pdfs", "resume.pdf", []byte("%PDF-1.7 mine")); s != 303 {
		t.Fatalf("upload: %d %s", s, body)
	}
	page := x.a.get(appPath)
	x.ids["document"] = firstID(t, page, "/documents/")
	x.ids["pdf"] = firstID(t, page, "/pdfs/")
	x.ids["job"] = idOf(x.a.post("/jobs", url.Values{"employer": {otherJob}, "pros": {"good"}}))
	x.a.post("/wins", url.Values{"title": {otherWin}, "skills": {"go"}, "past_job_id": {x.ids["job"]}})
	x.ids["win"] = firstID(t, x.a.get("/wins"), "/wins/")
	// Creating a token answers with the page that shows it once, not a redirect.
	if res, _ := do(t, app, "POST", "/tokens", opts{cookie: x.a.cookie, form: url.Values{"name": {"mine"}}}); res.StatusCode != 200 {
		t.Fatalf("create token: %d", res.StatusCode)
	}
	x.ids["token"] = firstID(t, x.a.get("/tokens"), "/tokens/")
	return x
}

// kind of record each route's :id names, by the first path segment.
var routeKind = map[string]string{
	"applications": "application", "documents": "document", "pdfs": "pdf",
	"wins": "win", "jobs": "job", "tokens": "token", "searches": "search",
}

// byIDRoutes lists every route that takes an id, with a form that would work
// for the owner. A new route with an id fails TestEveryRouteWithAnIDIsChecked
// until it is added here.
var byIDRoutes = map[string]url.Values{
	"GET /applications/:id":            nil,
	"GET /applications/:id/edit":       nil,
	"POST /searches/:id":               {"name": {"planted"}},
	"POST /searches/:id/activate":      nil,
	"POST /searches/:id/delete":        nil,
	"POST /applications/:id":           {"company": {"Evil"}, "role": {"Evil"}, "notes": {"planted"}},
	"POST /applications/:id/status":    {"status": {"rejected"}, "note": {"planted"}},
	"POST /applications/:id/documents": {"kind": {"cover_letter"}, "body": {"planted"}},
	"POST /applications/:id/pdfs":      nil, // multipart, sent separately
	"GET /documents/:id/edit":          nil,
	"POST /documents/:id":              {"kind": {"cover_letter"}, "body": {"planted"}},
	"GET /pdfs/:id":                    nil,
	"GET /wins/:id/edit":               nil,
	"POST /wins/:id":                   {"title": {"planted"}},
	"GET /jobs/:id":                    nil,
	"GET /jobs/:id/edit":               nil,
	"POST /jobs/:id":                   {"employer": {"planted"}},
	"GET /tokens/:id/revoke":           nil,
	"POST /tokens/:id/revoke":          nil,
	// Nobody in the fixture has this id; TestOAuthSettingsAndDisconnect tries
	// another user's real one.
	"POST /settings/connected-apps/:id/revoke": nil,
}

func routeKey(r fiber.Route) string { return r.Method + " " + r.Path }

func TestEveryRouteWithAnIDIsChecked(t *testing.T) {
	app, _ := newApp(t)
	seen := 0
	for _, r := range app.GetRoutes(true) {
		if r.Method == "HEAD" || !strings.Contains(r.Path, ":id") {
			continue
		}
		seen++
		if _, ok := byIDRoutes[routeKey(r)]; !ok {
			t.Errorf("%s takes an id but has no cross-tenant check: add it to byIDRoutes", routeKey(r))
		}
	}
	for key := range byIDRoutes {
		found := false
		for _, r := range app.GetRoutes(true) {
			found = found || routeKey(r) == key
		}
		if !found {
			t.Errorf("byIDRoutes names a route that does not exist: %s", key)
		}
	}
	if seen < 12 {
		t.Errorf("only %d routes with an id found", seen)
	}
}

func (x tenants) hit(c client, key string) (status int) {
	x.ids["_"] = ""
	method, path, _ := strings.Cut(key, " ")
	seg := strings.Split(strings.TrimPrefix(path, "/"), "/")[0]
	id := x.ids[routeKind[seg]]
	path = strings.Replace(path, ":id", id, 1)
	if key == "POST /applications/:id/pdfs" {
		s, _ := c.upload(path, "evil.pdf", []byte("%PDF-1.7 planted"))
		return s
	}
	res, _ := do(c.t, c.app, method, path, opts{cookie: c.cookie, form: byIDRoutes[key]})
	return res.StatusCode
}

func TestAnotherUserGetsNotFoundOnEveryRouteWithAnID(t *testing.T) {
	x := newTenants(t)
	for key := range byIDRoutes {
		if got := x.hit(x.b, key); got != 404 {
			t.Errorf("B: %s = %d, want 404", key, got)
		}
	}

	// B's own pages hold none of A's data. The searches use part of A's words,
	// because a search box shows back what was typed.
	for _, path := range []string{"/", "/?q=SecretCorp", "/library", "/library?q=CoverLetterText", "/wins",
		"/wins?skill=go", "/jobs", "/jobs?q=OldEmployer", "/tokens", "/applications/new", "/wins/new"} {
		body := x.b.get(path)
		for _, s := range []string{otherCompany, otherLetter, otherJob, otherWin, otherNotes, x.ids["application"], x.ids["token"]} {
			if strings.Contains(body, s) {
				t.Errorf("B's %s shows %q", path, s)
			}
		}
	}

	// B cannot hang a win on A's past job.
	x.b.refused("/wins", url.Values{"title": {"borrowed"}, "past_job_id": {x.ids["job"]}}, "")

	// A's data is untouched.
	page := x.a.get("/applications/" + x.ids["application"])
	for _, want := range []string{otherCompany, otherNotes, otherLetter, "Applied", "resume.pdf"} {
		if !strings.Contains(page, want) {
			t.Errorf("A's application lost %q", want)
		}
	}
	for _, bad := range []string{"planted", "Evil", "evil.pdf"} {
		if strings.Contains(page, bad) {
			t.Errorf("A's application now has %q", bad)
		}
	}
	if body := x.a.get("/jobs/" + x.ids["job"]); strings.Contains(body, "planted") || !strings.Contains(body, otherJob) {
		t.Error("A's past job changed")
	}
	if body := x.a.get("/wins"); strings.Contains(body, "planted") || strings.Contains(body, "borrowed") || !strings.Contains(body, otherWin) {
		t.Error("A's wins changed")
	}
	if body := x.a.get("/tokens"); strings.Contains(body, "Revoked") {
		t.Error("A's token was revoked by B")
	}

	// The same requests work for the owner, so the 404s above were about B.
	for key := range byIDRoutes {
		if strings.HasSuffix(key, "/revoke") && strings.HasPrefix(key, "POST") {
			continue // last, below
		}
		if got := x.hit(x.a, key); got == 404 || got >= 500 {
			t.Errorf("A: %s = %d, want a working route", key, got)
		}
	}
	if got := x.hit(x.a, "POST /tokens/:id/revoke"); got != 303 {
		t.Errorf("A revokes own token: %d", got)
	}
}

func TestResettingOneAccountLeavesTheOthersAlone(t *testing.T) {
	app, d := newApp(t)
	addUserNamed(t, d, "a@example.com")
	b := addUserNamed(t, d, "b@example.com")
	bToken := newTokenFor(t, d, "b@example.com", true)
	bClient := signInAs(t, app, b)

	addUserNamed(t, d, "a@example.com") // a password reset for A only
	bClient.get("/")
	if _, err := connect(t, listen(t, app), bToken); err != nil {
		t.Errorf("B's token stopped working after A's reset: %v", err)
	}
}

// ---- MCP ----

// notFound is what an MCP tool says for a record that is not the caller's.
const notFound = "not found"

// linkGone is what a tool says when a row points at a parent that is not the
// caller's: the composite foreign key refuses it (AGENTS.md rule 5).
const linkGone = "That linked record no longer exists."

func TestMCPTokensOnlyReachTheirOwnersData(t *testing.T) {
	app, d := newApp(t)
	addUserNamed(t, d, "a@example.com")
	addUserNamed(t, d, "b@example.com")
	endpoint := listen(t, app)
	a, err := connect(t, endpoint, newTokenFor(t, d, "a@example.com", true))
	if err != nil {
		t.Fatal(err)
	}
	b, err := connect(t, endpoint, newTokenFor(t, d, "b@example.com", true))
	if err != nil {
		t.Fatal(err)
	}
	id := func(tool string, args map[string]any) string { return must(t, a, tool, args)["id"].(string) }
	job := id("save_past_job", map[string]any{"employer": otherJob, "pros": "good"})
	win := id("save_win", map[string]any{"title": otherWin, "past_job_id": job, "skills": []string{"go"}})
	appID := id("save_application", map[string]any{
		"company": otherCompany, "role": "Staff", "listing_url": "https://acme.example/1",
		"listing_text": "The listing.", "notes": otherNotes, "status": "applied",
	})
	doc := id("save_document", map[string]any{"application_id": appID, "kind": "cover_letter", "body": otherLetter})
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 mine"))
	must(t, a, "attach_resume_pdf", map[string]any{"application_id": appID, "filename": "resume.pdf", "content_base64": pdf})

	// Each tool, as B, aimed at A's records. refused: must fail with exactly
	// "not found", so A's ids look like they don't exist (AGENTS.md rule 4), not
	// with some unrelated error. empty: must succeed and show none of A's text.
	type check struct {
		refused bool
		args    map[string]any
	}
	checks := map[string]check{
		"get_application":        {true, map[string]any{"id": appID}},
		"set_application_status": {true, map[string]any{"id": appID, "status": "rejected"}},
		"save_application":       {true, map[string]any{"id": appID, "company": "Evil", "notes": "planted"}},
		"update_application":     {true, map[string]any{"id": appID, "notes": "planted", "notes_mode": "append", "priority": "hot"}},
		"save_document":          {true, map[string]any{"id": doc, "body": "planted"}},
		"attach_resume_pdf":      {true, map[string]any{"application_id": appID, "filename": "evil.pdf", "content_base64": pdf}},
		"get_resume_upload_url":  {true, map[string]any{"application_id": appID}},
		"save_past_job":          {true, map[string]any{"id": job, "employer": "Evil"}},
		"save_win":               {true, map[string]any{"id": win, "title": "Evil"}},
		"search_applications":    {false, map[string]any{"query": "SecretCorp"}},
		"search_documents":       {false, map[string]any{"query": "CoverLetterText"}},
		"search_wins":            {false, map[string]any{"query": "WinTitle"}},
		"list_past_jobs":         {false, map[string]any{}},
		"list_skills":            {false, map[string]any{}},
		"list_searches":          {false, map[string]any{}},
		"usage_report":           {false, map[string]any{}},
		"start_search":           {false, map[string]any{"name": "B's round"}},
	}
	for _, name := range toolNames(t, b) {
		if _, ok := checks[name]; !ok {
			t.Errorf("tool %s has no cross-tenant check: add it to checks", name)
		}
	}
	for name := range checks {
		if !slices.Contains(toolNames(t, b), name) {
			t.Errorf("checks names a tool that does not exist: %s", name)
		}
	}
	// Asking for A's search by id is refused, and B starting one leaves A's alone.
	aSearch := must(t, a, "list_searches", map[string]any{})["searches"].([]any)[0].(map[string]any)["id"].(string)
	if out, msg := call(t, b, "search_applications", map[string]any{"search": aSearch}); msg != notFound {
		t.Errorf("B reading A's search by id: want %q, got %q (%v)", notFound, msg, out)
	}
	for name, c := range checks {
		out, msg := call(t, b, name, c.args)
		if c.refused {
			if msg != notFound {
				t.Errorf("B: %s on A's record: want error %q, got %q (%v)", name, notFound, msg, out)
			}
			continue
		}
		if msg != "" {
			t.Errorf("B: %s failed: %s", name, msg)
		}
		text, _ := json.Marshal(out)
		for _, s := range []string{otherCompany, otherLetter, otherJob, otherWin, otherNotes, `"go"`} {
			if strings.Contains(string(text), s) {
				t.Errorf("B: %s shows %q: %s", name, s, text)
			}
		}
	}
	// A win cannot point at another user's past job, and a new document cannot
	// be put on another user's application.
	if _, msg := call(t, b, "save_win", map[string]any{"title": "borrowed", "past_job_id": job}); msg != linkGone {
		t.Errorf("B saving a win under A's past job: want %q, got %q", linkGone, msg)
	}
	if _, msg := call(t, b, "save_document", map[string]any{"application_id": appID, "kind": "cover_letter", "body": "planted"}); msg != notFound {
		t.Errorf("B saving a document on A's application: want %q, got %q", notFound, msg)
	}

	// A's records are as they were, and the same calls work for A.
	got, _ := json.Marshal(must(t, a, "get_application", map[string]any{"id": appID}))
	for _, want := range []string{otherCompany, otherNotes, otherLetter, `"applied"`, "resume.pdf"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("A's application lost %q: %s", want, got)
		}
	}
	for _, bad := range []string{"planted", "Evil", "evil.pdf", "rejected", "borrowed"} {
		if strings.Contains(string(got), bad) {
			t.Errorf("A's application now has %q", bad)
		}
	}
	must(t, a, "set_application_status", map[string]any{"id": appID, "status": "screening"})
	must(t, a, "save_win", map[string]any{"id": win, "title": otherWin + " 2"})
}
