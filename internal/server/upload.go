package server

import (
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/server/deps"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/uploadlinks"
)

// mountUpload adds PUT /upload/:secret, the target of the one-time links from
// get_resume_upload_url. It is outside the session middleware on purpose: the
// secret names the user and the application, nothing in the request does. Only
// PUT is routed, so every other verb is a 404 or 405.
func mountUpload(app *fiber.App, d deps.Deps) {
	failures := middleware.NewFailureLimiter(10, 5*time.Minute, d.Now)
	app.Put(middleware.UploadPrefix+":secret", func(c *fiber.Ctx) error {
		if failures.Blocked(c) {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many bad links. Wait a few minutes.")
		}
		filename := strings.TrimSpace(c.Query("filename", "resume.pdf"))
		// Body is only valid until the handler returns, and AddPDF stores a copy.
		pdf, err := uploadlinks.Redeem(c.UserContext(), d.DB, c.Params("secret"), filename, c.Body(), d.Now())
		if errors.Is(err, uploadlinks.ErrNoLink) {
			failures.Fail(c)
			return fiber.NewError(fiber.StatusNotFound, "This link is not valid. Ask for a new one.")
		}
		if err != nil {
			return err
		}
		return c.Status(fiber.StatusCreated).JSON(pdf)
	})
}
