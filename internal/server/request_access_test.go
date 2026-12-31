package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
)

const formURL = "https://forms.example.com/f/jobs"

// newAppWithForm is newApp with the access form configured as given.
func newAppWithForm(t *testing.T, accessForm string) *fiber.App {
	t.Helper()
	d := deps.New(testutil.NewDB(t), true, time.UTC)
	d.AccessFormURL = accessForm
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestRequestAccessUnsetIs404AndNoLink(t *testing.T) {
	app, _ := newApp(t)
	res, _ := do(t, app, "GET", "/request-access", opts{})
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("GET /request-access = %d, want 404", res.StatusCode)
	}
	_, login := do(t, app, "GET", "/login", opts{})
	if strings.Contains(login, `href="/request-access"`) {
		t.Error("login page links to /request-access with no form configured")
	}
}

func TestRequestAccessInvalidValueBehavesAsUnset(t *testing.T) {
	for _, bad := range []string{"http://x", "javascript:alert(1)", "not a url",
		// These would add to the Content-Security-Policy.
		"https://a;b.example.com/f", "https://a,b.example.com/f", "https://a'b.example.com/f", `https://a"b.example.com/f`, "https://a b.example.com/f"} {
		app := newAppWithForm(t, bad)
		res, _ := do(t, app, "GET", "/request-access", opts{})
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%q: GET /request-access = %d, want 404", bad, res.StatusCode)
		}
		_, login := do(t, app, "GET", "/login", opts{})
		if strings.Contains(login, `href="/request-access"`) {
			t.Errorf("%q: login page links to /request-access", bad)
		}
	}
}

func TestRequestAccessFormPostsToTheConfiguredURL(t *testing.T) {
	app := newAppWithForm(t, formURL)

	res, page := do(t, app, "GET", "/request-access", opts{})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /request-access = %d, want 200 signed out", res.StatusCode)
	}
	for _, want := range []string{
		`method="post"`,
		`action="` + formURL + `"`,
		`name="name"`,
		`name="email"`,
		`name="service" type="hidden" value="job tracker"`,
		`name="when"`,
		`name="website"`,
		`tabindex="-1"`,
		`Send request`,
		`href="/login"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("request-access page missing %s", want)
		}
	}

	_, login := do(t, app, "GET", "/login", opts{})
	if !strings.Contains(login, `href="/request-access"`) {
		t.Error("login page has no link to /request-access")
	}
}

func TestRequestAccessCSPAllowsOnlyTheFormOrigin(t *testing.T) {
	app := newAppWithForm(t, formURL)

	res, _ := do(t, app, "GET", "/request-access", opts{})
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' https://forms.example.com") {
		t.Errorf("request-access CSP = %q, want form-action to allow the form origin", csp)
	}

	res, _ = do(t, app, "GET", "/login", opts{})
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self';") || strings.Contains(csp, "forms.example.com") {
		t.Errorf("login CSP changed: %q", csp)
	}
}

// The forms service refuses a post without the human check, so the page must
// carry it, and only this page may load it.
func TestRequestAccessTurnstile(t *testing.T) {
	for _, key := range []string{"", "test-site-key"} {
		d := deps.New(testutil.NewDB(t), true, time.UTC)
		d.AccessFormURL = "https://forms.example.com/f/x"
		d.TurnstileSiteKey = key
		app, err := server.New(d, base)
		if err != nil {
			t.Fatal(err)
		}
		res, page := do(t, app, "GET", "/request-access", opts{})
		csp := res.Header.Get("Content-Security-Policy")
		for _, got := range []bool{
			strings.Contains(page, `data-sitekey="test-site-key"`),
			strings.Contains(page, `src="https://challenges.cloudflare.com/turnstile/v0/api.js"`),
			strings.Contains(csp, "script-src 'self' https://challenges.cloudflare.com;"),
			strings.Contains(csp, "frame-src https://challenges.cloudflare.com;"),
		} {
			if got != (key != "") {
				t.Errorf("key %q: widget or policy wrong, csp %q", key, csp)
			}
		}
		if login, _ := do(t, app, "GET", "/login", opts{}); strings.Contains(login.Header.Get("Content-Security-Policy"), "cloudflare") {
			t.Error("login page policy allows cloudflare")
		}
	}
}
