package controllers

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"job-tracker/internal/dates"
)

// zoneCookie is set by app.js to the browser's IANA zone name.
const zoneCookie = "tz"

// zone is where this web request's user is: the browser's zone, or the
// configured one when the cookie is missing or unusable. The value is only ever
// given to LoadLocation. MCP and background jobs have no browser and use
// d.Location directly.
func zone(c *fiber.Ctx, d Deps) *time.Location {
	name := c.Cookies(zoneCookie)
	// LoadLocation reads "" as UTC and "Local" as the server's own zone.
	if name == "" || name == "Local" || len(name) > 64 {
		return d.Location
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return d.Location
	}
	return loc
}

// today is the current date where this web request's user is.
func today(c *fiber.Ctx, d Deps) dates.Date { return dates.Today(d.Now(), zone(c, d)) }
