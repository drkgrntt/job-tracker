// Package apitokens holds the bearer tokens that let MCP clients in. The store
// is appkit's userkeys; this file names the app's token prefix and lifetime, and
// refuses the demo account.
package apitokens

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"github.com/drkgrntt/appkit/apikey"
	"github.com/drkgrntt/appkit/apikey/userkeys"

	"job-tracker/internal/apperr"
	"job-tracker/internal/userctx"
)

// Lifetime is how long a new token works. A client needs a new token after
// that; the Tokens page shows the date.
const Lifetime = 365 * 24 * time.Hour

// ErrNoToken means the token is unknown, revoked or expired.
var ErrNoToken = apikey.ErrNoToken

// Token is one token's record. The token itself is not kept. A nil ExpiresAt is
// a token made before expiry existed: it never lapses.
type Token = userkeys.Token

var store = userkeys.New("jobs_", Lifetime)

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
	return store.Create(ctx, db, userID, name, canWrite, now)
}

// List returns tokens, live ones first, newest first.
func List(ctx context.Context, db *sql.DB) ([]Token, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return store.List(ctx, db, userID)
}

// Get returns one token.
func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Token, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Token{}, err
	}
	return store.Get(ctx, db, userID, id)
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
	return store.Revoke(ctx, db, userID, id, now)
}

// RevokeAll turns off every live token of one user, as part of an account reset.
func RevokeAll(ctx context.Context, tx *sql.Tx, userID uuid.UUID) error {
	return store.RevokeAll(ctx, tx, userID)
}

// Authenticate returns the live, unexpired token matching secret, or ErrNoToken.
func Authenticate(ctx context.Context, db *sql.DB, secret string, now time.Time) (Token, error) {
	return store.Authenticate(ctx, db, secret, now)
}
