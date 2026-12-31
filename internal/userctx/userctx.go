// Package userctx carries the signed-in user through a request. Every query on
// a user's data takes the user from here, so one user can never reach another's
// rows. A missing user is an error, never a default.
package userctx

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrNoUser means a data call was made with no user in its context. It is a
// bug in the caller, so it surfaces as a server error, never as empty results.
var ErrNoUser = errors.New("no user in context")

// DemoUserID is the account scripts/demo-seed.sql makes. Its login is handed to
// outsiders, so it is refused what could lock others out or outlive a reset.
var DemoUserID = uuid.MustParse("de300000-0000-4000-8000-000000000002")

type key struct{}

// With returns a context that acts for the user.
func With(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, key{}, id)
}

// From is the user the context acts for.
func From(ctx context.Context) (uuid.UUID, error) {
	id, ok := ctx.Value(key{}).(uuid.UUID)
	if !ok || id == uuid.Nil {
		return uuid.Nil, ErrNoUser
	}
	return id, nil
}
