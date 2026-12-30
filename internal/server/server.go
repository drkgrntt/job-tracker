// Package server assembles the Fiber app.
package server

import (
	"io/fs"
	"net/http"
	"time"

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

// New builds the app. Middleware order matters: everything is registered before
// any route, so no route can skip auth.
func New(d deps.Deps, baseURL string) (*fiber.App, error) {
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
	app.Use(middleware.SecurityHeaders(d.SecureCookies))
	app.Use(sameOrigin)
	app.Use(middleware.RequireAuth(d))
	// The handler falls through on a missing file, and /static skips auth, so stop
	// there or a later catch-all route would be open.
	app.Use("/static", filesystem.New(filesystem.Config{Root: http.FS(static)}),
		func(*fiber.Ctx) error { return fiber.ErrNotFound })

	views.FeedbackOn = d.Desk != nil
	controllers.Mount(app, d)
	mountMCP(app, d, baseURL)
	mountUpload(app, d)
	return app, nil
}
