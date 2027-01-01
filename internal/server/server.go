// Package server assembles the Fiber app.
package server

import (
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/drkgrntt/appkit/httpx"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/recover"

	"job-tracker/internal/apperr"
	"job-tracker/internal/server/controllers"
	"job-tracker/internal/server/deps"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/views"
	"job-tracker/web"
)

// accessFormURL keeps raw only if it is an absolute https URL. Anything else
// turns the request-access page off, with a warning at startup.
func accessFormURL(raw string) string {
	if raw == "" {
		return ""
	}
	if !httpx.ValidFormURL(raw) {
		slog.Warn("ACCESS_FORM_URL is not an absolute https URL; request access is off")
		return ""
	}
	return raw
}

// New builds the app. Middleware order matters: everything is registered before
// any route, so no route can skip auth.
func New(d deps.Deps, baseURL string) (*fiber.App, error) {
	d.AccessFormURL = accessFormURL(d.AccessFormURL)
	sameOrigin, err := middleware.SameOrigin(baseURL)
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(web.Static, "static")
	if err != nil {
		return nil, err
	}

	app := fiber.New(fiber.Config{
		// Without this, strings from a request are overwritten by the next one.
		Immutable: true,
		// Big enough for a 5 MB resume PDF in a form upload. /mcp has its own, smaller cap.
		BodyLimit:             6 << 20,
		ErrorHandler:          apperr.Handler,
		StrictRouting:         true,
		CaseSensitive:         true,
		ReadTimeout:           30 * time.Second,
		WriteTimeout:          60 * time.Second,
		IdleTimeout:           2 * time.Minute,
		DisableStartupMessage: true,
	})

	app.Use(recover.New(recover.Config{EnableStackTrace: true}))
	// First: a compressed body is decompressed with no size limit.
	app.Use(httpx.NoContentEncoding())
	app.Use(middleware.SecurityHeaders(d.SecureCookies))
	app.Use(sameOrigin)
	app.Use(middleware.Theme())
	app.Use(middleware.RequireAuth(d))
	// After auth: only signed-in pages are counted.
	app.Use(middleware.Usage(d.Usage))
	// The handler falls through on a missing file, and /static skips auth, so stop
	// there or a later catch-all route would be open.
	app.Use("/static", filesystem.New(filesystem.Config{Root: http.FS(static)}),
		func(*fiber.Ctx) error { return fiber.ErrNotFound })

	views.FeedbackOn = d.Desk != nil
	d.BaseURL = baseURL
	controllers.Mount(app, d)
	mountMCP(app, d, baseURL)
	mountUpload(app, d)
	return app, nil
}
