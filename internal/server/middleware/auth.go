package middleware

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/drkgrntt/appkit/account"
	"github.com/drkgrntt/appkit/oauth"
	"github.com/drkgrntt/appkit/session"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/auth"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/userctx"
)

// CookieName holds the session token.
const CookieName = "jobs_session"

const localUserID = "userID"

// public is every path reachable without a session. RequireAuth runs for all
// routes, so a new route is protected unless it is added here.
func public(path string) bool {
	// Forgot password and the two emailed links are used signed out.
	return account.Public(path) || oauth.Public(path) || path == "/login" || path == "/request-access" || path == "/health" || path == MCPPath || strings.HasPrefix(path, UploadPrefix) || strings.HasPrefix(path, "/static/")
}

// RequireAuth loads the session, rotating it about once a day.
func RequireAuth(d deps.Deps) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if public(c.Path()) {
			return c.Next()
		}
		token, now := c.Cookies(CookieName), d.Now()
		sess, err := d.Auth.FindSession(c.UserContext(), token, now)
		if errors.Is(err, auth.ErrNoSession) {
			return session.SignedOut(c)
		}
		if err != nil {
			return err
		}
		if sess.NeedsRotation(token, now) {
			fresh, rotated, err := d.Auth.RotateSession(c.UserContext(), sess, now)
			if err != nil {
				slog.Error("rotate session", "error", err) // the current token still works
			} else if rotated {
				SetSessionCookie(c, fresh, d.SecureCookies)
			}
		}
		c.Locals(localUserID, sess.UserID)
		// Every data call reads the user from this context, never from the request.
		c.SetUserContext(userctx.With(c.UserContext(), sess.UserID))
		return c.Next()
	}
}

// UserID is the signed-in user.
func UserID(c *fiber.Ctx) uuid.UUID {
	id, _ := c.Locals(localUserID).(uuid.UUID)
	return id
}

// SetSessionCookie sends the token to the browser.
func SetSessionCookie(c *fiber.Ctx, token string, secure bool) {
	session.SetCookie(c, CookieName, token, secure)
}

// ClearSessionCookie expires the cookie.
func ClearSessionCookie(c *fiber.Ctx, secure bool) {
	session.ClearCookie(c, CookieName, secure)
}
