// Package wins holds what past jobs taught: the achievements worth reusing and
// each job's pros and cons.
package wins

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/dates"
	"job-tracker/internal/field"
	"job-tracker/internal/userctx"
)

func tooMany() error { return apperr.Invalid("A win can have at most 20 skills.") }
func tooLong() error {
	return apperr.Invalid("A skill tag is too long, or has characters that can't be saved.")
}

type PastJob struct {
	ID        uuid.UUID  `json:"id"`
	Employer  string     `json:"employer"`
	Title     string     `json:"title,omitempty"`
	StartedOn dates.Date `json:"started_on"`
	EndedOn   dates.Date `json:"ended_on"`
	Pros      string     `json:"pros,omitempty"`
	Cons      string     `json:"cons,omitempty"`
	Notes     string     `json:"notes,omitempty"`
}

type PastJobInput struct {
	Employer, Title string
	StartedOn       dates.Date
	EndedOn         dates.Date
	Pros, Cons      string
	Notes           string
}

func (in PastJobInput) clean() (PastJobInput, error) {
	var err error
	if in.Employer, err = field.Required("Employer", in.Employer, field.Short); err != nil {
		return in, err
	}
	if in.Title, err = field.Optional("Title", in.Title, field.Short); err != nil {
		return in, err
	}
	if in.Pros, err = field.Optional("Pros", in.Pros, field.Long); err != nil {
		return in, err
	}
	if in.Cons, err = field.Optional("Cons", in.Cons, field.Long); err != nil {
		return in, err
	}
	in.Notes, err = field.Optional("Notes", in.Notes, field.Long)
	return in, err
}

const jobColumns = `id, employer, title, started_on, ended_on, pros, cons, notes`

func scanJob(r field.Scanner, j *PastJob) error {
	return r.Scan(&j.ID, &j.Employer, &j.Title, &j.StartedOn, &j.EndedOn, &j.Pros, &j.Cons, &j.Notes)
}

func CreateJob(ctx context.Context, db *sql.DB, in PastJobInput) (uuid.UUID, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	in, err = in.clean()
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `
		INSERT INTO past_jobs (user_id, employer, title, started_on, ended_on, pros, cons, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		userID, in.Employer, in.Title, in.StartedOn, in.EndedOn, in.Pros, in.Cons, in.Notes).Scan(&id)
	return id, err
}

func UpdateJob(ctx context.Context, db *sql.DB, id uuid.UUID, in PastJobInput) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	in, err = in.clean()
	if err != nil {
		return err
	}
	return field.OneRow(db.ExecContext(ctx, `
		UPDATE past_jobs SET employer = $3, title = $4, started_on = $5, ended_on = $6, pros = $7, cons = $8,
			notes = $9, updated_at = now() WHERE id = $1 AND user_id = $2`,
		id, userID, in.Employer, in.Title, in.StartedOn, in.EndedOn, in.Pros, in.Cons, in.Notes))
}

func GetJob(ctx context.Context, db *sql.DB, id uuid.UUID) (PastJob, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return PastJob{}, err
	}
	return field.One(db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM past_jobs WHERE id = $1 AND user_id = $2`, id, userID), scanJob)
}

// Jobs lists past jobs, most recent first, whose employer, title, pros, cons or
// notes contain q.
func Jobs(ctx context.Context, db *sql.DB, q string) (list []PastJob, more bool, err error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, false, err
	}
	list, err = field.Collect(ctx, db, scanJob, `
		SELECT `+jobColumns+` FROM past_jobs
		WHERE user_id = $3
			AND (employer ILIKE $1 OR title ILIKE $1 OR pros ILIKE $1 OR cons ILIKE $1 OR notes ILIKE $1)
		ORDER BY COALESCE(ended_on, '9999-12-31') DESC, started_on DESC NULLS LAST, id LIMIT $2`,
		field.Like(q), field.ListLimit+1, userID)
	list, more = field.Cap(list)
	return list, more, err
}

// JobOptions is every past job, for pickers.
func JobOptions(ctx context.Context, db *sql.DB) ([]field.Option, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Options(ctx, db, `SELECT id, employer FROM past_jobs WHERE user_id = $1 ORDER BY lower(employer), id`, userID)
}

