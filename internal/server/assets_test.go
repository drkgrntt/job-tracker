package server_test

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"job-tracker/web"
)

// The proxy caches CSS for hours, so its URL has to change with its content.
func TestStylesheetURLCarriesItsVersion(t *testing.T) {
	app, _ := newApp(t)

	_, page := do(t, app, "GET", "/login", opts{})
	link := regexp.MustCompile(`/static/css/app\.css[^"]*`).FindString(page)
	res, css := do(t, app, "GET", link, opts{})
	if res.StatusCode != 200 {
		t.Fatalf("GET %q: %d", link, res.StatusCode)
	}
	sum := sha256.Sum256([]byte(css))
	if want := fmt.Sprintf("/static/css/app.css?v=%x", sum[:6]); link != want {
		t.Errorf("link = %q, want %q", link, want)
	}
}

// The same goes for the script.
func TestScriptURLChangesWithItsContent(t *testing.T) {
	app, _ := newApp(t)
	_, page := do(t, app, "GET", "/login", opts{})
	script, err := web.Static.ReadFile("static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(script)
	if want := fmt.Sprintf(`src="/static/js/app.js?v=%x"`, sum[:6]); !strings.Contains(page, want) {
		t.Errorf("page does not load %s", want)
	}
}
