package server_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/server"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/testutil"
)

// loginFrom builds an app with a controllable clock and returns a way to try a
// login from an address.
func loginFrom(t *testing.T) (try func(ip string, good bool) int, later func(time.Duration)) {
	try, _, later = loginAs(t)
	return try, later
}

// loginAs is loginFrom plus a way to try any email. The account a@b.co and a
// second one, c@d.co, exist; both have the same password.
func loginAs(t *testing.T) (try func(ip string, good bool) int, tryEmail func(ip, email string, good bool) int, later func(time.Duration)) {
	d := deps.New(testutil.NewDB(t), true, time.UTC)
	now := time.Now()
	d.Now = func() time.Time { return now }
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, d)
	addUserNamed(t, d, "c@d.co")
	tryEmail = func(ip, email string, good bool) int {
		password := "not-the-password"
		if good {
			password = "password123"
		}
		form := url.Values{"email": {email}, "password": {password}}
		res, _ := do(t, app, "POST", "/login", opts{form: form, headers: map[string]string{"X-Real-IP": ip}})
		return res.StatusCode
	}
	try = func(ip string, good bool) int { return tryEmail(ip, "a@b.co", good) }
	return try, tryEmail, func(by time.Duration) { now = now.Add(by) }
}

func TestLoginLimitCoversAnIPv6Block(t *testing.T) {
	_, tryEmail, _ := loginAs(t)
	// A different email each time, so only the address limit can be what stops it.
	for i := range 10 {
		if got := tryEmail(fmt.Sprintf("2001:db8:1:2::%x", i+1), fmt.Sprintf("x%d@y.co", i), false); got != 422 {
			t.Fatalf("try %d: %d", i, got)
		}
	}
	if got := tryEmail("2001:db8:1:2:ffff::9", "x99@y.co", false); got != 429 {
		t.Errorf("same /64: %d", got)
	}
	if got := tryEmail("2001:db8:1:3::1", "x98@y.co", false); got != 422 {
		t.Errorf("next /64: %d", got)
	}
}

// One account can only be guessed at so many times, from anywhere. This also
// means someone who knows the email can lock that account for an hour; that is
// the accepted cost (see DECISIONS.md).
func TestFailedLoginsAreCappedPerAccount(t *testing.T) {
	try, tryEmail, later := loginAs(t)
	// Successful logins don't use up the allowance.
	for i := range 5 {
		if got := try(fmt.Sprintf("10.9.0.%d", i), true); got != 303 {
			t.Fatalf("good login: %d", got)
		}
	}
	for i := range 10 {
		if got := try(fmt.Sprintf("10.0.%d.1", i), false); got != 422 {
			t.Fatalf("try %d: %d", i, got)
		}
	}
	for _, good := range []bool{false, true} {
		if got := try("10.1.0.1", good); got != 429 {
			t.Errorf("over the cap, good=%v: %d", good, got)
		}
	}
	// Letter case and spaces are the same account.
	if got := tryEmail("10.1.0.2", " A@B.co ", true); got != 429 {
		t.Errorf("same account, other spelling: %d", got)
	}
	// Another account is not affected.
	if got := tryEmail("10.1.0.3", "c@d.co", true); got != 303 {
		t.Errorf("another account: %d", got)
	}
	later(time.Hour)
	if got := try("10.1.0.1", true); got != 303 {
		t.Errorf("after an hour: %d", got)
	}
}

// Before: a single shared budget of 50 failures an hour. One client could use
// it up with made-up emails and lock every user out.
func TestSprayingManyEmailsDoesNotLockOutRealUsers(t *testing.T) {
	_, tryEmail, _ := loginAs(t)
	for i := range 60 {
		if got := tryEmail(fmt.Sprintf("10.2.%d.1", i), fmt.Sprintf("nobody%d@x.co", i), false); got != 422 {
			t.Fatalf("spray %d: %d", i, got)
		}
	}
	for _, email := range []string{"a@b.co", "c@d.co"} {
		if got := tryEmail("10.3.0.1", email, true); got != 303 {
			t.Errorf("%s after the spray: %d", email, got)
		}
	}
}

func TestResettingTheAccountRevokesTokens(t *testing.T) {
	_, d := newApp(t)
	ctx := context.Background()
	addUser(t, d)
	secret := newToken(t, d, true)
	addUser(t, d) // same command as a password reset
	if _, err := apitokens.Authenticate(ctx, d.DB, secret, d.Now()); err == nil {
		t.Error("token survived the reset")
	}
}
