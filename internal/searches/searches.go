// Package searches holds a user's rounds of job hunting. One is active at a
// time; earlier ones are closed and stay readable.
package searches

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"job-tracker/internal/apperr"
	"job-tracker/internal/field"
	"job-tracker/internal/userctx"
)

// DefaultName is what a user's first search is called until they rename it.
const DefaultName = "My job search"

type Search struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Active    bool       `json:"active"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// Applications is how many applications are in it. Only List fills it in.
	Applications int `json:"applications"`
}

const columns = `id, name, ended_at IS NULL, created_at, ended_at`

func scan(r field.Scanner, s *Search) error {
	return r.Scan(&s.ID, &s.Name, &s.Active, &s.StartedAt, &s.EndedAt)
}

func cleanName(name string) (string, error) { return field.Required("Name", name, field.Short) }

// Active returns the user's active search, making the first one if they have
// none yet. Two requests at once both end up with the same search.
func Active(ctx context.Context, db *sql.DB) (Search, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Search{}, err
	}
	get := func() (Search, error) {
		return field.One(db.QueryRowContext(ctx,
			`SELECT `+columns+` FROM searches WHERE user_id = $1 AND ended_at IS NULL`, userID), scan)
	}
	s, err := get()
	if !errors.Is(err, apperr.ErrNotFound) {
		return s, err
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO searches (user_id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, DefaultName); err != nil {
		return Search{}, err
	}
	return get()
}

// Get returns one of the user's searches, active or closed.
func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Search, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Search{}, err
	}
	return field.One(db.QueryRowContext(ctx, `SELECT `+columns+` FROM searches WHERE id = $1 AND user_id = $2`, id, userID), scan)
}

// List returns every search, the active one first and then newest first, with
// how many applications each holds.
func List(ctx context.Context, db *sql.DB) ([]Search, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Collect(ctx, db, func(r field.Scanner, s *Search) error {
		return r.Scan(&s.ID, &s.Name, &s.Active, &s.StartedAt, &s.EndedAt, &s.Applications)
	}, `
		SELECT s.id, s.name, s.ended_at IS NULL, s.created_at, s.ended_at,
			(SELECT count(*) FROM applications a WHERE a.search_id = s.id AND a.user_id = s.user_id)
		FROM searches s WHERE s.user_id = $1
		ORDER BY (s.ended_at IS NULL) DESC, s.created_at DESC, s.id`, userID)
}

// Start closes the active search and opens a new one, in one step, so the user
// always has exactly one active search.
func Start(ctx context.Context, db *sql.DB, name string) (uuid.UUID, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if name, err = cleanName(name); err != nil {
		return uuid.Nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE searches SET ended_at = now(), updated_at = now() WHERE user_id = $1 AND ended_at IS NULL`, userID); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	if err := tx.QueryRowContext(ctx, `INSERT INTO searches (user_id, name) VALUES ($1, $2) RETURNING id`, userID, name).Scan(&id); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			// Another Start ran at the same moment.
			return uuid.Nil, apperr.Invalid("A search was just started. Try again.")
		}
		return uuid.Nil, err
	}
	return id, tx.Commit()
}

// Rename changes a search's name, whether it is active or closed.
func Rename(ctx context.Context, db *sql.DB, id uuid.UUID, name string) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	if name, err = cleanName(name); err != nil {
		return err
	}
	return field.OneRow(db.ExecContext(ctx,
		`UPDATE searches SET name = $3, updated_at = now() WHERE id = $1 AND user_id = $2`, id, userID, name))
}

// Reopen makes a closed search the active one and closes whichever was active,
// so a search started by mistake can be undone. Reopening the active search
// changes nothing.
func Reopen(ctx context.Context, db *sql.DB, id uuid.UUID) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ended sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT ended_at FROM searches WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&ended); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.ErrNotFound
		}
		return err
	}
	if !ended.Valid {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE searches SET ended_at = now(), updated_at = now() WHERE user_id = $1 AND ended_at IS NULL`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE searches SET ended_at = NULL, updated_at = now() WHERE id = $1 AND user_id = $2`, id, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes a search that has no applications. One with applications is
// refused, so nothing is lost by accident. Deleting the active search makes the
// most recently closed one active again.
func Delete(ctx context.Context, db *sql.DB, id uuid.UUID) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ended sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT ended_at FROM searches WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID).Scan(&ended); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.ErrNotFound
		}
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM applications WHERE search_id = $1 AND user_id = $2`, id, userID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return apperr.Invalid("Only an empty search can be deleted. This one has applications.")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM searches WHERE id = $1 AND user_id = $2`, id, userID); err != nil {
		return err
	}
	if !ended.Valid {
		if _, err := tx.ExecContext(ctx, `
			UPDATE searches SET ended_at = NULL, updated_at = now()
			WHERE user_id = $1 AND id = (SELECT id FROM searches WHERE user_id = $1 ORDER BY ended_at DESC NULLS LAST, created_at DESC LIMIT 1)`, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
