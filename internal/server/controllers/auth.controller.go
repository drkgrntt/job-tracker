package controllers

import (
	"context"
	"errors"
	"github.com/drkgrntt/appkit/oauth"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/auth"
	"job-tracker/internal/server/middleware"
	"job-tracker/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		app.Get("/health", func(c *fiber.Ctx) error {
			ctx, cancel := context.WithTimeout(c.UserContext(), time.Second)
			defer cancel()
			if err := d.DB.PingContext(ctx); err != nil {
				return c.Status(fiber.StatusServiceUnavailable).SendString("down")
			}
			return c.SendString("up")
		})

		app.Get("/login", func(c *fiber.Ctx) error {
			return Render(c, views.Login("", "", d.AccessFormURL != "", d.Mail != nil))
		})

		limit := middleware.RateLimit(10, 5*time.Minute, d.Now)
		// 10 failures an hour per address and account, 100 per account from
		// anywhere. Failures across all accounts are only logged: refusing on
		// them would let a stranger lock everyone out.
		perAccount := middleware.NewBudget(10, 100, time.Hour, d.Now)
		overall := middleware.NewBudget(500, 500, time.Hour, d.Now)
		const overallKey = "all"
		app.Post("/login", limit, func(c *fiber.Ctx) error {
			email := c.FormValue("email")
			key := middleware.AccountKey(email)
			client := middleware.ClientKey(c)
			tooMany := fiber.NewError(fiber.StatusTooManyRequests, "Too many failed logins. Try again in an hour.")
			if !perAccount.Take(client, key) {
				return tooMany
			}
			if !overall.Take(overallKey, overallKey) {
				slog.Warn("over 500 failed logins in an hour across all accounts")
			}

			userID, err := d.Auth.Authenticate(c.UserContext(), email, c.FormValue("password"))
			if errors.Is(err, auth.ErrBadLogin) {
				c.Status(fiber.StatusUnprocessableEntity)
				return Render(c, views.Login(email, "Wrong email or password.", d.AccessFormURL != "", d.Mail != nil))
			}
			if err != nil {
				return err
			}
			perAccount.Refund(client, key)
			overall.Refund(overallKey, overallKey)
			// Replace, don't accumulate, this browser's session.
			if err := d.Auth.DeleteSession(c.UserContext(), c.Cookies(middleware.CookieName)); err != nil {
				return err
			}
			token, err := d.Auth.CreateSession(c.UserContext(), userID, d.Now())
			if err != nil {
				return err
			}
			middleware.SetSessionCookie(c, token, d.SecureCookies)
			// Back to the consent page, for someone who came from an MCP client.
			return c.Redirect(oauth.AfterLogin(c, "/"), fiber.StatusSeeOther)
		})

		app.Post("/logout", func(c *fiber.Ctx) error {
			if err := d.Auth.DeleteSession(c.UserContext(), c.Cookies(middleware.CookieName)); err != nil {
				return err
			}
			middleware.ClearSessionCookie(c, d.SecureCookies)
			return c.Redirect("/login", fiber.StatusSeeOther)
		})
	})
}
