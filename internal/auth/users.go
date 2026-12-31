package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/apperr"
)

const (
	minPassword = 8
	maxPassword = 72 // bcrypt ignores anything longer
	bcryptCost  = 12
)

// dummyHash is compared when the email is unknown, so that a login takes as
// long as a wrong password does and doesn't reveal which emails exist.
var dummyHash = func() []byte {
	h, err := bcrypt.GenerateFromPassword([]byte("no account has this password"), bcryptCost)
	if err != nil {
		panic(err)
	}
	return h
}()

// Authenticate returns the user's id, or ErrBadLogin.
func (s *Service) Authenticate(ctx context.Context, email, password string) (uuid.UUID, error) {
	var (
		id    uuid.UUID
		hash  []byte
		found = true
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, password_hash FROM users WHERE lower(email) = lower($1)`,
		strings.TrimSpace(email)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		found, hash = false, dummyHash
	} else if err != nil {
		return uuid.Nil, fmt.Errorf("find user: %w", err)
	}

	tooLong := len(password) > maxPassword
	if tooLong {
		password = password[:maxPassword]
	}
	match := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	if !found || !match || tooLong {
		return uuid.Nil, ErrBadLogin
	}
	return id, nil
}

// ErrUserExists means an account with that email is already there. Creating
// never touches an existing account; resetting one is a separate, explicit call.
var ErrUserExists = errors.New("an account with that email already exists")

// ErrNoSuchUser means there is no account with that email to reset.
var ErrNoSuchUser = errors.New("no account with that email")

// DemoPasswordMessage is why the demo account keeps its password.
const DemoPasswordMessage = "The demo account's password can't be changed."

// ErrWrongPassword means the current password given to ChangePassword is wrong.
var ErrWrongPassword = errors.New("the current password is wrong")

// hashed checks the email and password and returns the bcrypt hash.
func hashed(email, password string) (string, error) {
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return "", apperr.Invalid("Enter a valid email address.")
	}
	return hashPassword(password)
}

// hashPassword checks the password's length and returns the bcrypt hash.
func hashPassword(password string) (string, error) {
	if len(password) < minPassword || len(password) > maxPassword {
		return "", apperr.Invalid(fmt.Sprintf("Password must be %d to %d bytes.", minPassword, maxPassword))
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(h), nil
}

// CreateUser adds an account and returns its id. An email that is already
// taken (in any letter case) is refused with ErrUserExists and nothing changes.
func (s *Service) CreateUser(ctx context.Context, email, password string) (uuid.UUID, error) {
	email = strings.TrimSpace(email)
	hash, err := hashed(email, password)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash) VALUES ($1, $2)
		ON CONFLICT (lower(email)) DO NOTHING RETURNING id`, email, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrUserExists
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

// ResetUser sets a new password for an existing account, ends that user's
// sessions and revokes that user's API tokens. Other users are untouched. An
// email with no account is refused with ErrNoSuchUser, so a typo can't make one.
func (s *Service) ResetUser(ctx context.Context, email, password string) (uuid.UUID, error) {
	email = strings.TrimSpace(email)
	hash, err := hashed(email, password)
	if err != nil {
		return uuid.Nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	var id uuid.UUID
	err = tx.QueryRowContext(ctx, `
		UPDATE users SET password_hash = $2, updated_at = now() WHERE lower(email) = lower($1) RETURNING id`,
		email, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNoSuchUser
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("reset user: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
		return uuid.Nil, fmt.Errorf("end sessions: %w", err)
	}
	if err := apitokens.RevokeAll(ctx, tx, id); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit()
}

// ChangePassword is a signed-in user changing their own password. It needs the
// current password, refuses a new one that is the same, and ends all of that
// user's sessions, so the caller signs this browser in again. API tokens are
// left alone, unlike ResetUser: this is the owner's own choice, not a recovery.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, current, next string) error {
	// The demo login is shared. ResetUser, the operator's command, still works.
	if userID == DemoUserID {
		return apperr.Invalid(DemoPasswordMessage)
	}
	var hash []byte
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWrongPassword
	}
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}
	if len(current) > maxPassword || bcrypt.CompareHashAndPassword(hash, []byte(current)) != nil {
		return ErrWrongPassword
	}
	if next == current {
		return apperr.Invalid("The new password must be different from the current one.")
	}
	newHash, err := hashPassword(next)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, userID, newHash); err != nil {
		return fmt.Errorf("change password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	return tx.Commit()
}

// Email is the signed-in user's own address, for showing on their account page.
func (s *Service) Email(ctx context.Context, userID uuid.UUID) (string, error) {
	var email string
	if err := s.db.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, userID).Scan(&email); err != nil {
		return "", fmt.Errorf("find email: %w", err)
	}
	return email, nil
}
