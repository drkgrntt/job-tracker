package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/desk"
	"job-tracker/internal/documents"
	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
	"job-tracker/internal/uploadlinks"
	"job-tracker/internal/userctx"
)

const demoID = "de300000-0000-4000-8000-000000000002"

// addDemo makes the demo account and returns its login form.
func addDemo(t *testing.T, d deps.Deps) url.Values {
	t.Helper()
	if _, err := d.DB.Exec(`INSERT INTO users (id, email, password_hash) VALUES ($1, 'demo@example.com', '!')`, demoID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Auth.ResetUser(context.Background(), "demo@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	return url.Values{"email": {"demo@example.com"}, "password": {"password123"}}
}

func demoContext() context.Context {
	return userctx.With(context.Background(), uuid.MustParse(demoID))
}

func wantDemoRefusal(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "demo account") {
		t.Errorf("%s: %v, want a demo account refusal", name, err)
	}
}

func TestTheDemoAccountCannotUploadPDFs(t *testing.T) {
	app, d := newApp(t)
	demo := signInAs(t, app, addDemo(t, d))
	ctx := demoContext()
	res, _ := do(t, app, "POST", "/applications", opts{cookie: demo.cookie, form: url.Values{"company": {"Acme"}, "role": {"Dev"}}})
	if res.StatusCode != 303 {
		t.Fatalf("new application: %d", res.StatusCode)
	}
	var appID uuid.UUID
	if err := d.DB.QueryRow(`SELECT id FROM applications WHERE user_id = $1`, demoID).Scan(&appID); err != nil {
		t.Fatal(err)
	}
	data := []byte("%PDF-1.7 planted")

	_, err := documents.AddPDF(ctx, d.DB, appID, "a.pdf", data)
	wantDemoRefusal(t, "AddPDF", err)

	secret, _, err := uploadlinks.Create(ctx, d.DB, appID, d.Now())
	if err != nil {
		t.Fatal(err)
	}
	if code, body := put(t, app, "PUT", "/upload/"+secret, data); code != 422 || !strings.Contains(body, "demo account") {
		t.Errorf("upload link: %d %s", code, body)
	}
	var n int
	if err := d.DB.QueryRow(`SELECT count(*) FROM resume_pdfs WHERE user_id = $1`, demoID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d demo PDFs stored", n)
	}
}

func TestTheDemoAccountCannotMakeOrRevokeTokens(t *testing.T) {
	app, d := newApp(t)
	demo := signInAs(t, app, addDemo(t, d))
	ctx := demoContext()

	if _, page := do(t, app, "GET", "/tokens", opts{cookie: demo.cookie}); strings.Contains(page, `action="/tokens"`) {
		t.Error("the demo account is offered the new token form")
	}
	res, body := do(t, app, "POST", "/tokens", opts{cookie: demo.cookie, form: url.Values{"name": {"mine"}, "can_write": {"1"}}})
	if res.StatusCode != 422 || !strings.Contains(body, "demo account") {
		t.Errorf("POST /tokens: %d, want 422 saying the demo account can't", res.StatusCode)
	}
	_, err := apitokens.Create(ctx, d.DB, "mine", true, d.Now())
	wantDemoRefusal(t, "Create", err)

	var id uuid.UUID
	if err := d.DB.QueryRow(`INSERT INTO api_tokens (user_id, name, token_hash, expires_at) VALUES ($1, 'kept', 'x', now() + interval '1 day') RETURNING id`, demoID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, page := do(t, app, "GET", "/tokens", opts{cookie: demo.cookie}); strings.Contains(page, "/revoke") {
		t.Error("the demo account is offered Revoke")
	}
	res, _ = do(t, app, "POST", "/tokens/"+id.String()+"/revoke", opts{cookie: demo.cookie})
	if res.StatusCode != 422 {
		t.Errorf("revoke: %d, want 422", res.StatusCode)
	}
	var live int
	if err := d.DB.QueryRow(`SELECT count(*) FROM api_tokens WHERE user_id = $1 AND revoked_at IS NULL`, demoID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Errorf("live demo tokens: %d, want the one that was there", live)
	}
}

// The service refuses, not only the page.
func TestTheServiceKeepsTheDemoPassword(t *testing.T) {
	_, d := newApp(t)
	addDemo(t, d)
	err := d.Auth.ChangePassword(context.Background(), uuid.MustParse(demoID), "password123", "new-password-1")
	wantDemoRefusal(t, "ChangePassword", err)
	if _, err := d.Auth.Authenticate(context.Background(), "demo@example.com", "password123"); err != nil {
		t.Errorf("the demo password changed: %v", err)
	}
}

func TestTheDemoAccountGetsNoFeedback(t *testing.T) {
	d := deps.New(testutil.NewDB(t), true, time.UTC)
	d.Desk = &desk.Link{URL: "https://desk.example.com", ProjectID: "p1", Secret: "s"}
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	const link = `href="/feedback"`
	demo := signInAs(t, app, addDemo(t, d))
	if _, home := do(t, app, "GET", "/", opts{cookie: demo.cookie}); strings.Contains(home, link) {
		t.Error("the demo account is shown the Feedback link")
	}
	if res, _ := do(t, app, "GET", "/feedback", opts{cookie: demo.cookie}); res.StatusCode != 404 {
		t.Errorf("demo /feedback: %d, want 404", res.StatusCode)
	}
	other := signInAs(t, app, addUser(t, d))
	if _, home := do(t, app, "GET", "/", opts{cookie: other.cookie}); !strings.Contains(home, link) {
		t.Error("another account lost the Feedback link")
	}
}

// A copied cookie, including the one in the browser making the change, stops
// working when the password changes.
func TestChangingThePasswordReplacesEverySession(t *testing.T) {
	app, d := newApp(t)
	form := addUser(t, d)
	mine, other := signInAs(t, app, form), signInAs(t, app, form)

	res, body := do(t, app, "POST", "/account", opts{cookie: mine.cookie, form: accountForm("password123", "new-password-1", "new-password-1")})
	if res.StatusCode != 200 || !strings.Contains(body, "Password changed.") {
		t.Fatalf("change: %d %s", res.StatusCode, body)
	}
	fresh := cookieFrom(res)
	if fresh == nil || fresh.Value == "" || fresh.Value == mine.cookie {
		t.Fatal("no new session cookie was set")
	}
	for name, cookie := range map[string]string{"the old cookie": mine.cookie, "another browser": other.cookie} {
		if res, _ := do(t, app, "GET", "/", opts{cookie: cookie}); res.StatusCode != 303 {
			t.Errorf("%s still works: %d", name, res.StatusCode)
		}
	}
	if res, _ := do(t, app, "GET", "/", opts{cookie: fresh.Value}); res.StatusCode != 200 {
		t.Errorf("the new cookie: %d", res.StatusCode)
	}
}

// Before: 500 failures from anywhere, against made-up emails, refused every
// login for an hour.
func TestFailuresElsewhereNeverLockEveryoneOut(t *testing.T) {
	app, d := newApp(t)
	form := addUser(t, d)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 32)
	for i := range 501 {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			body := url.Values{"email": {"n" + strconv.Itoa(i) + "@x.co"}, "password": {"wrong-password"}}.Encode()
			req := httptest.NewRequest("POST", "/login", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", base)
			req.Header.Set("X-Real-IP", "10."+strconv.Itoa(i/250)+"."+strconv.Itoa(i%250)+".1")
			res, err := app.Test(req, -1)
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.Copy(io.Discard, res.Body)
			if res.StatusCode != http.StatusUnprocessableEntity && res.StatusCode != http.StatusTooManyRequests {
				t.Errorf("failure %d: %d", i, res.StatusCode)
			}
		}()
	}
	wg.Wait()
	if res, _ := do(t, app, "POST", "/login", opts{form: form, headers: map[string]string{"X-Real-IP": "192.0.2.9"}}); res.StatusCode != 303 {
		t.Errorf("a real user after 501 failures elsewhere: %d", res.StatusCode)
	}
}
