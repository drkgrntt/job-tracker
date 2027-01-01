package middleware

import (
	"context"

	"github.com/drkgrntt/appkit/usage"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/auth"
)

// The demo account is not counted: it is shared, so its numbers say nothing.

// Usage counts the pages served to signed-in people.
func Usage(r *usage.Recorder) fiber.Handler {
	return r.Middleware(func(c *fiber.Ctx) (usage.Who, bool) {
		user := UserID(c)
		return usage.Who{User: user}, user != uuid.Nil && user != auth.DemoUserID
	})
}

// UsageContext lets an MCP request's tool calls be counted and read.
func UsageContext(ctx context.Context, r *usage.Recorder, user uuid.UUID) context.Context {
	if user == auth.DemoUserID {
		return ctx
	}
	return r.Context(ctx, usage.Who{User: user})
}
