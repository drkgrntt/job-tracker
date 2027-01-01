package server_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
)

// listen serves the real app on loopback so the SDK client can reach it.
func listen(t *testing.T, app *fiber.App) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go app.Listener(ln)                                        //nolint:errcheck // ends at shutdown
	t.Cleanup(func() { app.ShutdownWithTimeout(time.Second) }) //nolint:errcheck
	return "http://" + ln.Addr().String() + "/mcp"
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, endpoint, token string) (*sdk.ClientSession, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	s, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: bearer(token)}, MaxRetries: -1}, nil)
	if err == nil {
		t.Cleanup(func() { s.Close() })
	}
	return s, err
}

func newToken(t *testing.T, d deps.Deps, canWrite bool) string {
	return newTokenFor(t, d, "a@b.co", canWrite)
}

// newTokenFor makes a token that belongs to an existing account.
func newTokenFor(t *testing.T, d deps.Deps, email string, canWrite bool) string {
	t.Helper()
	var n int
	if err := d.DB.QueryRow(`SELECT count(*) FROM users WHERE lower(email) = lower($1)`, email).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 { // a first token implies the account; a reset would revoke older tokens
		addUserNamed(t, d, email)
	}

	secret, err := apitokens.Create(ctxFor(t, d, email), d.DB, "test", canWrite, d.Now())
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

// call runs a tool and returns its JSON, or the error text.
func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if res.IsError {
		return nil, text
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v in %s", name, err, text)
	}
	return out, ""
}

func must(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	out, msg := call(t, s, name, args)
	if msg != "" {
		t.Fatalf("%s: %s", name, msg)
	}
	return out
}

func items(out map[string]any) []any { return out["items"].([]any) }

