package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/mcp"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/userctx"
)

// mountMCP adds the MCP endpoint. It is outside the session middleware, so
// every check happens here, before the protocol handler sees the request.
func mountMCP(app *fiber.App, d deps.Deps, baseURL string) {
	handler := mcp.NewHandler(mcp.Config{DB: d.DB, Location: d.Location, Now: d.Now, BaseURL: baseURL})
	failures := middleware.NewFailureLimiter(10, 5*time.Minute, d.Now)

	unauthorized := func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderWWWAuthenticate, "Bearer")
		return c.Status(fiber.StatusUnauthorized).SendString("A valid API token is required.")
	}
	serve := func(c *fiber.Ctx) error {
		if from := c.Get(fiber.HeaderOrigin); from != "" && !middleware.OriginMatches(baseURL, from) {
			return fiber.NewError(fiber.StatusForbidden, "Cross-origin request refused.")
		}
		if failures.Blocked(c) {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many bad tokens. Wait a few minutes.")
		}
		scheme, bearer, _ := strings.Cut(c.Get(fiber.HeaderAuthorization), " ")
		if bearer = strings.TrimSpace(bearer); !strings.EqualFold(scheme, "Bearer") || bearer == "" {
			return unauthorized(c)
		}
		token, err := apitokens.Authenticate(c.UserContext(), d.DB, bearer, d.Now())
		if errors.Is(err, apitokens.ErrNoToken) {
			failures.Fail(c)
			return unauthorized(c)
		}
		if err != nil {
			return err
		}
		return adaptor.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The request's own context is fasthttp's, which is reused after the
			// response, so give the SDK a plain one.
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			handler.ServeHTTP(w, r.WithContext(mcp.WithWrite(userctx.With(ctx, token.UserID), token.CanWrite)))
		}))(c)
	}
	app.Get(middleware.MCPPath, serve)
	app.Post(middleware.MCPPath, serve)
	app.Delete(middleware.MCPPath, serve)
}
