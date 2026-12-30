// Package applications holds the jobs applied for: the listing as it was, where
// the application stands, and every status it has had.
package applications

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"job-tracker/internal/apperr"
	"job-tracker/internal/dates"
	"job-tracker/internal/field"
	"job-tracker/internal/searches"
	"job-tracker/internal/userctx"
)

// Statuses are fixed, in the order an application usually moves through them.
var Statuses = []string{"saved", "applied", "screening", "interviewing", "offer", "rejected", "withdrawn"}

// ListingMax is the longest listing snapshot, in characters.
const ListingMax = 60000

type Application struct {
	ID           uuid.UUID  `json:"id"`
	Company      string     `json:"company"`
	Role         string     `json:"role"`
	ListingURL   string     `json:"listing_url,omitempty"`
	ListingText  string     `json:"listing_text,omitempty"`
	Status       string     `json:"status"`
	AppliedOn    dates.Date `json:"applied_on"`
	PayNote      string     `json:"pay_note,omitempty"`
	Notes        string     `json:"notes,omitempty"`
	ResumeDocURL string     `json:"resume_doc_url,omitempty"`
	FollowUpOn   dates.Date `json:"follow_up_on"`
	Contact      string     `json:"contact,omitempty"`
	Priority     string     `json:"priority,omitempty"`
	SearchID     uuid.UUID  `json:"search_id"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Input is what can be set by hand. The status is changed with SetStatus, so
// that every change is recorded.
type Input struct {
	Company, Role, ListingURL, ListingText string
	AppliedOn                              dates.Date
	PayNote, Notes, ResumeDocURL           string
	FollowUpOn                             dates.Date
	Contact                                string
	Priority                               string // "", or one of Priorities
}

// Priorities are set by hand, hottest first. Blank means not set.
var Priorities = []string{"hot", "warm", "cold"}

// ValidPriority reports whether s is blank or one of Priorities.
func ValidPriority(s string) bool { return s == "" || slices.Contains(Priorities, s) }

func (in Input) clean() (Input, error) {
	var err error
	if in.Company, err = field.Required("Company", in.Company, field.Short); err != nil {
		return in, err
	}
	if in.Role, err = field.Required("Role", in.Role, field.Short); err != nil {
		return in, err
	}
	if in.ListingURL, err = webURL("Listing link", in.ListingURL); err != nil {
		return in, err
	}
	if in.ResumeDocURL, err = webURL("Resume link", in.ResumeDocURL); err != nil {
		return in, err
	}
	if in.ListingText, err = field.Optional("Listing text", in.ListingText, ListingMax); err != nil {
		return in, err
	}
	if in.PayNote, err = field.Optional("Pay", in.PayNote, field.Short); err != nil {
		return in, err
	}
	if in.Contact, err = field.Optional("Contact", in.Contact, field.Short); err != nil {
		return in, err
	}
	if !ValidPriority(in.Priority) {
		return in, apperr.Invalid("Priority must be hot, warm or cold.")
	}
	in.Notes, err = field.Optional("Notes", in.Notes, field.Long)
	return in, err
}

// webURL accepts blank or an http(s) link, because the value ends up in an href.
func webURL(label, s string) (string, error) {
	s, err := field.Optional(label, s, 2000)
	if err != nil || s == "" {
		return s, err
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		return "", apperr.Invalid(label + " must start with http:// or https://.")
	}
	return s, nil
}

// ValidStatus reports whether s is one of Statuses.
func ValidStatus(s string) bool { return slices.Contains(Statuses, s) }

const columns = `id, company, role, listing_url, listing_text, status, applied_on, pay_note, notes,
		resume_doc_url, follow_up_on, contact, priority, search_id, created_at, updated_at`

func scan(r field.Scanner, a *Application) error {
	return r.Scan(&a.ID, &a.Company, &a.Role, &a.ListingURL, &a.ListingText, &a.Status, &a.AppliedOn,
		&a.PayNote, &a.Notes, &a.ResumeDocURL, &a.FollowUpOn, &a.Contact, &a.Priority, &a.SearchID, &a.CreatedAt, &a.UpdatedAt)
}

// saveError turns the database's refusals into messages for the user.
func saveError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return apperr.Invalid("That application is already saved (same company, role and listing link).")
		case "23514":
			return apperr.Invalid("The listing snapshot can't be changed once it is saved.")
		}
	}
	return field.SaveError(err)
}

// Create saves an application with the given status. today fills in the applied
// date when the status is "applied" and none was given.
func Create(ctx context.Context, db *sql.DB, in Input, status string, today dates.Date) (uuid.UUID, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	in, err = in.clean()
	if err != nil {
		return uuid.Nil, err
	}
	if status == "" {
		status = "saved"
	}
	if !ValidStatus(status) {
		return uuid.Nil, apperr.Invalid("Unknown status.")
	}
	// New applications always go into the active search.
	current, err := searches.Active(ctx, db)
	if err != nil {
		return uuid.Nil, err
	}
	if status == "applied" && in.AppliedOn.IsZero() {
		in.AppliedOn = today
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	var id uuid.UUID
	err = tx.QueryRowContext(ctx, `
		INSERT INTO applications (user_id, company, role, listing_url, listing_text, status, applied_on, pay_note, notes, resume_doc_url,
			follow_up_on, contact, priority, search_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
		userID, in.Company, in.Role, in.ListingURL, in.ListingText, status, in.AppliedOn, in.PayNote, in.Notes, in.ResumeDocURL,
		in.FollowUpOn, in.Contact, in.Priority, current.ID).Scan(&id)
	if err != nil {
		return uuid.Nil, saveError(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO application_events (user_id, application_id, status) VALUES ($1, $2, $3)`, userID, id, status); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit()
}

// Update replaces the hand-edited fields. The listing text may be filled in
// once; after that a different value is refused.
func Update(ctx context.Context, db *sql.DB, id uuid.UUID, in Input) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	in, err = in.clean()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `
		UPDATE applications SET company = $3, role = $4, listing_url = $5, listing_text = $6, applied_on = $7,
						pay_note = $8, notes = $9, resume_doc_url = $10, follow_up_on = $11, contact = $12, priority = $13, updated_at = now()
		WHERE id = $1 AND user_id = $2`,
		id, userID, in.Company, in.Role, in.ListingURL, in.ListingText, in.AppliedOn, in.PayNote, in.Notes, in.ResumeDocURL,
		in.FollowUpOn, in.Contact, in.Priority)
	if err != nil {
		return saveError(err)
	}
	return field.OneRow(res, nil)
}

// Change is a partial edit of the fields that go stale as a search moves on.
// A nil field is left alone. A blank PayNote or Priority clears it, and a zero
// FollowUpOn clears the follow-up date. Status and the listing snapshot have
// their own paths.
type Change struct {
	Notes       *string
	AppendNotes bool // add Notes after the existing notes instead of replacing them
	PayNote     *string
	Priority    *string
	FollowUpOn  *dates.Date
}

// Patch applies a Change in one transaction and records what changed in the
// status history, under the status the application already has. A change that
// alters nothing records nothing.
func Patch(ctx context.Context, db *sql.DB, id uuid.UUID, c Change) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	if c.Notes == nil && c.PayNote == nil && c.Priority == nil && c.FollowUpOn == nil {
		return apperr.Invalid("Nothing to change.")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur Application
	err = tx.QueryRowContext(ctx, `
		SELECT status, notes, pay_note, priority, follow_up_on FROM applications
		WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&cur.Status, &cur.Notes, &cur.PayNote, &cur.Priority, &cur.FollowUpOn)
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.ErrNotFound
	}
	if err != nil {
		return err
	}
	next := cur
	var changed []string
	if c.Notes != nil {
		add := strings.TrimSpace(*c.Notes)
		switch {
		case !c.AppendNotes:
			next.Notes = add
		case add == "":
		case cur.Notes == "":
			next.Notes = add
		default:
			next.Notes = cur.Notes + "\n\n" + add
		}
		if next.Notes != cur.Notes {
			if c.AppendNotes {
				changed = append(changed, "notes (added to)")
			} else {
				changed = append(changed, "notes")
			}
		}
	}
	if c.PayNote != nil {
		next.PayNote = *c.PayNote
	}
	if c.Priority != nil {
		next.Priority = *c.Priority
	}
	if c.FollowUpOn != nil {
		next.FollowUpOn = *c.FollowUpOn
	}
	// Run the same checks as a full edit; the fields not being edited pass.
	checked, err := Input{Company: "-", Role: "-", PayNote: next.PayNote, Notes: next.Notes, Priority: next.Priority}.clean()
	if err != nil {
		return err
	}
	next.PayNote, next.Notes = checked.PayNote, checked.Notes
	if next.PayNote != cur.PayNote {
		changed = append(changed, "pay note")
	}
	if next.Priority != cur.Priority {
		changed = append(changed, "priority")
	}
	if next.FollowUpOn != cur.FollowUpOn {
		changed = append(changed, "follow-up date")
	}
	if len(changed) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE applications SET notes = $3, pay_note = $4, priority = $5, follow_up_on = $6, updated_at = now()
		WHERE id = $1 AND user_id = $2`, id, userID, next.Notes, next.PayNote, next.Priority, next.FollowUpOn); err != nil {
		return saveError(err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO application_events (user_id, application_id, status, note) VALUES ($1, $2, $3, $4)`,
		userID, id, cur.Status, "Edited: "+strings.Join(changed, ", ")); err != nil {
		return err
	}
	return tx.Commit()
}

