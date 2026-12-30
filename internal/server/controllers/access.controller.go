package controllers

import (
	"net/url"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/server/middleware"
	"job-tracker/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		// Public, so it is listed in middleware.public. Off unless ACCESS_FORM_URL
		// is set; the app stores nothing, the external form emails the owner.
		app.Get("/request-access", func(c *fiber.Ctx) error {
			if d.AccessFormURL == "" {
				return fiber.ErrNotFound
			}
			// Validated at startup, so the parse can't fail here.
			u, _ := url.Parse(d.AccessFormURL)
			c.Set(fiber.HeaderContentSecurityPolicy, middleware.FormActionCSP(u.Scheme+"://"+u.Host))
			if d.TurnstileSiteKey != "" {
				middleware.AllowTurnstile(c)
			}
			return Render(c, views.RequestAccess(d.AccessFormURL, d.TurnstileSiteKey))
		})
	})
}
