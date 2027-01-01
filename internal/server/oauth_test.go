package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/auth"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/userctx"
)

// addOAuthUser makes someone who can connect an app, and returns the login form.
func addOAuthUser(t *testing.T, d deps.Deps) url.Values {
	t.Helper()
	return addUserNamed(t, d, "a@b.co")
}

const claudeCallback = "https://claude.ai/api/mcp/auth_callback"

// oauthClient drives the flow the way a connector does.
type oauthClient struct {
	t   *testing.T
	app *fiber.App
	id  string
}

type oauthTokens struct {
	access, refresh string
}

func sendRaw(t *testing.T, app *fiber.App, method, path, contentType, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(res.Body)
	return res, string(out)
}

// newOAuthClient registers, with no cookie and no Origin.
func newOAuthClient(t *testing.T, app *fiber.App) oauthClient {
	t.Helper()
	res, body := sendRaw(t, app, "POST", "/oauth/register", "application/json",
		`{"client_name":"Claude","redirect_uris":["`+claudeCallback+`"],"token_endpoint_auth_method":"none"}`, nil)
	var out struct {
		ID string `json:"client_id"`
	}
	if res.StatusCode != 201 || json.Unmarshal([]byte(body), &out) != nil || out.ID == "" {
		t.Fatalf("register: %d %s", res.StatusCode, body)
	}
	return oauthClient{t, app, out.ID}
}

// request is an authorization request and the verifier that goes with it.
func (c oauthClient) request() (url.Values, string) {
	verifier := strings.Repeat(uuid.NewString(), 2)[:50]
	sum := sha256.Sum256([]byte(verifier))
	return url.Values{
		"response_type": {"code"}, "client_id": {c.id}, "redirect_uri": {claudeCallback},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"state": {"s1"}, "resource": {base + "/mcp"},
	}, verifier
}

// allow presses Allow and returns the status and the code, if any.
func (c oauthClient) allow(cookie string, org uuid.UUID, write bool) (int, url.Values, string) {
	c.t.Helper()
	form, verifier := c.request()
	form.Set("decision", "allow")
	if org != uuid.Nil {
		form.Set("org_id", org.String())
	}
	if write {
		form.Set("allow_write", "1")
	}
	res, _ := do(c.t, c.app, "POST", "/oauth/authorize", opts{cookie: cookie, form: form})
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		c.t.Fatal(err)
	}
	return res.StatusCode, to.Query(), verifier
}

// token posts to the token endpoint, as the client's server does.
func (c oauthClient) token(form url.Values) (int, oauthTokens, string) {
	c.t.Helper()
	form.Set("client_id", c.id)
	res, body := sendRaw(c.t, c.app, "POST", "/oauth/token", "application/x-www-form-urlencoded", form.Encode(), nil)
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		c.t.Fatalf("token: %d %s", res.StatusCode, body)
	}
	return res.StatusCode, oauthTokens{out.Access, out.Refresh}, out.Error
}

func (c oauthClient) connect(cookie string, org uuid.UUID, write bool) oauthTokens {
	c.t.Helper()
	status, q, verifier := c.allow(cookie, org, write)
	if status != 303 || q.Get("code") == "" || q.Get("state") != "s1" || q.Get("iss") != base {
		c.t.Fatalf("allow: %d %v", status, q)
	}
	status, tokens, code := c.token(url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")},
		"redirect_uri": {claudeCallback}, "code_verifier": {verifier}, "resource": {base + "/mcp"}})
	if status != 200 {
		c.t.Fatalf("exchange: %d %s", status, code)
	}
	return tokens
}

