package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"job-tracker/internal/apperr"
	"job-tracker/internal/auth"
	"job-tracker/internal/testutil"
)

func TestUsers(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewDB(t)
	s := auth.New(db)
	count := func(table string) (n int) {
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	for _, c := range [][2]string{
		{"nope", "password123"}, {"Name <a@b.co>", "password123"},
		{"a@b.co", "short"}, {"a@b.co", strings.Repeat("x", 73)},
	} {
		_, err := s.CreateUser(ctx, c[0], c[1])
		if _, ok := apperr.Message(err); !ok {
			t.Errorf("CreateUser(%q, %d bytes) should be invalid", c[0], len(c[1]))
		}
		_, err = s.ResetUser(ctx, c[0], c[1])
		if _, ok := apperr.Message(err); !ok {
			t.Errorf("ResetUser(%q, %d bytes) should be invalid", c[0], len(c[1]))
		}
	}

	long := strings.Repeat("x", 72)
	if _, err := s.CreateUser(ctx, "a@b.co", long); err != nil {
		t.Fatal(err)
	}
	id, err := s.Authenticate(ctx, "A@B.co", long)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"a@b.co", "wrong-password"}, {"x@b.co", long}, {"a@b.co", long + "y"}, {"", ""}} {
		if _, err := s.Authenticate(ctx, c[0], c[1]); !errors.Is(err, auth.ErrBadLogin) {
			t.Errorf("Authenticate(%q): %v", c[0], err)
		}
	}

	// Creating over an existing email, in any letter case, changes nothing.
	if _, err := s.CreateSession(ctx, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"a@b.co", "A@B.CO"} {
		if _, err := s.CreateUser(ctx, email, "attacker-pass"); !errors.Is(err, auth.ErrUserExists) {
			t.Errorf("CreateUser(%q) over an existing account: %v", email, err)
		}
	}
	if _, err := s.Authenticate(ctx, "a@b.co", long); err != nil {
		t.Errorf("a refused create changed the password: %v", err)
	}
	if _, err := s.Authenticate(ctx, "a@b.co", "attacker-pass"); !errors.Is(err, auth.ErrBadLogin) {
		t.Error("the attacker's password works")
	}
	if count("users") != 1 || count("sessions") != 1 {
		t.Fatalf("a refused create touched things: users=%d sessions=%d", count("users"), count("sessions"))
	}

	// Resetting is explicit: same user, sessions ended.
	again, err := s.ResetUser(ctx, "A@b.co", "password456")
	if err != nil {
		t.Fatal(err)
	}
	if again != id {
		t.Errorf("a reset made a new user: %v then %v", id, again)
	}
	if count("users") != 1 || count("sessions") != 0 {
		t.Fatalf("users=%d sessions=%d", count("users"), count("sessions"))
	}
	if _, err := s.Authenticate(ctx, "a@b.co", long); !errors.Is(err, auth.ErrBadLogin) {
		t.Error("old password still works")
	}
	if _, err := s.Authenticate(ctx, "a@b.co", "password456"); err != nil {
		t.Error(err)
	}
	// A typo'd email can't be reset into a new account.
	if _, err := s.ResetUser(ctx, "typo@b.co", "password456"); !errors.Is(err, auth.ErrNoSuchUser) {
		t.Errorf("reset of an unknown email: %v", err)
	}
	if count("users") != 1 {
		t.Errorf("a reset created an account: users=%d", count("users"))
	}
	// A different email is a second account, and the first is left alone.
	other, err := s.CreateUser(ctx, "new@b.co", "password789")
	if err != nil {
		t.Fatal(err)
	}
	if other == id || count("users") != 2 {
		t.Fatalf("second account: other=%v users=%d", other, count("users"))
	}
	if _, err := s.Authenticate(ctx, "a@b.co", "password456"); err != nil {
		t.Errorf("adding a user broke the first one's login: %v", err)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s := auth.New(testutil.NewDB(t))
	if _, err := s.CreateUser(ctx, "a@b.co", "password123"); err != nil {
		t.Fatal(err)
	}
	id, err := s.Authenticate(ctx, "a@b.co", "password123")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	old, err := s.CreateSession(ctx, id, start)
	if err != nil {
		t.Fatal(err)
	}
	live := func(token string, at time.Time) bool {
		_, err := s.FindSession(ctx, token, at)
		if err != nil && !errors.Is(err, auth.ErrNoSession) {
			t.Fatal(err)
		}
		return err == nil
	}
	if !live(old, start) || live("", start) || live("forged", start) || live(old, start.Add(auth.SessionLifetime)) {
		t.Fatal("lookup")
	}

	v, _ := s.FindSession(ctx, old, start)
	if v.NeedsRotation(old, start.Add(23*time.Hour)) {
		t.Fatal("rotated too early")
	}
	day := start.Add(24 * time.Hour)
	if !v.NeedsRotation(old, day) {
		t.Fatal("should rotate")
	}
	fresh, ok, err := s.RotateSession(ctx, v, day)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	// A second request holding the stale session loses the race quietly.
	if _, ok, err := s.RotateSession(ctx, v, day); err != nil || ok {
		t.Fatal("double rotation", ok, err)
	}
	if !live(fresh, day) || !live(old, day.Add(4*time.Minute)) || live(old, day.Add(auth.SessionOverlap)) {
		t.Fatal("overlap")
	}
	prev, _ := s.FindSession(ctx, old, day)
	if prev.NeedsRotation(old, day.Add(48*time.Hour)) {
		t.Fatal("previous token must not rotate")
	}
	if !live(fresh, start.Add(auth.SessionLifetime+time.Hour)) {
		t.Fatal("rotation should extend the session")
	}

	if err := s.DeleteSession(ctx, old); err != nil || live(fresh, day) {
		t.Fatal("logout with previous token should end the session", err)
	}

	if _, err := s.CreateSession(ctx, id, start); err != nil {
		t.Fatal(err)
	}
	keep, err := s.CreateSession(ctx, id, day)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.PruneSessions(ctx, start.Add(auth.SessionLifetime))
	if err != nil || n != 1 || !live(keep, day) {
		t.Fatal("prune", n, err)
	}
}

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewDB(t)
	s := auth.New(db)
	now := time.Now()

	const old = "old-password-1"
	id, err := s.CreateUser(ctx, "a@b.co", old)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := s.CreateUser(ctx, "c@d.co", "other-password-1")
	if err != nil {
		t.Fatal(err)
	}
	here, err := s.CreateSession(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := s.CreateSession(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := s.CreateSession(ctx, otherID, now)
	if err != nil {
		t.Fatal(err)
	}
	live := func(token string) bool {
		_, err := s.FindSession(ctx, token, now)
		return err == nil
	}
	loginWorks := func(email, password string) bool {
		_, err := s.Authenticate(ctx, email, password)
		return err == nil
	}

	// Refused changes leave the password and every session alone.
	if err := s.ChangePassword(ctx, id, here, "wrong-password", "new-password-1"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Errorf("wrong current password: %v", err)
	}
	if err := s.ChangePassword(ctx, id, here, strings.Repeat("x", 73), "new-password-1"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Errorf("over-long current password: %v", err)
	}
	for name, next := range map[string]string{"short": "short", "long": strings.Repeat("x", 73), "same": old} {
		err := s.ChangePassword(ctx, id, here, old, next)
		if _, ok := apperr.Message(err); !ok {
			t.Errorf("%s new password should be invalid, got %v", name, err)
		}
	}
	if !loginWorks("a@b.co", old) || !live(here) || !live(elsewhere) {
		t.Fatal("a refused change altered the account")
	}

	if err := s.ChangePassword(ctx, id, here, old, "new-password-1"); err != nil {
		t.Fatal(err)
	}
	if !loginWorks("a@b.co", "new-password-1") || loginWorks("a@b.co", old) {
		t.Error("the password did not change")
	}
	if !live(here) {
		t.Error("the browser that changed the password was signed out")
	}
	if live(elsewhere) {
		t.Error("another browser's session survived the change")
	}
	if !live(theirs) || !loginWorks("c@d.co", "other-password-1") {
		t.Error("changing one password touched another account")
	}
}
