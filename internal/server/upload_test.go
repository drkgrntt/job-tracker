package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// put sends a raw body to path with no cookie and no Origin, as curl would.
func put(t *testing.T, app *fiber.App, method, path string, body []byte) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestResumeUploadLinkTakesAPDFWithoutLoginAndWorksOnce(t *testing.T) {
	app, d := newApp(t)
	s, err := connect(t, listen(t, app), newToken(t, d, true))
	if err != nil {
		t.Fatal(err)
	}
	appID := must(t, s, "save_application", map[string]any{"company": "Acme", "role": "Dev"})["id"].(string)
	out := must(t, s, "get_resume_upload_url", map[string]any{"application_id": appID})
	url, _ := out["url"].(string)
	if !strings.HasPrefix(url, base+"/upload/up_") {
		t.Fatalf("url = %q", url)
	}
	if curl, _ := out["curl"].(string); !strings.Contains(curl, "curl") || !strings.Contains(curl, url) {
		t.Errorf("curl = %q", curl)
	}
	path := strings.TrimPrefix(url, base)

	if code, _ := put(t, app, "PUT", path+"?filename=resume.pdf", []byte("hello")); code != http.StatusUnprocessableEntity {
		t.Errorf("not a PDF: %d", code)
	}
	code, body := put(t, app, "PUT", path+"?filename=resume.pdf", []byte("%PDF-1.7 resume"))
	if code != http.StatusCreated || !strings.Contains(body, `"version":1`) || !strings.Contains(body, "resume.pdf") {
		t.Fatalf("upload: %d %s", code, body)
	}
	if code, _ := put(t, app, "PUT", path, []byte("%PDF-1.7 again")); code != http.StatusNotFound {
		t.Errorf("second use: %d", code)
	}
	got, _ := json.Marshal(must(t, s, "get_application", map[string]any{"id": appID}))
	if !strings.Contains(string(got), `"resume.pdf"`) || !strings.Contains(string(got), `"version":1`) {
		t.Errorf("not saved: %s", got)
	}
}

func TestResumeUploadRouteRefusesGuessesAndOtherVerbs(t *testing.T) {
	app, d := newApp(t)
	s, _ := connect(t, listen(t, app), newToken(t, d, true))
	appID := must(t, s, "save_application", map[string]any{"company": "Acme", "role": "Dev"})["id"].(string)
	path := strings.TrimPrefix(must(t, s, "get_resume_upload_url", map[string]any{"application_id": appID})["url"].(string), base)

	for _, method := range []string{"GET", "POST", "DELETE"} {
		if code, _ := put(t, app, method, path, []byte("%PDF-1.7")); code == http.StatusCreated || code == http.StatusOK {
			t.Errorf("%s was accepted: %d", method, code)
		}
	}
	for i := 0; i < 10; i++ {
		if code, _ := put(t, app, "PUT", "/upload/up_wrong"+strings.Repeat("x", i), []byte("%PDF-1.7")); code != http.StatusNotFound {
			t.Fatalf("guess %d: %d", i, code)
		}
	}
	// Too many bad guesses blocks the client, even for the real link.
	if code, _ := put(t, app, "PUT", path, []byte("%PDF-1.7")); code != http.StatusTooManyRequests {
		t.Errorf("after 10 bad guesses: %d", code)
	}
}

func TestResumeUploadLinkIsRefusedForAnotherUsersApplicationAndNeedsAWriteToken(t *testing.T) {
	app, d := newApp(t)
	a, _ := connect(t, listen(t, app), newToken(t, d, true))
	appID := must(t, a, "save_application", map[string]any{"company": "Acme", "role": "Dev"})["id"].(string)
	b, _ := connect(t, listen(t, app), newTokenFor(t, d, "b@b.co", true))
	if out, msg := call(t, b, "get_resume_upload_url", map[string]any{"application_id": appID}); msg != notFound {
		t.Errorf("B asking for A's application: want %q, got %q (%v)", notFound, msg, out)
	}
	ro, _ := connect(t, listen(t, app), newTokenFor(t, d, "a@b.co", false))
	if slices.Contains(toolNames(t, ro), "get_resume_upload_url") {
		t.Error("a read-only token can see get_resume_upload_url")
	}
}