func (c oauthClient) refresh(refresh string) (int, oauthTokens, string) {
	c.t.Helper()
	return c.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

// mcpSend makes one MCP call with token.
func mcpSend(t *testing.T, app *fiber.App, token, body string) (int, string, string) {
	t.Helper()
	headers := map[string]string{"Accept": "application/json, text/event-stream"}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	res, out := sendRaw(t, app, "POST", "/mcp", "application/json", body, headers)
	return res.StatusCode, out, res.Header.Get("WWW-Authenticate")
}

const toolList = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

func toolCall(name, args string) string {
	return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

// ended checks a connection is over: neither token works.
func (c oauthClient) ended(how string, tokens oauthTokens) {
	c.t.Helper()
	if status, _, _ := mcpSend(c.t, c.app, tokens.access, toolList); status != 401 {
		c.t.Errorf("%s: the access token still answers %d", how, status)
	}
	if status, _, code := c.refresh(tokens.refresh); status != 400 || code != "invalid_grant" {
		c.t.Errorf("%s: refresh %d %s", how, status, code)
	}
}

// Everything a connector reaches before it has a token is reachable signed out,
// and from a server that sends no cookie or Origin.
func TestOAuthIsReachableSignedOut(t *testing.T) {
	app, d := newApp(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		res, body := do(t, app, "GET", path, opts{})
		if res.StatusCode != 200 || !strings.Contains(body, base) {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
	for _, path := range []string{"/.well-known/openid-configuration", "/.well-known/oauth-authorization-server/mcp"} {
		if res, _ := do(t, app, "GET", path, opts{}); res.StatusCode != 404 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	client := newOAuthClient(t, app)
	if status, _, code := client.refresh("nope"); status != 400 || code != "invalid_grant" {
		t.Errorf("token endpoint: %d %s", status, code)
	}
	status, _, challenge := mcpSend(t, app, "", toolList)
	if status != 401 || challenge != `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"` {
		t.Errorf("/mcp challenge: %d %q", status, challenge)
	}
	for _, path := range []string{"/mcp/", "/MCP", "/oauth/token/"} {
		if res, _ := sendRaw(t, app, "POST", path, "application/json", toolList, map[string]string{"Origin": base}); res.StatusCode == 200 || res.StatusCode == 400 {
			t.Errorf("%s matched: %d", path, res.StatusCode)
		}
	}

	// Signed out, the consent page goes to log in and comes back.
	form := addOAuthUser(t, d)
	request, _ := client.request()
	res, _ := do(t, app, "GET", "/oauth/authorize?"+request.Encode(), opts{})
	if res.StatusCode != 303 || res.Header.Get("Location") != "/login" {
		t.Fatalf("authorize signed out: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	held := res.Cookies()[0]
	res, _ = do(t, app, "POST", "/login", opts{form: form, headers: map[string]string{"Cookie": held.Name + "=" + held.Value}})
	back := res.Header.Get("Location")
	if res.StatusCode != 303 || !strings.HasPrefix(back, "/oauth/authorize?") {
		t.Fatalf("after log in: %d %s", res.StatusCode, back)
	}
	res, body := do(t, app, "GET", back, opts{cookie: cookieFrom(res).Value})
	if res.StatusCode != 200 || !strings.Contains(body, "Allow changes") || !strings.Contains(body, "claude.ai") {
		t.Fatalf("consent: %d %s", res.StatusCode, body)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "form-action 'self' https://claude.ai;") {
		t.Errorf("CSP: %s", res.Header.Get("Content-Security-Policy"))
	}
	checkNoInline(t, "/oauth/authorize", body)
	// Pressing Allow signed out, or from another site's page, does nothing.
	request.Set("decision", "allow")
	if res, _ := do(t, app, "POST", "/oauth/authorize", opts{form: request}); res.StatusCode != 401 {
		t.Errorf("signed-out consent: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/oauth/authorize", opts{form: request, headers: map[string]string{"Origin": "https://evil.example"}}); res.StatusCode != 403 {
		t.Errorf("cross-site consent: %d", res.StatusCode)
	}
}

type oauthFixture struct {
	app    *fiber.App
	d      deps.Deps
	cookie string
}

func setup(t *testing.T) oauthFixture {
	t.Helper()
	app, d := newApp(t)
	form := addOAuthUser(t, d)
	return oauthFixture{app, d, sessionFor(t, app, form.Get("email"), form.Get("password"))}
}

// userNamed adds another user and signs them in.
func (f oauthFixture) userNamed(t *testing.T, email string) string {
	t.Helper()
	form := addUserNamed(t, f.d, email)
	return sessionFor(t, f.app, form.Get("email"), form.Get("password"))
}

func userID(t *testing.T, d deps.Deps, email string) (id uuid.UUID) {
	t.Helper()
	if err := d.DB.QueryRow(`SELECT id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestOAuthFlowOverMCP(t *testing.T) {
	f := setup(t)
	client := newOAuthClient(t, f.app)

	read := client.connect(f.cookie, uuid.Nil, false)
	if status, body, _ := mcpSend(t, f.app, read.access, toolList); status != 200 || !strings.Contains(body, "search_applications") || strings.Contains(body, "save_application") {
		t.Errorf("read-only tools: %d %s", status, body)
	}
	status, next, code := client.refresh(read.refresh)
	if status != 200 {
		t.Fatalf("refresh: %d %s", status, code)
	}
	if status, _, _ := mcpSend(t, f.app, next.access, toolList); status != 200 {
		t.Errorf("after refresh: %d", status)
	}
	write := client.connect(f.cookie, uuid.Nil, true)
	if _, body, _ := mcpSend(t, f.app, write.access, toolList); !strings.Contains(body, "save_application") {
		t.Errorf("write tools: %s", body)
	}
	if status, _, challenge := mcpSend(t, f.app, "jobsat_unknown", toolList); status != 401 || !strings.Contains(challenge, `error="invalid_token"`) {
		t.Errorf("unknown token: %d %q", status, challenge)
	}

	// API tokens work as before.
	ctx := userctx.With(context.Background(), userID(t, f.d, "a@b.co"))
	token, err := apitokens.Create(ctx, f.d.DB, "script", false, f.d.Now())
	if err != nil {
		t.Fatal(err)
	}
	if status, body, _ := mcpSend(t, f.app, token, toolList); status != 200 || !strings.Contains(body, "search_applications") {
		t.Errorf("API token: %d %s", status, body)
	}
}

// A connection reaches the account that allowed it and no other.
func TestOAuthReachesOnlyItsUser(t *testing.T) {
	f := setup(t)
	theirCookie := f.userNamed(t, "b@b.co")
	client := newOAuthClient(t, f.app)
	mine := client.connect(f.cookie, uuid.Nil, true)
	theirs := client.connect(theirCookie, uuid.Nil, true)
	mcpSend(t, f.app, theirs.access, toolCall("save_application", `{"company":"Other user secret","role":"Dev"}`))
	var id string
	if err := f.d.DB.QueryRow(`SELECT id FROM applications WHERE user_id = $1`, userID(t, f.d, "b@b.co")).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, body, _ := mcpSend(t, f.app, mine.access, toolCall("get_application", `{"id":"`+id+`"}`))
	if strings.Contains(body, "Other user secret") || !strings.Contains(body, "not found") {
		t.Errorf("another user's application: %s", body)
	}
	if _, body, _ := mcpSend(t, f.app, mine.access, toolCall("search_applications", `{}`)); strings.Contains(body, "Other user secret") {
		t.Errorf("search: %s", body)
	}
}

// Disconnect can't reach another user's connection.
func TestOAuthSettingsAndDisconnect(t *testing.T) {
	f := setup(t)
	theirCookie := f.userNamed(t, "b@b.co")
	client := newOAuthClient(t, f.app)
	mine := client.connect(f.cookie, uuid.Nil, false)
	theirs := client.connect(theirCookie, uuid.Nil, false)

	_, page := do(t, f.app, "GET", "/settings", opts{cookie: f.cookie})
	if !strings.Contains(page, base+"/mcp") || strings.Count(page, ">Disconnect<") != 1 {
		t.Errorf("settings: %s", page)
	}
	checkNoInline(t, "/settings", page)
	var id, theirID string
	for email, dest := range map[string]*string{"a@b.co": &id, "b@b.co": &theirID} {
		if err := f.d.DB.QueryRow(`SELECT id FROM oauth_grants WHERE user_id = $1`, userID(t, f.d, email)).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	path := func(id string) string { return "/settings/connected-apps/" + id + "/revoke" }
	if got := status(t, f.app, "POST", path(theirID), opts{cookie: f.cookie, form: url.Values{}}); got != 404 {
		t.Errorf("another user's connection: %d", got)
	}
	if got, _, _ := mcpSend(t, f.app, theirs.access, toolList); got != 200 {
		t.Errorf("another user's connection was ended: %d", got)
	}
	if got := status(t, f.app, "POST", path(id), opts{form: url.Values{}}); got != 401 {
		t.Errorf("signed out: %d", got)
	}
	if got, _, _ := mcpSend(t, f.app, mine.access, toolList); got != 200 {
		t.Fatalf("a refused disconnect worked: %d", got)
	}
	if got := status(t, f.app, "POST", path(id), opts{cookie: f.cookie, form: url.Values{}}); got != 303 {
		t.Fatalf("disconnect: %d", got)
	}
	client.ended("disconnect", mine)
}

func TestOAuthRefusesTheDemoAccount(t *testing.T) {
	app, d := newApp(t)
	if _, err := d.DB.Exec(`INSERT INTO users (id, email, password_hash) VALUES ($1, 'demo@example.com', '!')`, auth.DemoUserID); err != nil {
		t.Fatal(err)
	}
	// The demo's password is set by its seed script, so give it a session here.
	form := addUserNamed(t, d, "a@b.co")
	if _, err := d.DB.Exec(`UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE email = 'a@b.co') WHERE id = $1`, auth.DemoUserID); err != nil {
		t.Fatal(err)
	}
	cookie := sessionFor(t, app, "demo@example.com", form.Get("password"))
	if cookie == "" {
		t.Fatal("no demo session")
	}
	client := newOAuthClient(t, app)
	request, _ := client.request()
	res, page := do(t, app, "GET", "/oauth/authorize?"+request.Encode(), opts{cookie: cookie})
	if res.StatusCode != 403 || strings.Contains(page, `value="allow"`) {
		t.Errorf("consent page: %d", res.StatusCode)
	}
	if got, _, _ := client.allow(cookie, uuid.Nil, true); got != 403 {
		t.Errorf("allow: %d", got)
	}
	if _, page := do(t, app, "GET", "/settings", opts{cookie: cookie}); strings.Contains(page, "Connected apps") {
		t.Error("the demo account is offered connected apps")
	}
}

func TestWhatEndsAnOAuthConnection(t *testing.T) {
	ctx := context.Background()
	start := func(t *testing.T) (*linkBox, deps.Deps, oauthClient, oauthTokens, string) {
		app, d, box := recovery(t, true)
		form := addOAuthUser(t, d)
		cookie := sessionFor(t, app, "a@b.co", form.Get("password"))
		client := newOAuthClient(t, app)
		tokens := client.connect(cookie, uuid.Nil, true)
		box.mails(d)
		return box, d, client, tokens, cookie
	}
	t.Run("password change", func(t *testing.T) {
		_, _, client, tokens, cookie := start(t)
		if got := status(t, client.app, "POST", "/account", opts{cookie: cookie, form: accountForm("password123", "new-password-1", "new-password-1")}); got != 200 {
			t.Fatalf("change: %d", got)
		}
		client.ended("password change", tokens)
	})
	t.Run("forgotten password", func(t *testing.T) {
		box, d, client, tokens, _ := start(t)
		do(t, client.app, "POST", "/forgot-password", opts{form: url.Values{"email": {"a@b.co"}}})
		token := tokenFor(t, box.mails(d)[0], "/reset-password")
		if got := status(t, client.app, "POST", "/reset-password", opts{form: newPassword(token, "new-password-1")}); got != 200 {
			t.Fatalf("reset: %d", got)
		}
		client.ended("reset", tokens)
	})
	t.Run("password set by command", func(t *testing.T) {
		_, d, client, tokens, _ := start(t)
		if _, err := d.Auth.ResetUser(ctx, "a@b.co", "operator-password"); err != nil {
			t.Fatal(err)
		}
		client.ended("command line reset", tokens)
	})
	t.Run("sign out everywhere", func(t *testing.T) {
		_, _, client, tokens, cookie := start(t)
		if got := status(t, client.app, "POST", "/settings/sign-out-everywhere", opts{cookie: cookie, form: url.Values{}}); got != 303 {
			t.Fatalf("sign out: %d", got)
		}
		client.ended("sign out everywhere", tokens)
	})
	t.Run("logging out does not", func(t *testing.T) {
		_, _, client, tokens, cookie := start(t)
		do(t, client.app, "POST", "/logout", opts{cookie: cookie, form: url.Values{}})
		if got, _, _ := mcpSend(t, client.app, tokens.access, toolList); got != 200 {
			t.Errorf("after logout: %d", got)
		}
	})
}