// SetStatus moves an application to a new status and records it. Moving to
// "applied" sets the applied date if there is none. Setting the status it
// already has is not an error and records nothing.
func SetStatus(ctx context.Context, db *sql.DB, id uuid.UUID, status, note string, today dates.Date) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	if !ValidStatus(status) {
		return apperr.Invalid("Unknown status.")
	}
	note, err = field.Optional("Note", note, field.Long)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	err = tx.QueryRowContext(ctx, `SELECT status FROM applications WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.ErrNotFound
	}
	if err != nil {
		return err
	}
	if current == status && note == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE applications SET status = $2::text, updated_at = now(),
			applied_on = CASE WHEN $2::text = 'applied' AND applied_on IS NULL THEN $3::date ELSE applied_on END
		WHERE id = $1 AND user_id = $4`, id, status, today, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO application_events (user_id, application_id, status, note) VALUES ($1, $2, $3, $4)`, userID, id, status, note); err != nil {
		return err
	}
	return tx.Commit()
}

func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Application, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Application{}, err
	}
	return field.One(db.QueryRowContext(ctx, `SELECT `+columns+` FROM applications WHERE id = $1 AND user_id = $2`, id, userID), scan)
}

// Filter narrows List. Everything is optional.
type Filter struct {
	Query  string     // part of the company, role, notes or listing text
	Status string     // one of Statuses
	From   dates.Date // applied on or after
	To     dates.Date // applied on or before
	// Priority is hot, warm or cold; blank for any.
	Priority string
	// FollowUpBy lists applications with a follow-up date on or before it. A
	// rejected or withdrawn application has nothing left to follow up, so those
	// are left out.
	FollowUpBy dates.Date
	// Sort is "" (recently changed first), "priority" (hot first) or
	// "follow_up" (soonest first, undated last).
	Sort string
	// SearchID picks one search. Blank means the active search.
	SearchID uuid.UUID
	// AllSearches ignores SearchID and looks through every search.
	AllSearches bool
}

// orderBy maps a Sort to a fixed ORDER BY clause, so no user text reaches SQL.
var orderBy = map[string]string{
	"":          "updated_at DESC, id",
	"priority":  "CASE priority WHEN 'hot' THEN 0 WHEN 'warm' THEN 1 WHEN 'cold' THEN 2 ELSE 3 END, updated_at DESC, id",
	"follow_up": "follow_up_on ASC NULLS LAST, updated_at DESC, id",
}

// ValidSort reports whether s is a Sort that List understands.
func ValidSort(s string) bool { _, ok := orderBy[s]; return ok }

// List returns the newest-changed applications first. The listing text is left
// out; use Get for it. more means the list was cut.
func List(ctx context.Context, db *sql.DB, f Filter) (list []Application, more bool, err error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, false, err
	}
	if f.Status != "" && !ValidStatus(f.Status) {
		return nil, false, apperr.Invalid("Unknown status.")
	}
	if !ValidPriority(f.Priority) {
		return nil, false, apperr.Invalid("Priority must be hot, warm or cold.")
	}
	if !ValidSort(f.Sort) {
		return nil, false, apperr.Invalid("Unknown sort.")
	}
	searchID, err := searchFor(ctx, db, f.SearchID)
	if err != nil {
		return nil, false, err
	}
	list, err = field.Collect(ctx, db, scan, `
		SELECT id, company, role, listing_url, '', status, applied_on, pay_note, notes, resume_doc_url,
			follow_up_on, contact, priority, search_id, created_at, updated_at
		FROM applications
		WHERE user_id = $6
			AND ($9::boolean OR search_id = $10)
			AND ($7::text = '' OR priority = $7::text)
			AND ($8::date IS NULL OR (follow_up_on <= $8 AND status NOT IN ('rejected', 'withdrawn')))
			AND (company ILIKE $1 OR role ILIKE $1 OR notes ILIKE $1 OR listing_text ILIKE $1)
			AND ($2::text = '' OR status = $2::text)
			AND ($3::date IS NULL OR applied_on >= $3)
			AND ($4::date IS NULL OR applied_on <= $4)
				ORDER BY `+orderBy[f.Sort]+` LIMIT $5`,
		field.Like(f.Query), f.Status, f.From, f.To, field.ListLimit+1, userID, f.Priority, f.FollowUpBy, f.AllSearches, searchID)
	list, more = field.Cap(list)
	return list, more, err
}

// searchFor turns a blank id into the active search's id. An id that is not the
// user's own is a 404.
func searchFor(ctx context.Context, db *sql.DB, id uuid.UUID) (uuid.UUID, error) {
	if id != uuid.Nil {
		s, err := searches.Get(ctx, db, id)
		return s.ID, err
	}
	s, err := searches.Active(ctx, db)
	return s.ID, err
}

// Counts is how many applications are in each status, within one search (blank
// means the active one).
func Counts(ctx context.Context, db *sql.DB, searchID uuid.UUID) (map[string]int, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	searchID, err = searchFor(ctx, db, searchID)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT status, count(*) FROM applications WHERE user_id = $1 AND search_id = $2 GROUP BY status`, userID, searchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

type Event struct {
	ID     uuid.UUID `json:"id"`
	Status string    `json:"status"`
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at"`
}

// Events is an application's status history, oldest first.
func Events(ctx context.Context, db *sql.DB, id uuid.UUID) ([]Event, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Collect(ctx, db, func(r field.Scanner, e *Event) error {
		return r.Scan(&e.ID, &e.Status, &e.Note, &e.At)
	}, `SELECT id, status, note, created_at FROM application_events WHERE application_id = $1 AND user_id = $2 ORDER BY created_at, id`, id, userID)
}
