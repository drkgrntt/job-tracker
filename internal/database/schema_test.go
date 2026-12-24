package database_test

import (
	"database/sql"
	"testing"

	"job-tracker/internal/testutil"
)

// twoUsers adds users "a" and "b" and returns their ids. Every row below names
// a user, so a bad row is refused for its own reason, not for a missing owner.
func twoUsers(t *testing.T) (db *sql.DB, a, b string) {
	t.Helper()
	db = testutil.NewDB(t)
	for _, email := range []string{"a@example.com", "b@example.com"} {
		if _, err := db.Exec(`INSERT INTO users (email, password_hash) VALUES ($1, 'x')`, email); err != nil {
			t.Fatal(err)
		}
	}
	// Every application belongs to a search, so each user gets one.
	if _, err := db.Exec(`INSERT INTO searches (user_id, name) SELECT id, 'test' FROM users`); err != nil {
		t.Fatal(err)
	}
	must := func(email string) string {
		var id string
		if err := db.QueryRow(`SELECT id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return db, must("a@example.com"), must("b@example.com")
}

func TestSchemaRejectsBadRows(t *testing.T) {
	db, a, _ := twoUsers(t)
	const app = `WITH x AS (INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c', 'r') RETURNING id, user_id) `
	for name, q := range map[string]string{
		"blank company":        `INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), '', 'r')`,
		"blank role":           `INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c', '')`,
		"unknown status":       `INSERT INTO applications (user_id, search_id, company, role, status) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c', 'r', 'maybe')`,
		"unknown doc kind":     app + `INSERT INTO documents (user_id, application_id, kind, body) SELECT user_id, id, 'poem', 'x' FROM x`,
		"empty doc body":       app + `INSERT INTO documents (user_id, application_id, kind, body) SELECT user_id, id, 'answer', '' FROM x`,
		"document with nobody": `INSERT INTO documents (user_id, application_id, kind, body) VALUES ($1, gen_random_uuid(), 'answer', 'x')`,
		"empty pdf":            app + `INSERT INTO resume_pdfs (user_id, application_id, version, filename, data) SELECT user_id, id, 1, 'a.pdf', ''::bytea FROM x`,
		"version zero":         app + `INSERT INTO resume_pdfs (user_id, application_id, version, filename, data) SELECT user_id, id, 0, 'a.pdf', 'x'::bytea FROM x`,
		"blank win title":      `INSERT INTO wins (user_id, title) VALUES ($1, '')`,
		"blank employer":       `INSERT INTO past_jobs (user_id, employer) VALUES ($1, '')`,
	} {
		if _, err := db.Exec(q, a); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := db.Exec(`INSERT INTO applications (search_id, company, role) VALUES ((SELECT id FROM searches LIMIT 1), 'c', 'r')`); err == nil {
		t.Error("an application with no user was accepted")
	}
	if _, err := db.Exec(`INSERT INTO applications (user_id, search_id, company, role) VALUES (gen_random_uuid(), (SELECT id FROM searches LIMIT 1), 'c', 'r')`); err == nil {
		t.Error("an application for a user that does not exist was accepted")
	}
}

// TestSchemaKeepsChildrenWithTheirOwnersUser: a child row must have the same
// user as its parent, even when the id is right.
func TestSchemaKeepsChildrenWithTheirOwnersUser(t *testing.T) {
	db, a, b := twoUsers(t)
	var app, job string
	if err := db.QueryRow(`INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c', 'r') RETURNING id`, a).Scan(&app); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO past_jobs (user_id, employer) VALUES ($1, 'e') RETURNING id`, a).Scan(&job); err != nil {
		t.Fatal(err)
	}
	// The same rows with the right user work, so a refusal below is about the user.
	for name, c := range map[string]struct{ q, parent string }{
		"document": {`INSERT INTO documents (user_id, application_id, kind, body) VALUES ($1, $2, 'answer', 'x')`, app},
		"event":    {`INSERT INTO application_events (user_id, application_id, status) VALUES ($1, $2, 'saved')`, app},
		"pdf":      {`INSERT INTO resume_pdfs (user_id, application_id, version, filename, data) VALUES ($1, $2, 1, 'a.pdf', 'x')`, app},
		"win":      {`INSERT INTO wins (user_id, past_job_id, title) VALUES ($1, $2, 't')`, job},
	} {
		if _, err := db.Exec(c.q, a, c.parent); err != nil {
			t.Errorf("%s for the right user was refused: %v", name, err)
		}
		if _, err := db.Exec(c.q, b, c.parent); err == nil {
			t.Errorf("%s was saved for user B under A's parent", name)
		}
	}
	// A win with no past job needs no parent.
	if _, err := db.Exec(`INSERT INTO wins (user_id, title) VALUES ($1, 't')`, b); err != nil {
		t.Errorf("a win with no job was refused: %v", err)
	}
}

func TestSchemaKeepsSnapshotsAndPDFs(t *testing.T) {
	db, a, _ := twoUsers(t)
	if _, err := db.Exec(`INSERT INTO applications (user_id, search_id, company, role, listing_text) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c', 'r', 'listing')`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE applications SET listing_text = 'changed'`); err == nil {
		t.Error("a saved listing snapshot was changed")
	}
	if _, err := db.Exec(`UPDATE applications SET notes = 'fine'`); err != nil {
		t.Errorf("other fields should still change: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, (SELECT id FROM searches WHERE user_id = $1), 'c2', 'r2')`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE applications SET listing_text = 'first fill' WHERE company = 'c2'`); err != nil {
		t.Errorf("an empty snapshot should be fillable once: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO resume_pdfs (user_id, application_id, version, filename, data)
		SELECT user_id, id, 1, 'a.pdf', 'x'::bytea FROM applications WHERE company = 'c'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE resume_pdfs SET filename = 'b.pdf'`); err == nil {
		t.Error("a saved PDF was changed")
	}
	if _, err := db.Exec(`
		INSERT INTO resume_pdfs (user_id, application_id, version, filename, data)
		SELECT user_id, id, 1, 'dup.pdf', 'y'::bytea FROM applications WHERE company = 'c'`); err == nil {
		t.Error("two PDFs got the same version")
	}
}

func TestSchemaKeepsSearchesWithTheirUser(t *testing.T) {
	db, a, b := twoUsers(t)
	var bSearch string
	if err := db.QueryRow(`SELECT id FROM searches WHERE user_id = $1`, b).Scan(&bSearch); err != nil {
		t.Fatal(err)
	}
	// The same insert under B's own search works, so the refusal below is about the owner.
	if _, err := db.Exec(`INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, $2, 'c', 'r')`, b, bSearch); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO applications (user_id, search_id, company, role) VALUES ($1, $2, 'c', 'r')`, a, bSearch); err == nil {
		t.Error("an application was saved under another user's search")
	}
	if _, err := db.Exec(`INSERT INTO applications (user_id, company, role) VALUES ($1, 'c', 'r')`, a); err == nil {
		t.Error("an application with no search was accepted")
	}
	// A user has one active search; closing it allows another.
	if _, err := db.Exec(`INSERT INTO searches (user_id, name) VALUES ($1, 'second')`, a); err == nil {
		t.Error("a second active search was accepted")
	}
	if _, err := db.Exec(`UPDATE searches SET ended_at = now() WHERE user_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO searches (user_id, name) VALUES ($1, 'second')`, a); err != nil {
		t.Errorf("a new search after closing was refused: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO searches (user_id, name) VALUES ($1, '')`, b); err == nil {
		t.Error("a nameless search was accepted")
	}
}
