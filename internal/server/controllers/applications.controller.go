package controllers

import (
	"io"
	"mime"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/documents"
	"job-tracker/internal/searches"
	"job-tracker/internal/views"
)

func applicationForm(c *fiber.Ctx) views.ApplicationForm {
	return views.ApplicationForm{
		Company: c.FormValue("company"), Role: c.FormValue("role"), ListingURL: c.FormValue("listing_url"),
		ListingText: c.FormValue("listing_text"), AppliedOn: c.FormValue("applied_on"), PayNote: c.FormValue("pay_note"),
		Notes: c.FormValue("notes"), ResumeDocURL: c.FormValue("resume_doc_url"), Status: c.FormValue("status"),
		FollowUpOn: c.FormValue("follow_up_on"), Contact: c.FormValue("contact"), Priority: c.FormValue("priority"),
	}
}

func (f formInput) toInput() (applications.Input, error) {
	applied, err := formDate("Applied on", f.AppliedOn)
	if err != nil {
		return applications.Input{}, err
	}
	followUp, err := formDate("Follow up on", f.FollowUpOn)
	if err != nil {
		return applications.Input{}, err
	}
	return applications.Input{
		Company: f.Company, Role: f.Role, ListingURL: f.ListingURL, ListingText: f.ListingText, AppliedOn: applied,
		PayNote: f.PayNote, Notes: f.Notes, ResumeDocURL: f.ResumeDocURL,
		FollowUpOn: followUp, Contact: f.Contact, Priority: f.Priority,
	}, nil
}

type formInput views.ApplicationForm

func documentInput(c *fiber.Ctx) documents.Input {
	return documents.Input{Kind: c.FormValue("kind"), Title: c.FormValue("title"), Body: c.FormValue("body")}
}

