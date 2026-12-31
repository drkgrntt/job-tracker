// Package documents holds what is written for an application: cover letters and
// answers as markdown, and the resume PDFs as sent.
package documents

import (
	"bytes"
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

// Kinds of written document.
const (
	CoverLetter = "cover_letter"
	Answer      = "answer"
)

// BodyMax is the longest cover letter or answer, in characters.
const BodyMax = 20000

// PDFMax is the largest resume PDF, in bytes.
const PDFMax = 5 << 20

type Document struct {
	ID            uuid.UUID `json:"id"`
	ApplicationID uuid.UUID `json:"application_id"`
	Kind          string    `json:"kind"`
	// Title is the question, for an answer.
	Title string `json:"title,omitempty"`
	Body  string `json:"body"`
	// Application is "Company, Role". Only Search fills it in.
	Application string `json:"application,omitempty"`
	// Search is the name of the job search the application belongs to. Only Search fills it in.
	Search    string    `json:"search,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Input struct{ Kind, Title, Body string }

func (in Input) clean() (Input, error) {
	var err error
	if in.Kind != CoverLetter && in.Kind != Answer {
		return in, apperr.Invalid("Kind must be cover_letter or answer.")
	}
	if in.Title, err = field.Optional("Title", in.Title, field.Long); err != nil {
		return in, err
	}
	if in.Kind == Answer && in.Title == "" {
		return in, apperr.Invalid("An answer needs its question as the title.")
	}
	in.Body, err = field.Required("Text", in.Body, BodyMax)
	return in, err
}

const columns = `id, application_id, kind, title, body, created_at, updated_at`

func scan(r field.Scanner, d *Document) error {
	return r.Scan(&d.ID, &d.ApplicationID, &d.Kind, &d.Title, &d.Body, &d.CreatedAt, &d.UpdatedAt)
}

func Add(ctx context.Context, db *sql.DB, applicationID uuid.UUID, in Input) (uuid.UUID, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	in, err = in.clean()
	if err != nil {
		return uuid.Nil, err
	}
	// The row comes from the application, so it takes that application's user,
	// and someone else's application id finds nothing.
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `
		INSERT INTO documents (user_id, application_id, kind, title, body)
		SELECT user_id, id, $3, $4, $5 FROM applications WHERE id = $1 AND user_id = $2
		RETURNING id`,
		applicationID, userID, in.Kind, in.Title, in.Body).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, apperr.ErrNotFound
	}
	return id, field.SaveError(err)
}

func Update(ctx context.Context, db *sql.DB, id uuid.UUID, in Input) error {
	userID, err := userctx.From(ctx)
	if err != nil {
		return err
	}
	in, err = in.clean()
	if err != nil {
		return err
	}
	return field.OneRow(db.ExecContext(ctx, `
		UPDATE documents SET kind = $3, title = $4, body = $5, updated_at = now() WHERE id = $1 AND user_id = $2`,
		id, userID, in.Kind, in.Title, in.Body))
}

func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Document, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return Document{}, err
	}
	return field.One(db.QueryRowContext(ctx, `SELECT `+columns+` FROM documents WHERE id = $1 AND user_id = $2`, id, userID), scan)
}

// ForApplication lists an application's documents, oldest first.
func ForApplication(ctx context.Context, db *sql.DB, applicationID uuid.UUID) ([]Document, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Collect(ctx, db, scan,
		`SELECT `+columns+` FROM documents WHERE application_id = $1 AND user_id = $2 ORDER BY created_at, id`, applicationID, userID)
}

// Search finds documents across every application whose title or text contains
// q. kind may be blank for both kinds. more means the list was cut.
func Search(ctx context.Context, db *sql.DB, q, kind string) (list []Document, more bool, err error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, false, err
	}
	list, err = field.Collect(ctx, db, func(r field.Scanner, d *Document) error {
		return r.Scan(&d.ID, &d.ApplicationID, &d.Kind, &d.Title, &d.Body, &d.CreatedAt, &d.UpdatedAt, &d.Application, &d.Search)
	}, `
		SELECT d.id, d.application_id, d.kind, d.title, d.body, d.created_at, d.updated_at, a.company || ', ' || a.role, s.name
		FROM documents d JOIN applications a ON a.id = d.application_id AND a.user_id = d.user_id
			JOIN searches s ON s.id = a.search_id AND s.user_id = a.user_id
		WHERE d.user_id = $4 AND (d.title ILIKE $1 OR d.body ILIKE $1) AND ($2::text = '' OR d.kind = $2::text)
		ORDER BY d.created_at DESC, d.id LIMIT $3`, field.Like(q), kind, field.ListLimit+1, userID)
	list, more = field.Cap(list)
	return list, more, err
}

type PDF struct {
	ID            uuid.UUID `json:"id"`
	ApplicationID uuid.UUID `json:"application_id"`
	Version       int       `json:"version"`
	Filename      string    `json:"filename"`
	Size          int       `json:"size_bytes"`
	CreatedAt     time.Time `json:"created_at"`
}

// AddPDF saves a resume PDF as the next version. Older versions are kept as
// they were.
func AddPDF(ctx context.Context, db *sql.DB, applicationID uuid.UUID, filename string, data []byte) (PDF, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return PDF{}, err
	}
	// The demo login is shared, so it can't be used to host files.
	if userID == userctx.DemoUserID {
		return PDF{}, apperr.Invalid("The demo account can't upload files.")
	}
	filename, err = field.Required("File name", filename, field.Short)
	if err != nil {
		return PDF{}, err
	}
	if len(data) == 0 {
		return PDF{}, apperr.Invalid("The PDF is empty.")
	}
	if len(data) > PDFMax {
		return PDF{}, apperr.Invalid("The PDF is over 5 MB.")
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return PDF{}, apperr.Invalid("That file is not a PDF.")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PDF{}, err
	}
	defer tx.Rollback()
	// Locking the application makes two uploads at once take turns.
	var locked uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id FROM applications WHERE id = $1 AND user_id = $2 FOR UPDATE`, applicationID, userID).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return PDF{}, apperr.ErrNotFound
	}
	if err != nil {
		return PDF{}, err
	}
	p := PDF{ApplicationID: applicationID, Filename: filename, Size: len(data)}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO resume_pdfs (user_id, application_id, version, filename, data)
		SELECT $4, $1, COALESCE(max(version), 0) + 1, $2, $3 FROM resume_pdfs WHERE application_id = $1 AND user_id = $4
		RETURNING id, version, created_at`, applicationID, filename, data, userID).Scan(&p.ID, &p.Version, &p.CreatedAt)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			return PDF{}, field.SaveError(err)
		}
		return PDF{}, err
	}
	return p, tx.Commit()
}

// PDFs lists an application's saved resume PDFs, newest version first, without
// the file contents.
func PDFs(ctx context.Context, db *sql.DB, applicationID uuid.UUID) ([]PDF, error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return nil, err
	}
	return field.Collect(ctx, db, func(r field.Scanner, p *PDF) error {
		return r.Scan(&p.ID, &p.ApplicationID, &p.Version, &p.Filename, &p.Size, &p.CreatedAt)
	}, `SELECT id, application_id, version, filename, length(data), created_at
		FROM resume_pdfs WHERE application_id = $1 AND user_id = $2 ORDER BY version DESC`, applicationID, userID)
}

// GetPDF returns one PDF's file name and contents.
func GetPDF(ctx context.Context, db *sql.DB, id uuid.UUID) (filename string, data []byte, err error) {
	userID, err := userctx.From(ctx)
	if err != nil {
		return "", nil, err
	}
	err = db.QueryRowContext(ctx, `SELECT filename, data FROM resume_pdfs WHERE id = $1 AND user_id = $2`, id, userID).Scan(&filename, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = apperr.ErrNotFound
	}
	return filename, data, err
}
