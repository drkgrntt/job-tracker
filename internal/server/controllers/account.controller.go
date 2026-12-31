package controllers

import (
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/apperr"
	"job-tracker/internal/auth"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		// Whose account this is comes from the session, never from the form.
		// Guessing the current password from a stolen session is capped per user.
		guesses := middleware.NewBudget(10, 10, time.Hour, d.Now)

		page := func(c *fiber.Ctx, data views.AccountData) (err error) {
			data.Shared = middleware.UserID(c) == auth.DemoUserID
			if data.Email, err = d.Auth.Email(c.UserContext(), middleware.UserID(c)); err != nil {
				return err
			}
			return Render(c, views.Account(data))
		}

		app.Get("/account", func(c *fiber.Ctx) error { return page(c, views.AccountData{}) })

		app.Post("/account", func(c *fiber.Ctx) error {
			userID := middleware.UserID(c)
			if userID == auth.DemoUserID {
				return fiber.NewError(fiber.StatusForbidden, auth.DemoPasswordMessage)
			}
			key := userID.String()
			if !guesses.Take(key, key) {
				return fiber.NewError(fiber.StatusTooManyRequests, "Too many tries. Try again in an hour.")
			}
			current, next := c.FormValue("current_password"), c.FormValue("new_password")
			refuse := func(message string) error {
				guesses.Refund(key, key) // only a wrong current password counts as a guess
				c.Status(fiber.StatusUnprocessableEntity)
				return page(c, views.AccountData{Error: message})
			}
			if next != c.FormValue("confirm_password") {
				return refuse("The new passwords do not match.")
			}
			err := d.Auth.ChangePassword(c.UserContext(), userID, current, next)
			if errors.Is(err, auth.ErrWrongPassword) {
				c.Status(fiber.StatusUnprocessableEntity)
				return page(c, views.AccountData{Error: "The current password is wrong."})
			}
			if msg, ok := apperr.Message(err); ok {
				return refuse(msg)
			}
			if err != nil {
				return err
			}
			guesses.Refund(key, key)
			// Every session is gone, a copied cookie's too. Sign this browser back in.
			token, err := d.Auth.CreateSession(c.UserContext(), userID, d.Now())
			if err != nil {
				return err
			}
			middleware.SetSessionCookie(c, token, d.SecureCookies)
			return page(c, views.AccountData{Message: "Password changed."})
		})
	})
}