func init() {
	Register(func(app fiber.Router, d Deps) {
		app.Get("/", func(c *fiber.Ctx) error {
			p := views.ApplicationsPage{Query: c.Query("q"), Status: c.Query("status"), Priority: c.Query("priority"),
				Sort: c.Query("sort"), Location: zone(c, d)}
			var err error
			if p.Active, err = searches.Active(c.UserContext(), d.DB); err != nil {
				return err
			}
			p.Search = p.Active
			if raw := c.Query("search"); raw != "" {
				id, perr := uuid.Parse(raw)
				if perr != nil {
					return seeOther(c, "/")
				}
				// Someone else's search is a 404, the same as any other record.
				if p.Search, err = searches.Get(c.UserContext(), d.DB, id); err != nil {
					return err
				}
			}
			p.List, p.More, err = applications.List(c.UserContext(), d.DB,
				applications.Filter{Query: p.Query, Status: p.Status, Priority: p.Priority, Sort: p.Sort, SearchID: p.Search.ID})
			if err != nil {
				// A made-up status in the address bar is a mistake to show, not a crash.
				if _, ok := apperr.Message(err); ok {
					return seeOther(c, "/")
				}
				return err
			}
			if p.Counts, err = applications.Counts(c.UserContext(), d.DB, p.Search.ID); err != nil {
				return err
			}
			// Follow-ups due in the next week, or already late. Only the active search has any.
			p.Today = today(c, d)
			if p.Search.Active {
				p.Due, _, err = applications.List(c.UserContext(), d.DB,
					applications.Filter{FollowUpBy: p.Today.AddDays(7), Sort: "follow_up", SearchID: p.Search.ID})
				if err != nil {
					return err
				}
			}
			return Render(c, views.Applications(p))
		})

		// Before /applications/:id, which would otherwise take "new" as an id.
		app.Get("/applications/new", func(c *fiber.Ctx) error {
			return Render(c, views.ApplicationEdit("New application", "/applications", "/", true,
				views.ApplicationForm{Status: "applied", Today: today(c, d).String()}, ""))
		})

		app.Post("/applications", func(c *fiber.Ctx) error {
			f := applicationForm(c)
			f.Today = today(c, d).String()
			in, err := formInput(f).toInput()
			var id uuid.UUID
			if err == nil {
				id, err = applications.Create(c.UserContext(), d.DB, in, f.Status, today(c, d))
			}
			if err != nil {
				return fail(c, err, func(msg string) error {
					return Render(c, views.ApplicationEdit("New application", "/applications", "/", true, f, msg))
				})
			}
			return seeOther(c, "/applications/"+id.String())
		})

		show := func(c *fiber.Ctx, message string, draft *documents.Input) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			a, err := applications.Get(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			p := views.ApplicationPage{App: a, Location: zone(c, d), Message: message, Draft: draft}
			if p.Events, err = applications.Events(c.UserContext(), d.DB, id); err != nil {
				return err
			}
			if p.Docs, err = documents.ForApplication(c.UserContext(), d.DB, id); err != nil {
				return err
			}
			if p.PDFs, err = documents.PDFs(c.UserContext(), d.DB, id); err != nil {
				return err
			}
			if message != "" {
				c.Status(fiber.StatusUnprocessableEntity)
			}
			return Render(c, views.ApplicationShow(p))
		}

		app.Get("/applications/:id", func(c *fiber.Ctx) error { return show(c, "", nil) })

		app.Get("/applications/:id/edit", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			a, err := applications.Get(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			f := views.ApplicationForm{
				Company: a.Company, Role: a.Role, ListingURL: a.ListingURL, ListingText: a.ListingText,
				AppliedOn: a.AppliedOn.String(), PayNote: a.PayNote, Notes: a.Notes, ResumeDocURL: a.ResumeDocURL,
				FollowUpOn: a.FollowUpOn.String(), Contact: a.Contact, Priority: a.Priority,
				ListingLocked: a.ListingText != "",
			}
			path := "/applications/" + id.String()
			return Render(c, views.ApplicationEdit("Edit application", path, path, false, f, ""))
		})

		app.Post("/applications/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			path := "/applications/" + id.String()
			cur, err := applications.Get(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			f := applicationForm(c)
			// A saved snapshot is not on the form, so carry it over.
			f.ListingLocked = cur.ListingText != ""
			if f.ListingLocked {
				f.ListingText = cur.ListingText
			}
			in, err := formInput(f).toInput()
			if err == nil {
				err = applications.Update(c.UserContext(), d.DB, id, in)
			}
			if err != nil {
				return fail(c, err, func(msg string) error {
					return Render(c, views.ApplicationEdit("Edit application", path, path, false, f, msg))
				})
			}
			return seeOther(c, path)
		})

		app.Post("/applications/:id/status", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if err := applications.SetStatus(c.UserContext(), d.DB, id, c.FormValue("status"), c.FormValue("note"), today(c, d)); err != nil {
				return fail(c, err, func(msg string) error { return show(c, msg, nil) })
			}
			return seeOther(c, "/applications/"+id.String())
		})

		app.Post("/applications/:id/documents", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			in := documentInput(c)
			if _, err := documents.Add(c.UserContext(), d.DB, id, in); err != nil {
				return fail(c, err, func(msg string) error { return show(c, msg, &in) })
			}
			return seeOther(c, "/applications/"+id.String())
		})

		app.Get("/documents/:id/edit", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			doc, err := documents.Get(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			return Render(c, views.DocumentEdit(doc.ApplicationID, id,
				documents.Input{Kind: doc.Kind, Title: doc.Title, Body: doc.Body}, ""))
		})

		app.Post("/documents/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			doc, err := documents.Get(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			in := documentInput(c)
			if err := documents.Update(c.UserContext(), d.DB, id, in); err != nil {
				return fail(c, err, func(msg string) error {
					return Render(c, views.DocumentEdit(doc.ApplicationID, id, in, msg))
				})
			}
			return seeOther(c, "/applications/"+doc.ApplicationID.String())
		})

		app.Post("/applications/:id/pdfs", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			upload := func() error {
				fh, err := c.FormFile("pdf")
				if err != nil {
					return apperr.Invalid("Choose a PDF file.")
				}
				if fh.Size > documents.PDFMax {
					return apperr.Invalid("The PDF is over 5 MB.")
				}
				file, err := fh.Open()
				if err != nil {
					return err
				}
				defer file.Close()
				data, err := io.ReadAll(io.LimitReader(file, documents.PDFMax+1))
				if err != nil {
					return err
				}
				_, err = documents.AddPDF(c.UserContext(), d.DB, id, fh.Filename, data)
				return err
			}
			if err := upload(); err != nil {
				return fail(c, err, func(msg string) error { return show(c, msg, nil) })
			}
			return seeOther(c, "/applications/"+id.String())
		})

		app.Get("/pdfs/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			name, data, err := documents.GetPDF(c.UserContext(), d.DB, id)
			if err != nil {
				return err
			}
			c.Set(fiber.HeaderContentType, "application/pdf")
			c.Set(fiber.HeaderContentDisposition, mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			return c.Send(data)
		})

		app.Get("/library", func(c *fiber.Ctx) error {
			p := views.LibraryPage{Query: c.Query("q"), Kind: c.Query("kind")}
			if p.Kind != documents.CoverLetter && p.Kind != documents.Answer {
				p.Kind = ""
			}
			var err error
			if p.List, p.More, err = documents.Search(c.UserContext(), d.DB, p.Query, p.Kind); err != nil {
				return err
			}
			return Render(c, views.Library(p))
		})
	})
}
