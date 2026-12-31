package middleware

import (
	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/httpx"
)

// SecurityHeaders sets the response headers. HSTS needs HTTPS, so it is off
// locally.
func SecurityHeaders(hsts bool) fiber.Handler {
	return httpx.SecurityHeaders(httpx.HeaderConfig{HSTS: hsts, ServiceWorker: "/static/sw.js"})
}

// FormActionCSP is the site's policy with one more origin allowed for form
// posts. Only the access-request page uses it.
func FormActionCSP(origin string) string { return httpx.FormActionCSP(origin) }

// AllowTurnstile lets the current page load Cloudflare's human check. Call it
// after the page's policy is set.
func AllowTurnstile(c *fiber.Ctx) { httpx.AllowTurnstile(c) }
