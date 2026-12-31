// Package apitokens holds the bearer tokens that let MCP clients in. Only a
// SHA-256 of each token is stored; the tokens are random, so no salt is needed.
package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/userctx"
)

const (
	prefix  = "jobs_"
	maxName = 100
	maxList = 200
	// touchEvery keeps a busy client from writing last_used_at on every call.
	touchEvery = 5 * time.Minute
	// Lifetime is how long a new token works. A client needs a new token after
	// that; the Tokens page shows the date.
	Lifetime = 365 * 24 * time.Hour
)

// ErrNoToken means the token is unknown, revoked or expired.
var ErrNoToken = errors.New("no such API token")

// Token is one token's record. The token itself is not kept.
type Token struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Name       string
	CanWrite   bool
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	// ExpiresAt is nil for tokens made before expiry existed: they never lapse.
	ExpiresAt *time.Time
	CreatedAt time.Time
}

// Expired reports whether the token has lapsed at now.
func (t Token) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// errDemo keeps the shared demo login from making or revoking tokens.
var errDemo = apperr.Invalid("The demo account can't make or revoke API tokens.")

// Create makes a token that expires Lifetime after now, and returns it. This is
// the only time it can be read.
func Create(ctx context.Context, db *sql.DB, name string, canWrite bool, now time.Time) (string, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return "", err
	}
	if userID == userctx.DemoUserID {
		return "", errDemo
	}
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", apperr.Invalid("Enter a name.")
	case !utf8.ValidString(name) || strings.ContainsRune(name, 0):
		return "", apperr.Invalid("Name has characters that can't be saved.")
	case utf8.RuneCountInString(name) > maxName:
		return "", apperr.Invalid("Name is limited to 100 characters.")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random token: %w", err)
	}
	secret := prefix + base64.RawURLEncoding.EncodeToString(b)
	_, err = db.ExecContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, can_write, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		userID, name, hash(secret), canWrite, now.Add(Lifetime))
	if err != nil {
		return "", fmt.Errorf("create API token: %w", err)
	}
	return secret, nil
}

// List returns tokens, live ones first, newest first.
func List(ctx context.Context, db *sql.DB) ([]Token, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, name, can_write, last_used_at, revoked_at, expires_at, created_at FROM api_tokens
		WHERE user_id = $1
		ORDER BY revoked_at IS NOT NULL, created_at DESC, id LIMIT $2`, userID, maxList)
	if err != nil {
		return nil, fmt.Errorf("list API tokens: %w", err)
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		var t Token
		if err := rows.Scan(&t.ID, &t.Name, &t.CanWrite, &t.LastUsedAt, &t.RevokedAt, &t.ExpiresAt, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("list API tokens: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get returns one token.
func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Token, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Token{}, err
	}
	t := Token{ID: id, UserID: userID}
	err = db.QueryRowContext(ctx,
		`SELECT name, can_write, last_used_at, revoked_at, expires_at, created_at FROM api_tokens WHERE id = $1 AND user_id = $2`, id, userID).
		Scan(&t.Name, &t.CanWrite, &t.LastUsedAt, &t.RevokedAt, &t.ExpiresAt, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, apperr.ErrNotFound
	}
	if err != nil {
		return Token{}, fmt.Errorf("get API token: %w", err)
	}
	return t, nil
}

// Revoke turns a token off for good. Revoking twice keeps the first time.
func Revoke(ctx context.Context, db *sql.DB, id uuid.UUID, now time.Time) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	if userID == userctx.DemoUserID {
		return errDemo
	}
	res, err := db.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at = COALESCE(revoked_at, $2) WHERE id = $1 AND user_id = $3`, id, now, userID)
	if err != nil {
		return fmt.Errorf("revoke API token: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("revoke API token: %w", err)
	}
	if n == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

// RevokeAll turns off every live token of one user, as part of an account reset.
func RevokeAll(ctx context.Context, tx *sql.Tx, userID uuid.UUID) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return fmt.Errorf("revoke API tokens: %w", err)
	}
	return nil
}

// Authenticate returns the live, unexpired token matching secret, or ErrNoToken.
func Authenticate(ctx context.Context, db *sql.DB, secret string, now time.Time) (Token, error) {
	var t Token
	if !strings.HasPrefix(secret, prefix) {
		return t, ErrNoToken
	}
	// The token itself proves whose it is, so this is the one lookup with no user.
	err := db.QueryRowContext(ctx, `
		-- tenant:exempt a token hash is unique across users and names its owner
		SELECT id, user_id, name, can_write, last_used_at, expires_at, created_at FROM api_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > $2)`, hash(secret), now).
		Scan(&t.ID, &t.UserID, &t.Name, &t.CanWrite, &t.LastUsedAt, &t.ExpiresAt, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoToken
	}
	if err != nil {
		return t, fmt.Errorf("find API token: %w", err)
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= touchEvery {
		if _, err := db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = $2 WHERE id = $1 AND user_id = $3`, t.ID, now, t.UserID); err != nil {
			return t, fmt.Errorf("mark API token used: %w", err)
		}
		t.LastUsedAt = &now
	}
	return t, nil
}
