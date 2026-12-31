package server_test

import (
	"net/url"
	"strings"
	"testing"
)

func accountForm(current, next, confirm string) url.Values {
	return url.Values{"current_password": {current}, "new_password": {next}, "confirm_password": {confirm}}
}

func TestChangePasswordFromTheAccountPage(t *testing.T) {
	app, d := newApp(t)
	formA := addUserNamed(t, d, "a@example.com")
	a := signInAs(t, app, formA)
	other := signInAs(t, app, formA) // a second browser for A

	a.get("/account", "Change password", "a@example.com")

	a.refused("/account", accountForm("not-the-password", "new-password-1", "new-password-1"), "current password is wrong")
	a.refused("/account", accountForm("password123", "new-password-1", "different-password"), "do not match")
	a.refused("/account", accountForm("password123", "short", "short"), "Password must be")
	a.refused("/account", accountForm("password123", "password123", "password123"), "different")
	if _, err := d.Auth.Authenticate(ctxFor(t, d, "a@example.com"), "a@example.com", "password123"); err != nil {
		t.Fatalf("a refused change altered the password: %v", err)
	}

	res, body := do(t, app, "POST", "/account", opts{cookie: a.cookie, form: accountForm("password123", "new-password-1", "new-password-1")})
	if res.StatusCode != 200 || !strings.Contains(body, "Password changed.") {
		t.Fatalf("change: %d %s", res.StatusCode, body)
	}
	if strings.Contains(body, "new-password-1") {
		t.Error("the new password was echoed into the page")
	}
	fresh := cookieFrom(res) // the browser that changed it stays signed in
	if fresh == nil {
		t.Fatal("the browser that changed it got no new cookie")
	}
	a.cookie = fresh.Value
	a.get("/")
	if res, _ := do(t, app, "GET", "/", opts{cookie: other.cookie}); res.StatusCode != 303 {
		t.Errorf("another session survived: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/login", opts{form: url.Values{"email": {"a@example.com"}, "password": {"password123"}}}); res.StatusCode != 422 {
		t.Errorf("the old password still logs in: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/login", opts{form: url.Values{"email": {"a@example.com"}, "password": {"new-password-1"}}}); res.StatusCode != 303 {
		t.Errorf("the new password does not log in: %d", res.StatusCode)
	}
}

// Whose password changes comes from the session, never from the form.
func TestAccountChangeIgnoresWhoTheFormNames(t *testing.T) {
	app, d := newApp(t)
	addUserNamed(t, d, "a@example.com")
	b := signInAs(t, app, addUserNamed(t, d, "b@example.com"))

	form := accountForm("password123", "new-password-1", "new-password-1")
	form.Set("email", "a@example.com")
	form.Set("user_id", "00000000-0000-0000-0000-000000000000")
	if res, _ := do(t, app, "POST", "/account", opts{cookie: b.cookie, form: form}); res.StatusCode != 200 {
		t.Fatalf("B's own change: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/login", opts{form: url.Values{"email": {"a@example.com"}, "password": {"password123"}}}); res.StatusCode != 303 {
		t.Errorf("A's password was changed by B's request: %d", res.StatusCode)
	}
	if res, _ := do(t, app, "POST", "/login", opts{form: url.Values{"email": {"b@example.com"}, "password": {"new-password-1"}}}); res.StatusCode != 303 {
		t.Errorf("B's password did not change: %d", res.StatusCode)
	}
}

func TestGuessingTheCurrentPasswordIsCapped(t *testing.T) {
	app, d := newApp(t)
	a := signInAs(t, app, addUserNamed(t, d, "a@example.com"))
	for i := 0; i < 10; i++ {
		if res, _ := do(t, app, "POST", "/account", opts{cookie: a.cookie, form: accountForm("guess", "new-password-1", "new-password-1")}); res.StatusCode != 422 {
			t.Fatalf("guess %d: %d", i, res.StatusCode)
		}
	}
	// Even the right password is refused once the allowance is used up.
	if res, _ := do(t, app, "POST", "/account", opts{cookie: a.cookie, form: accountForm("password123", "new-password-1", "new-password-1")}); res.StatusCode != 429 {
		t.Errorf("after 10 wrong guesses: %d, want 429", res.StatusCode)
	}
}