type Win struct {
	ID        uuid.UUID     `json:"id"`
	PastJobID uuid.NullUUID `json:"-"`
	// Job is the employer, when the win is linked to a past job.
	Job       string    `json:"job,omitempty"`
	JobID     string    `json:"past_job_id,omitempty"`
	Title     string    `json:"title"`
	Story     string    `json:"story,omitempty"`
	Skills    []string  `json:"skills"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WinInput struct {
	PastJobID uuid.NullUUID
	Title     string
	Story     string
	Skills    []string
}

// SkillsMax is how many skill tags a win can have.
const SkillsMax = 20

// ParseSkills splits "go, postgres, mentoring" into clean, lower-case tags.
func ParseSkills(s string) []string { return normalize(strings.Split(s, ",")) }

func normalize(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (in WinInput) clean() (WinInput, error) {
	var err error
	if in.Title, err = field.Required("Title", in.Title, field.Short); err != nil {
		return in, err
	}
	if in.Story, err = field.Optional("Story", in.Story, field.Long); err != nil {
		return in, err
	}
	in.Skills = normalize(in.Skills)
	if len(in.Skills) > SkillsMax {
		return in, tooMany()
	}
	for _, s := range in.Skills {
		if utf8.RuneCountInString(s) > 50 || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return in, tooLong()
		}
	}
	return in, nil
}

const winSelect = `SELECT w.id, w.past_job_id, COALESCE(j.employer, ''), w.title, w.story, to_json(w.skills), w.updated_at
	FROM wins w LEFT JOIN past_jobs j ON j.id = w.past_job_id AND j.user_id = w.user_id `

func scanWin(r field.Scanner, w *Win) error {
	var skills []byte
	if err := r.Scan(&w.ID, &w.PastJobID, &w.Job, &w.Title, &w.Story, &skills, &w.UpdatedAt); err != nil {
		return err
	}
	if err := json.Unmarshal(skills, &w.Skills); err != nil {
		return err
	}
	if w.PastJobID.Valid {
		w.JobID = w.PastJobID.UUID.String()
	}
	return nil
}

func CreateWin(ctx context.Context, db *sql.DB, in WinInput) (uuid.UUID, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	in, err = in.clean()
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `
		INSERT INTO wins (user_id, past_job_id, title, story, skills) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		userID, in.PastJobID, in.Title, in.Story, in.Skills).Scan(&id)
	return id, field.SaveError(err)
}

func UpdateWin(ctx context.Context, db *sql.DB, id uuid.UUID, in WinInput) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	in, err = in.clean()
	if err != nil {
		return err
	}
	return field.OneRow(db.ExecContext(ctx, `
		UPDATE wins SET past_job_id = $3, title = $4, story = $5, skills = $6, updated_at = now() WHERE id = $1 AND user_id = $2`,
		id, userID, in.PastJobID, in.Title, in.Story, in.Skills))
}

func GetWin(ctx context.Context, db *sql.DB, id uuid.UUID) (Win, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Win{}, err
	}
	return field.One(db.QueryRowContext(ctx, winSelect+`WHERE w.id = $1 AND w.user_id = $2`, id, userID), scanWin)
}

// Filter narrows Search. Everything is optional.
type Filter struct {
	Query string // part of the title, story or employer
	Skill string // one tag, exactly
	JobID uuid.NullUUID
}

// Search lists wins, most recently changed first. more means the list was cut.
func Search(ctx context.Context, db *sql.DB, f Filter) (list []Win, more bool, err error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, false, err
	}
	skill := normalize([]string{f.Skill})
	var tag string
	if len(skill) > 0 {
		tag = skill[0]
	}
	list, err = field.Collect(ctx, db, scanWin, winSelect+`
		WHERE w.user_id = $5
			AND (w.title ILIKE $1 OR w.story ILIKE $1 OR j.employer ILIKE $1)
			AND ($2::text = '' OR $2::text = ANY (w.skills))
			AND ($3::uuid IS NULL OR w.past_job_id = $3)
		ORDER BY w.updated_at DESC, w.id LIMIT $4`,
		field.Like(f.Query), tag, f.JobID, field.ListLimit+1, userID)
	list, more = field.Cap(list)
	return list, more, err
}

// SkillCounts lists every skill tag with how many wins use it.
func SkillCounts(ctx context.Context, db *sql.DB) ([]SkillCount, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Collect(ctx, db, func(r field.Scanner, s *SkillCount) error { return r.Scan(&s.Skill, &s.Wins) },
		`SELECT skill, count(*) FROM wins, unnest(skills) AS skill WHERE user_id = $1
		GROUP BY skill ORDER BY count(*) DESC, skill`, userID)
}

type SkillCount struct {
	Skill string `json:"skill"`
	Wins  int    `json:"wins"`
}
