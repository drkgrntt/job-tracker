package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	passwords "github.com/drkgrntt/appkit/password"
	"github.com/drkgrntt/appkit/session/usersessions"
	"github.com/google/uuid"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/apperr"
)

// Authenticate returns the user's id, or ErrBadLogin.
func (s *Service) Authenticate(ctx context.Context, email, password string) (uuid.UUID, error) {
	return passwords.Authenticate(ctx, s.db, email, password)
}

// ErrUserExists means an account with that email is already there. Creating
// never touches an existing account; resetting one is a separate, explicit call.
var ErrUserExists = errors.New("an account with that email already exists")

// ErrNoSuchUser means there is no account with that email to reset.
var ErrNoSuchUser = errors.New("no account with that email")

// DemoPasswordMessage is why the demo account keeps its password.
const DemoPasswordMessage = "The demo account's password can't be changed."

// ErrWrongPassword means the current password given to ChangePassword is wrong.
var ErrWrongPassword = passwords.ErrWrongPassword

// CreateUser adds an account and returns its id. An email that is already
// taken (in any letter case) is refused with ErrUserExists and nothing changes.
func (s *Service) CreateUser(ctx context.Context, email, password string) (uuid.UUID, error) {
	email, hash, err := passwords.HashLogin(email, password)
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
	id, err := passwords.Reset(ctx, s.db, email, password, "reset user", s.Recover)
	if errors.Is(err, passwords.ErrNoUser) {
		return uuid.Nil, ErrNoSuchUser
	}
	return id, err
}

// Recover is what getting an account back does, by the operator's command or an
// emailed link, inside tx: someone else may have had it, so its sessions end and
// its API tokens are revoked.
func (s *Service) Recover(ctx context.Context, tx *sql.Tx, userID uuid.UUID) error {
	if err := s.EndSessions(ctx, tx, userID); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	return apitokens.RevokeAll(ctx, tx, userID)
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
	// No check of the stored email: only the new password is validated.
	return passwords.Change(ctx, s.db, userID, current, next, nil, func(ctx context.Context, tx *sql.Tx, userID uuid.UUID) error {
		if err := usersessions.EndAll(ctx, tx, userID); err != nil {
			return fmt.Errorf("end sessions: %w", err)
		}
		return nil
	})
}

// Email is the signed-in user's own address, for showing on their account page.
func (s *Service) Email(ctx context.Context, userID uuid.UUID) (string, error) {
	var email string
	if err := s.db.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, userID).Scan(&email); err != nil {
		return "", fmt.Errorf("find email: %w", err)
	}
	return email, nil
}
