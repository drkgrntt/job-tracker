package controllers

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/views"
	"job-tracker/internal/wins"
)

func winForm(c *fiber.Ctx) views.WinForm {
	return views.WinForm{PastJobID: c.FormValue("past_job_id"), Title: c.FormValue("title"),
		Story: c.FormValue("story"), Skills: c.FormValue("skills")}
}

func (c2 winFormInput) toInput() (wins.WinInput, error) {
	job, err := optionalID(c2.PastJobID)
	if err != nil {
		return wins.WinInput{}, err
	}
	return wins.WinInput{PastJobID: job, Title: c2.Title, Story: c2.Story, Skills: wins.ParseSkills(c2.Skills)}, nil
}

type winFormInput views.WinForm

func jobForm(c *fiber.Ctx) views.PastJobForm {
	return views.PastJobForm{Employer: c.FormValue("employer"), Title: c.FormValue("title"),
		StartedOn: c.FormValue("started_on"), EndedOn: c.FormValue("ended_on"),
		Pros: c.FormValue("pros"), Cons: c.FormValue("cons"), Notes: c.FormValue("notes")}
}

func (f jobFormInput) toInput() (wins.PastJobInput, error) {
	started, err := formDate("Started", f.StartedOn)
	if err != nil {
		return wins.PastJobInput{}, err
	}
	ended, err := formDate("Ended", f.EndedOn)
	if err != nil {
		return wins.PastJobInput{}, err
	}
	return wins.PastJobInput{Employer: f.Employer, Title: f.Title, StartedOn: started, EndedOn: ended,
		Pros: f.Pros, Cons: f.Cons, Notes: f.Notes}, nil
}

type jobFormInput views.PastJobForm

func init() {
	Register(func(app fiber.Router, d Deps) {
		app.Get("/wins", func(c *fiber.Ctx) error {
			p := views.WinsPage{Query: c.Query("q"), Skill: c.Query("skill")}
			var err error
			if p.List, p.More, err = wins.Search(c.UserContext(), d.DB, wins.Filter{Query: p.Query, Skill: p.Skill}); err != nil {
				return err
			}
			if p.Skills, err = wins.SkillCounts(c.UserContext(), d.DB); err != nil {
				return err
			}
			return Render(c, views.Wins(p))
		})

		edit := func(c *fiber.Ctx, heading, action string, f views.WinForm, message string) error {
			jobs, err := wins.JobOptions(c.UserContext(), d.DB)
			if err != nil {
				return err
			}
			return Render(c, views.WinEdit(heading, action, jobs, f, message))
		}

		app.Get("/wins/new", func(c *fiber.Ctx) error {
			return edit(c, "New win", "/wins", views.WinForm{PastJobID: c.Query("past_job_id")}, "")
		})

		app.Post("/wins", func(c *fiber.Ctx) error {
			f := winForm(c)
			in, err := winFormInput(f).toInput()
			if err == nil {
				_, err = wins.CreateWin(c.UserContext(), d.DB, in)
			}
			if err != nil {
				return fail(c, err, func(msg string) error { return edit(c, "New win", "/wins", f, msg) })
			}
			return seeOther(c, "/wins")
		})

		app.Get("/wins/:id/edit", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			w, err := wins.GetWin(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			return edit(c, "Edit win", "/wins/"+id.String(),
				views.WinForm{PastJobID: w.JobID, Title: w.Title, Story: w.Story, Skills: strings.Join(w.Skills, ", ")}, "")
		})

		app.Post("/wins/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			f := winForm(c)
			in, err := winFormInput(f).toInput()
			if err == nil {
				err = wins.UpdateWin(c.UserContext(), d.DB, id, in)
			}
			if err != nil {
				return fail(c, err, func(msg string) error { return edit(c, "Edit win", "/wins/"+id.String(), f, msg) })
			}
			return seeOther(c, "/wins")
		})

		app.Get("/jobs", func(c *fiber.Ctx) error {
			q := c.Query("q")
			list, more, err := wins.Jobs(c.UserContext(), d.DB, q)
			if err != nil {
				return err
			}
			return Render(c, views.Jobs(list, q, more))
		})

		app.Get("/jobs/new", func(c *fiber.Ctx) error {
			return Render(c, views.JobEdit("New past job", "/jobs", "/jobs", views.PastJobForm{}, ""))
		})

		app.Post("/jobs", func(c *fiber.Ctx) error {
			f := jobForm(c)
			in, err := jobFormInput(f).toInput()
			var created uuid.UUID
			if err == nil {
				created, err = wins.CreateJob(c.UserContext(), d.DB, in)
			}
			if err != nil {
				return fail(c, err, func(msg string) error {
					return Render(c, views.JobEdit("New past job", "/jobs", "/jobs", f, msg))
				})
			}
			return seeOther(c, "/jobs/"+created.String())
		})

		app.Get("/jobs/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			job, err := wins.GetJob(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			list, _, err := wins.Search(c.UserContext(), d.DB, wins.Filter{JobID: nullID(id)})
			if err != nil {
				return err
			}
			return Render(c, views.JobShow(job, list))
		})

		app.Get("/jobs/:id/edit", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			j, err := wins.GetJob(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			path := "/jobs/" + id.String()
			return Render(c, views.JobEdit("Edit past job", path, path, views.PastJobForm{
				Employer: j.Employer, Title: j.Title, StartedOn: j.StartedOn.String(), EndedOn: j.EndedOn.String(),
				Pros: j.Pros, Cons: j.Cons, Notes: j.Notes}, ""))
		})

		app.Post("/jobs/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			path, f := "/jobs/"+id.String(), jobForm(c)
			in, err := jobFormInput(f).toInput()
			if err == nil {
				err = wins.UpdateJob(c.UserContext(), d.DB, id, in)
			}
			if err != nil {
				return fail(c, err, func(msg string) error {
					return Render(c, views.JobEdit("Edit past job", path, path, f, msg))
				})
			}
			return seeOther(c, path)
		})
	})
}
