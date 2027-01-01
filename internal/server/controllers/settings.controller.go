package controllers

import (
	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/theme"

	"job-tracker/internal/auth"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		app.Get("/settings", func(c *fiber.Ctx) error {
			return Render(c, views.Settings(middleware.UserID(c) == auth.DemoUserID))
		})

		// The choice is a cookie for this browser, so it needs no role.
		app.Post(theme.Path, theme.Handler(d.SecureCookies, d.Now))
	})
}