func toolNames(t *testing.T, s *sdk.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

var writeTools = []string{"start_search", "save_application", "update_application", "set_application_status", "save_document", "attach_resume_pdf", "get_resume_upload_url",
	"save_past_job", "save_win"}

func TestMCPReadOnlyToken(t *testing.T) {
	app, d := newApp(t)
	addUser(t, d)
	appID, err := applications.Create(ctxFor(t, d, "a@b.co"), d.DB, applications.Input{Company: "Acme", Role: "Dev"}, "", dates.Date{})
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listen(t, app)
	s, err := connect(t, endpoint, newToken(t, d, false))
	if err != nil {
		t.Fatal(err)
	}
	names := toolNames(t, s)
	for _, n := range writeTools {
		if slices.Contains(names, n) {
			t.Errorf("read-only token is offered %s", n)
		}
		if _, msg := call(t, s, n, map[string]any{"company": "x", "role": "x", "id": appID.String()}); msg == "" {
			t.Errorf("read-only token ran %s", n)
		}
	}
	var rows int
	if err := d.DB.QueryRow(`SELECT count(*) FROM applications`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("read-only token wrote: %d %v", rows, err)
	}
	must(t, s, "search_applications", map[string]any{})

	// Revocation bites on the next request.
	if _, err := d.DB.Exec(`UPDATE api_tokens SET revoked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, msg := call(t, s, "search_applications", map[string]any{}); msg == "" {
		t.Error("revoked token still works")
	}
	for _, token := range []string{"", "jobs_wrong"} {
		if _, err := connect(t, endpoint, token); err == nil {
			t.Errorf("connected with %q", token)
		}
	}
}

func TestMCPManagesTheTracker(t *testing.T) {
	app, d := newApp(t)
	s, err := connect(t, listen(t, app), newToken(t, d, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range writeTools {
		if !slices.Contains(toolNames(t, s), n) {
			t.Errorf("missing %s", n)
		}
	}
	id := func(tool string, args map[string]any) string { return must(t, s, tool, args)["id"].(string) }

	job := id("save_past_job", map[string]any{"employer": "Old Co", "pros": "Great team", "cons": "No growth"})
	win := id("save_win", map[string]any{"title": "Cut deploys to 5 minutes", "past_job_id": job, "skills": []string{"CI/CD", "Go"}})
	appID := id("save_application", map[string]any{
		"company": "Acme", "role": "Staff Engineer", "listing_url": "https://acme.example/1",
		"listing_text": "Build the platform.", "status": "applied",
	})
	letter := id("save_document", map[string]any{"application_id": appID, "kind": "cover_letter", "body": "## Why Acme\n\nI like platforms."})
	id("save_document", map[string]any{"application_id": appID, "kind": "answer", "title": "Why us?", "body": "The mission."})
	must(t, s, "set_application_status", map[string]any{"id": appID, "status": "screening", "note": "Call Friday"})
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 resume"))
	must(t, s, "attach_resume_pdf", map[string]any{"application_id": appID, "filename": "resume.pdf", "content_base64": pdf})
	must(t, s, "attach_resume_pdf", map[string]any{"application_id": appID, "filename": "resume2.pdf", "content_base64": pdf})

	// Fields left out of an update are kept; "" clears.
	must(t, s, "save_application", map[string]any{"id": appID, "notes": "Referred by Sam", "pay_note": "$200k"})
	must(t, s, "save_application", map[string]any{"id": appID, "pay_note": ""})
	must(t, s, "save_application", map[string]any{"id": appID, "follow_up_on": "2027-01-05", "contact": "Sam Lee", "priority": "warm"})
	// A later update that leaves them out keeps them.
	must(t, s, "save_application", map[string]any{"id": appID, "notes": "Referred by Sam"})
	if n := len(items(must(t, s, "search_applications", map[string]any{"follow_up_by": "2027-01-05", "priority": "warm"}))); n != 1 {
		t.Errorf("due warm: %d", n)
	}
	if n := len(items(must(t, s, "search_applications", map[string]any{"follow_up_by": "2027-01-04"}))); n != 0 {
		t.Errorf("not yet due: %d", n)
	}
	// update_application adds to the notes, keeps what it isn't given, and logs the edit.
	must(t, s, "update_application", map[string]any{"id": appID, "notes": "Intro call booked.", "notes_mode": "append", "priority": "hot", "follow_up_on": ""})
	cur := must(t, s, "get_application", map[string]any{"id": appID})
	curText, _ := json.Marshal(cur)
	for _, want := range []string{"Referred by Sam\\n\\nIntro call booked.", `"hot"`, "Sam Lee", "Edited: notes (added to), priority, follow-up date"} {
		if !strings.Contains(string(curText), want) {
			t.Errorf("after update_application, missing %q in %s", want, curText)
		}
	}
	must(t, s, "update_application", map[string]any{"id": appID, "notes": "Rewritten.", "notes_mode": "replace"})
	must(t, s, "update_application", map[string]any{"id": appID, "notes": "Referred by Sam", "notes_mode": "replace", "priority": "warm", "follow_up_on": "2027-01-05"})
	must(t, s, "save_document", map[string]any{"id": letter, "body": "## Why Acme\n\nI really like platforms."})
	must(t, s, "save_win", map[string]any{"id": win, "story": "Moved CI to caching."})

	got := must(t, s, "get_application", map[string]any{"id": appID})
	text, _ := json.Marshal(got)
	for _, want := range []string{`"Acme"`, `"screening"`, "Build the platform.", "Referred by Sam", "Call Friday",
		"I really like platforms.", `"Why us?"`, "Sam Lee", `"warm"`, "2027-01-05", `"version":2`, `"resume2.pdf"`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("application is missing %s: %s", want, text)
		}
	}
	if strings.Contains(string(text), "$200k") {
		t.Errorf("cleared pay note is still there: %s", text)
	}
	if strings.Contains(string(text), "JVBER") || strings.Contains(string(text), "%PDF") {
		t.Errorf("get_application returned PDF contents: %s", text)
	}

	if n := len(items(must(t, s, "search_applications", map[string]any{"status": "screening"}))); n != 1 {
		t.Errorf("screening: %d", n)
	}
	if n := len(items(must(t, s, "search_applications", map[string]any{"status": "offer"}))); n != 0 {
		t.Errorf("offer: %d", n)
	}
	if n := len(items(must(t, s, "search_documents", map[string]any{"query": "mission", "kind": "answer"}))); n != 1 {
		t.Errorf("answers about mission: %d", n)
	}
	wins := items(must(t, s, "search_wins", map[string]any{"skill": "ci/cd"}))
	if len(wins) != 1 || wins[0].(map[string]any)["job"] != "Old Co" || wins[0].(map[string]any)["story"] != "Moved CI to caching." {
		t.Errorf("wins by skill: %v", wins)
	}
	if n := len(items(must(t, s, "list_past_jobs", map[string]any{"query": "growth"}))); n != 1 {
		t.Errorf("past jobs: %d", n)
	}

	// Searches: a new one starts clean, the old one stays readable.
	if n := len(must(t, s, "list_searches", map[string]any{})["searches"].([]any)); n != 1 {
		t.Errorf("searches: %d", n)
	}
	oldSearch := must(t, s, "list_searches", map[string]any{})["searches"].([]any)[0].(map[string]any)["id"].(string)
	must(t, s, "start_search", map[string]any{"name": "Round two"})
	if n := len(items(must(t, s, "search_applications", map[string]any{}))); n != 0 {
		t.Errorf("new search shows %d applications", n)
	}
	if n := len(items(must(t, s, "search_applications", map[string]any{"search": oldSearch}))); n != 1 {
		t.Errorf("old search by id: %d", n)
	}
	if n := len(items(must(t, s, "search_applications", map[string]any{"search": "all"}))); n != 1 {
		t.Errorf("all searches: %d", n)
	}
	if _, msg := call(t, s, "search_applications", map[string]any{"search": "junk"}); msg == "" {
		t.Error("a malformed search id was accepted")
	}
	// Applications saved now go to round two; they must not appear in the old one.
	must(t, s, "save_application", map[string]any{"company": "Newco", "role": "Dev"})
	if n := len(items(must(t, s, "search_applications", map[string]any{"search": oldSearch}))); n != 1 {
		t.Errorf("old search after a new save: %d", n)
	}
	for name, args := range map[string]map[string]any{
		"save_application":       {"company": "x"},
		"save_application ":      {"id": appID, "listing_text": "rewritten"},
		"update_application":     {"id": appID},
		"update_application ":    {"id": appID, "notes": "x", "notes_mode": "prepend"},
		"update_application  ":   {"id": appID, "priority": "lukewarm"},
		"update_application   ":  {"id": appID, "follow_up_on": "soon"},
		"update_application    ": {"id": "junk", "priority": "hot"},
		"set_application_status": {"id": appID, "status": "ghosted"},
		"save_document":          {"application_id": appID, "kind": "answer", "body": "no question"},
		"attach_resume_pdf":      {"application_id": appID, "filename": "x.pdf", "content_base64": "!!!"},
		"attach_resume_pdf ":     {"application_id": appID, "filename": "x.pdf", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello"))},
		"save_win":               {"title": "x", "past_job_id": "00000000-0000-0000-0000-000000000001"},
		"get_application":        {"id": "junk"},
		"save_past_job":          {"id": "00000000-0000-0000-0000-000000000001", "pros": "x"},
	} {
		if _, msg := call(t, s, strings.TrimSpace(name), args); msg == "" || msg == "something went wrong" {
			t.Errorf("%s %v: %q", name, args, msg)
		}
	}
}

func TestMCPAuth(t *testing.T) {
	app, d := newApp(t)
	good := newToken(t, d, true)
	const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	post := func(path, auth, origin, ip string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", path, strings.NewReader(initialize))
		req.Host = "jobs.test"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range map[string]string{"Authorization": auth, "Origin": origin, "X-Real-IP": ip} {
			if v != "" {
				req.Header.Set(k, v)
			}
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	ok := "Bearer " + good
	for _, c := range []struct {
		auth, origin string
		want         int
	}{
		{ok, "", 200},
		{ok, base, 200},
		{"bearer " + good, "", 200},
		{ok, "https://evil.example", 403},
		{ok, "null", 403},
		{"", "", 401},
		{good, "", 401},
		{"Basic " + good, "", 401},
		{"Bearer nope", "", 401},
	} {
		if got := post("/mcp", c.auth, c.origin, ""); got != c.want {
			t.Errorf("auth=%.12q origin=%q: %d, want %d", c.auth, c.origin, got, c.want)
		}
	}

	// The exemption is exactly /mcp.
	for _, path := range []string{"/mcp/", "/MCP", "/mcp/x", "/mcpx"} {
		if got := post(path, ok, base, ""); got != 401 {
			t.Errorf("POST %s: %d", path, got)
		}
		if got := post(path, ok, "https://evil.example", ""); got != 403 {
			t.Errorf("POST %s foreign: %d", path, got)
		}
	}

	for range 10 {
		if got := post("/mcp", "Bearer jobs_guess", "", "9.9.9.9"); got != 401 {
			t.Fatalf("guess: %d", got)
		}
	}
	if got := post("/mcp", "Bearer jobs_guess", "", "9.9.9.9"); got != 429 {
		t.Errorf("limited: %d", got)
	}
	// Clients share addresses, so a good token is still served.
	if got := post("/mcp", ok, "", "9.9.9.9"); got != 200 {
		t.Errorf("good token from a limited address: %d", got)
	}
	if got := post("/mcp", ok, "", "8.8.8.8"); got != 200 {
		t.Errorf("other client: %d", got)
	}
}

func TestTokensPage(t *testing.T) {
	app, d := newApp(t)
	res, _ := do(t, app, "POST", "/login", opts{form: addUser(t, d)})
	cookie := cookieFrom(res).Value
	const page = "/tokens"

	res, body := do(t, app, "POST", page, opts{cookie: cookie, form: url.Values{"name": {""}}})
	if res.StatusCode != 422 || !strings.Contains(body, "Enter a name.") {
		t.Fatalf("empty name: %d", res.StatusCode)
	}
	res, body = do(t, app, "POST", page, opts{cookie: cookie, form: url.Values{"name": {"Laptop"}}})
	secret := regexp.MustCompile(`jobs_[\w-]{43}`).FindString(body)
	if res.StatusCode != 200 || secret == "" {
		t.Fatalf("create: %d", res.StatusCode)
	}
	tok, err := apitokens.Authenticate(context.Background(), d.DB, secret, d.Now())
	if err != nil || tok.CanWrite {
		t.Fatalf("token: %+v %v", tok, err)
	}
	res, body = do(t, app, "GET", page, opts{cookie: cookie})
	if res.StatusCode != 200 || strings.Contains(body, secret) || !strings.Contains(body, "Laptop") {
		t.Fatalf("list: %d", res.StatusCode)
	}

	revoke := page + "/" + tok.ID.String() + "/revoke"
	if res, _ := do(t, app, "GET", revoke, opts{cookie: cookie}); res.StatusCode != 200 {
		t.Fatalf("confirm: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", revoke, opts{cookie: cookie, headers: map[string]string{"Origin": "https://evil.example"}}); res.StatusCode != 403 {
		t.Fatalf("cross-origin revoke: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", revoke, opts{cookie: cookie}); res.StatusCode != 303 {
		t.Fatalf("revoke: %d", res.StatusCode)
	}
	if _, err := apitokens.Authenticate(context.Background(), d.DB, secret, d.Now()); err == nil {
		t.Error("revoked token works")
	}
	if res, _ := do(t, app, "GET", page+"/junk/revoke", opts{cookie: cookie}); res.StatusCode != 404 {
		t.Errorf("junk id: %d", res.StatusCode)
	}
}

func TestTokensExpire(t *testing.T) {
	d := deps.New(testutil.NewDB(t), true, time.UTC)
	now := time.Now()
	d.Now = func() time.Time { return now }
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listen(t, app)
	form := addUser(t, d)
	res, _ := do(t, app, "POST", "/login", opts{form: form})
	cookie := cookieFrom(res).Value
	secret := newToken(t, d, true)
	ctx := context.Background()

	if _, err := connect(t, endpoint, secret); err != nil {
		t.Fatalf("fresh token refused: %v", err)
	}
	if _, body := do(t, app, "GET", "/tokens", opts{cookie: cookie}); !strings.Contains(body, "expires "+now.Add(apitokens.Lifetime).UTC().Format("2006-01-02")) {
		t.Errorf("tokens page does not show the expiry date: %s", body)
	}

	now = now.Add(apitokens.Lifetime - time.Second)
	if _, err := apitokens.Authenticate(ctx, d.DB, secret, d.Now()); err != nil {
		t.Errorf("token refused one second before expiry: %v", err)
	}
	now = now.Add(time.Second)
	if _, err := apitokens.Authenticate(ctx, d.DB, secret, d.Now()); !errors.Is(err, apitokens.ErrNoToken) {
		t.Errorf("token at its expiry time: want ErrNoToken, got %v", err)
	}
	if _, err := connect(t, endpoint, secret); err == nil {
		t.Error("expired token still reaches /mcp")
	}
	// The session has lapsed by now too, so sign in again.
	res, _ = do(t, app, "POST", "/login", opts{form: form})
	cookie = cookieFrom(res).Value
	if _, body := do(t, app, "GET", "/tokens", opts{cookie: cookie}); !strings.Contains(body, "expired ") {
		t.Errorf("tokens page does not say the token expired: %s", body)
	}

	// A token made before expiry existed has no date and keeps working.
	if _, err := d.DB.Exec(`UPDATE api_tokens SET expires_at = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := connect(t, endpoint, secret); err != nil {
		t.Errorf("token with no expiry refused: %v", err)
	}
}
