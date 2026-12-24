package controllers

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/dates"
)

// fail re-renders a form for the user's mistakes and passes other errors on.
func fail(c *fiber.Ctx, err error, render func(message string) error) error {
	msg, ok := apperr.Message(err)
	if !ok {
		return err
	}
	c.Status(fiber.StatusUnprocessableEntity)
	return render(msg)
}

func seeOther(c *fiber.Ctx, path string) error { return c.Redirect(path, fiber.StatusSeeOther) }

// formDate reads a date input; blank is no date.
func formDate(label, s string) (dates.Date, error) {
	if s == "" {
		return dates.Date{}, nil
	}
	d, err := dates.Parse(s)
	if err != nil {
		return d, apperr.Invalid(label + " must be a date.")
	}
	return d, nil
}

// optionalID reads a picker's value, where empty means none.
func optionalID(s string) (uuid.NullUUID, error) {
	if s == "" {
		return uuid.NullUUID{}, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.NullUUID{}, apperr.Invalid("Pick an entry from the list.")
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
