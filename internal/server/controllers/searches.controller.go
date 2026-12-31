package controllers

import (
	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/searches"
	"job-tracker/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		page := func(c *fiber.Ctx, newName, message string) error {
			list, err := searches.List(c.UserContext(), d.DB)
			if err != nil {
				return err
			}
			if message != "" {
				c.Status(fiber.StatusUnprocessableEntity)
			}
			return Render(c, views.Searches(views.SearchesPage{List: list, Location: zone(c, d), Message: message, NewName: newName}))
		}

		app.Get("/searches", func(c *fiber.Ctx) error { return page(c, "", "") })

		app.Post("/searches", func(c *fiber.Ctx) error {
			if _, err := searches.Start(c.UserContext(), d.DB, c.FormValue("name")); err != nil {
				return fail(c, err, func(msg string) error { return page(c, c.FormValue("name"), msg) })
			}
			return seeOther(c, "/")
		})

		app.Post("/searches/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if err := searches.Rename(c.UserContext(), d.DB, id, c.FormValue("name")); err != nil {
				return fail(c, err, func(msg string) error { return page(c, "", msg) })
			}
			return seeOther(c, "/searches")
		})

		app.Post("/searches/:id/activate", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if err := searches.Reopen(c.UserContext(), d.DB, id); err != nil {
				return fail(c, err, func(msg string) error { return page(c, "", msg) })
			}
			return seeOther(c, "/")
		})

		app.Post("/searches/:id/delete", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if err := searches.Delete(c.UserContext(), d.DB, id); err != nil {
				return fail(c, err, func(msg string) error { return page(c, "", msg) })
			}
			return seeOther(c, "/searches")
		})
	})
}
