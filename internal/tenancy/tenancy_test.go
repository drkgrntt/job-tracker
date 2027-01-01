// Package tenancy_test holds the checks that one user can never see or change
// another user's data. The rules are in AGENTS.md. A new owned table, query or
// tool needs to show up here.
package tenancy_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"job-tracker/internal/apitokens"
	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/documents"
	"job-tracker/internal/searches"

	"job-tracker/internal/testutil"
	"job-tracker/internal/userctx"
	"job-tracker/internal/wins"
)

// owned is every table whose rows belong to one user. A new table is either
// added here or is a global table in TestEveryTableIsOwnedOrGlobal.
var owned = []string{"applications", "application_events", "documents", "resume_pdfs", "past_jobs", "wins", "api_tokens", "searches", "upload_links", "oauth_grants", "oauth_tokens", "usage_counts"}

var today = dates.New(2026, 12, 23)

// TestEveryTableIsOwnedOrGlobal fails when a table is added with no user_id and
// no decision about whether it is global.
func TestEveryTableIsOwnedOrGlobal(t *testing.T) {
	db := testutil.NewDB(t)
	global := map[string]bool{"users": true, "sessions": true, "goose_db_version": true, "oauth_clients": true}
	rows, err := db.Query(`
		SELECT c.relname, EXISTS (
			SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'user_id'
				AND a.attnotnull AND NOT a.attisdropped)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r' AND n.nspname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var name string
		var hasUser bool
		if err := rows.Scan(&name, &hasUser); err != nil {
			t.Fatal(err)
		}
		found[name] = true
		isOwned := contains(owned, name)
		switch {
		case global[name]:
		case isOwned && !hasUser:
			t.Errorf("owned table %s has no user_id NOT NULL", name)
		case !isOwned:
			t.Errorf("table %s is neither owned nor global: decide, then list it here", name)
		}
	}
	for _, name := range owned {
		if !found[name] {
			t.Errorf("owned list names a table that does not exist: %s", name)
		}
	}
}

// TestUniqueIndexesStartWithTheUser: a unique index that ignores the user would
// let one user's row block, or reveal, another's.
func TestUniqueIndexesStartWithTheUser(t *testing.T) {
	db := testutil.NewDB(t)
	rows, err := db.Query(`
		SELECT t.relname, i.relname, pg_get_indexdef(x.indexrelid), x.indisprimary
		FROM pg_index x
		JOIN pg_class t ON t.oid = x.indrelid
		JOIN pg_class i ON i.oid = x.indexrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE x.indisunique AND n.nspname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var table, index, def string
		var primary bool
		if err := rows.Scan(&table, &index, &def, &primary); err != nil {
			t.Fatal(err)
		}
		if !contains(owned, table) || primary {
			continue
		}
		checked++
		// (id, user_id) exists only so child rows can point at it with both.
		if strings.Contains(def, "(id, user_id)") || strings.Contains(def, " (user_id,") || strings.Contains(def, " (user_id)") {
			continue
		}
		if (table == "api_tokens" || table == "upload_links") && strings.Contains(def, "(token_hash)") {
			continue // a random secret, unique across users on purpose
		}
		t.Errorf("unique index %s on %s does not start with user_id: %s", index, table, def)
	}
	if checked == 0 {
		t.Fatal("checked no indexes")
	}
}

// ownedSQL finds a statement that touches an owned table.
var ownedSQL = regexp.MustCompile(`(?is)\b(from|join|into|update)\s+(` + strings.Join(owned, "|") + `)\b`)

var (
	sqlComment  = regexp.MustCompile(`--[^\n]*|/\*.*?\*/`)
	sqlInsert   = regexp.MustCompile(`(?is)^\s*(with\b.*?\)\s*)?insert\s+into\s+\w+\s*\(([^)]*)\)`)
	sqlWhere    = regexp.MustCompile(`(?is)\bwhere\b(.*)$`)
	sqlUserTest = regexp.MustCompile(`(?i)\buser_id\s*(=|in\b|is\b)`)
)

// scopesToUser reports whether a statement is limited to one user: an INSERT
// lists user_id among its columns, and anything else compares user_id in its
// WHERE clause. A user_id that only appears in the SELECT list, a comment or a
// JOIN does not count.
func scopesToUser(sql string) bool {
	sql = sqlComment.ReplaceAllString(sql, " ")
	if m := sqlInsert.FindStringSubmatch(sql); m != nil {
		for _, col := range strings.Split(m[2], ",") {
			if strings.EqualFold(strings.TrimSpace(col), "user_id") {
				return true
			}
		}
	}
	if m := sqlWhere.FindStringSubmatch(sql); m != nil {
		return sqlUserTest.MatchString(m[1])
	}
	return false
}

// TestScopesToUser checks the lint itself: each bad statement must be refused.
func TestScopesToUser(t *testing.T) {
	good := []string{
		`SELECT id FROM wins WHERE id = $1 AND user_id = $2`,
		`UPDATE wins SET title = $1 WHERE user_id = $2 AND id = $3`,
		`INSERT INTO wins (user_id, title) VALUES ($1, $2)`,
		`INSERT INTO wins (title, user_id) SELECT $1, $2`,
		`SELECT w.id FROM wins w JOIN past_jobs p ON p.id = w.past_job_id WHERE w.user_id = $1`,
		`SELECT id FROM wins WHERE user_id IN ($1)`,
	}
	bad := []string{
		`SELECT id, user_id FROM wins WHERE id = $1`,
		`SELECT id FROM wins WHERE id = $1 -- user_id = $2`,
		`SELECT id FROM wins /* user_id = $1 */ WHERE id = $1`,
		`SELECT w.id FROM wins w JOIN users u ON u.id = w.user_id WHERE w.id = $1`,
		`SELECT id FROM wins`,
		`UPDATE wins SET user_id = $1 WHERE id = $2`,
		`DELETE FROM wins WHERE id = $1`,
		`INSERT INTO wins (title) VALUES ($1)`,
		`INSERT INTO wins (title) VALUES ($1) -- user_id`,
	}
	for _, q := range good {
		if !scopesToUser(q) {
			t.Errorf("wrongly refused: %s", q)
		}
	}
	for _, q := range bad {
		if scopesToUser(q) {
			t.Errorf("wrongly accepted: %s", q)
		}
	}
}

// TestEverySQLStatementNamesTheUser reads the Go source. Any string that reads
// or writes an owned table must filter on user_id (see scopesToUser), or insert
// it. It is a net, not a proof: the cross-tenant tests below show each query
// really filters.
func TestEverySQLStatementNamesTheUser(t *testing.T) {
	root := ".."
	fset := token.NewFileSet()
	var files []*ast.File
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			strings.HasSuffix(path, "_templ.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		files = append(files, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// A query kept in a const and finished at the call site (const + "WHERE ...")
	// is checked as the joined text, and not on its own.
	consts := map[string]*ast.BasicLit{} // "dir/name" -> literal
	for _, f := range files {
		dir := filepath.Dir(fset.Position(f.Pos()).Filename)
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						consts[dir+"/"+name.Name] = lit
					}
				}
			}
		}
	}

	checked := 0
	joined := map[*ast.BasicLit]bool{} // literals already checked as part of a join
	check := func(pos token.Pos, sql string) {
		if !ownedSQL.MatchString(sql) {
			return
		}
		checked++
		if strings.Contains(sql, "tenant:exempt") || scopesToUser(sql) {
			return
		}
		t.Errorf("%s: SQL on an owned table that does not filter or insert user_id:\n%s", fset.Position(pos), sql)
	}
	for _, f := range files {
		dir := filepath.Dir(fset.Position(f.Pos()).Filename)
		ast.Inspect(f, func(n ast.Node) bool {
			be, ok := n.(*ast.BinaryExpr)
			if !ok || be.Op != token.ADD {
				return true
			}
			var sb strings.Builder
			var used []*ast.BasicLit
			var walk func(e ast.Expr) bool
			walk = func(e ast.Expr) bool {
				switch e := e.(type) {
				case *ast.BinaryExpr:
					return e.Op == token.ADD && walk(e.X) && walk(e.Y)
				case *ast.BasicLit:
					v, err := strconv.Unquote(e.Value)
					sb.WriteString(v)
					return e.Kind == token.STRING && err == nil
				case *ast.Ident:
					lit := consts[dir+"/"+e.Name]
					if lit == nil {
						return false
					}
					v, _ := strconv.Unquote(lit.Value)
					sb.WriteString(v)
					used = append(used, lit)
					return true
				}
				return false
			}
			if walk(be) && len(used) > 0 {
				for _, lit := range used {
					joined[lit] = true
				}
				check(be.Pos(), sb.String())
			}
			return true
		})
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || joined[lit] {
				return true
			}
			if sql, err := strconv.Unquote(lit.Value); err == nil {
				check(lit.Pos(), sql)
			}
			return true
		})
	}
	if checked < 25 {
		t.Errorf("only %d statements found; the scan is probably broken", checked)
	}
}

func TestTheScanCanFail(t *testing.T) {
	for _, sql := range []string{
		`SELECT * FROM applications WHERE id = $1`,
		`UPDATE wins SET title = 'x'`,
		`DELETE FROM x USING y; INSERT INTO documents (body) VALUES ('')`,
	} {
		if !ownedSQL.MatchString(sql) {
			t.Errorf("not flagged: %s", sql)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func notFound(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("%s as another user: err = %v, want not found", what, err)
	}
}

func TestAnotherUsersRowsAreInvisible(t *testing.T) {
	db := testutil.NewDB(t)
	a := testutil.NewUser(t, db, "a@example.com")
	b := testutil.NewUser(t, db, "b@example.com")

	app, err := applications.Create(a, db, applications.Input{
		Company: "Acme", Role: "Staff", ListingURL: "https://acme.example/1", ListingText: "the listing", Notes: "private notes",
	}, "applied", today)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := documents.Add(a, db, app, documents.Input{Kind: documents.CoverLetter, Body: "secret letter"})
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := documents.AddPDF(a, db, app, "resume.pdf", []byte("%PDF-1.7 mine"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := wins.CreateJob(a, db, wins.PastJobInput{Employer: "Old Co", Pros: "good"})
	if err != nil {
		t.Fatal(err)
	}
	win, err := wins.CreateWin(a, db, wins.WinInput{
		PastJobID: uuid.NullUUID{UUID: job, Valid: true}, Title: "Shipped it", Skills: []string{"go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := apitokens.Create(a, db, "mine", true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tokens, _ := apitokens.List(a, db)
	if len(tokens) != 1 {
		t.Fatalf("A has %d tokens", len(tokens))
	}

	// Reads by id.
	_, err = applications.Get(b, db, app)
	notFound(t, "get application", err)
	_, err = documents.Get(b, db, doc)
	notFound(t, "get document", err)
	_, _, err = documents.GetPDF(b, db, pdf.ID)
	notFound(t, "get pdf", err)
	_, err = wins.GetJob(b, db, job)
	notFound(t, "get past job", err)
	_, err = wins.GetWin(b, db, win)
	notFound(t, "get win", err)
	_, err = apitokens.Get(b, db, tokens[0].ID)
	notFound(t, "get token", err)

	// Writes by id.
	notFound(t, "update application", applications.Update(b, db, app, applications.Input{Company: "Evil", Role: "Evil"}))
	notFound(t, "set status", applications.SetStatus(b, db, app, "rejected", "x", today))
	notFound(t, "update document", documents.Update(b, db, doc, documents.Input{Kind: documents.CoverLetter, Body: "changed"}))
	_, err = documents.Add(b, db, app, documents.Input{Kind: documents.Answer, Title: "q", Body: "planted"})
	notFound(t, "add document to application", err)
	_, err = documents.AddPDF(b, db, app, "evil.pdf", []byte("%PDF-1.7 planted"))
	notFound(t, "add pdf to application", err)
	notFound(t, "update past job", wins.UpdateJob(b, db, job, wins.PastJobInput{Employer: "Evil"}))
	notFound(t, "update win", wins.UpdateWin(b, db, win, wins.WinInput{Title: "Evil"}))
	notFound(t, "revoke token", apitokens.Revoke(b, db, tokens[0].ID, time.Now()))

	// Searches belong to a user too: B cannot read, rename or list into A's.
	aSearch, err := searches.Active(a, db)
	if err != nil {
		t.Fatal(err)
	}
	_, err = searches.Get(b, db, aSearch.ID)
	notFound(t, "get search", err)
	notFound(t, "rename search", searches.Rename(b, db, aSearch.ID, "Evil"))
	notFound(t, "reopen search", searches.Reopen(b, db, aSearch.ID))
	notFound(t, "delete search", searches.Delete(b, db, aSearch.ID))
	_, _, err = applications.List(b, db, applications.Filter{SearchID: aSearch.ID})
	notFound(t, "list applications in A's search", err)
	_, err = applications.Counts(b, db, aSearch.ID)
	notFound(t, "count applications in A's search", err)
	if bSearch, _ := searches.Active(b, db); bSearch.ID == aSearch.ID {
		t.Error("A and B share a search")
	}
	if _, err := searches.Start(b, db, "B next"); err != nil {
		t.Fatal(err)
	}
	if still, _ := searches.Active(a, db); still.ID != aSearch.ID || !still.Active {
		t.Errorf("B starting a search changed A's: %+v", still)
	}
	if l, _ := searches.List(b, db); len(l) != 2 {
		t.Errorf("B sees %d searches, want their own 2", len(l))
	}

	// A win cannot point at someone else's past job.
	if _, err := wins.CreateWin(b, db, wins.WinInput{
		PastJobID: uuid.NullUUID{UUID: job, Valid: true}, Title: "Borrowed",
	}); err == nil {
		t.Error("B made a win under A's past job")
	}

	// Lists and searches come back empty.
	if l, _, _ := applications.List(b, db, applications.Filter{}); len(l) != 0 {
		t.Errorf("B lists %d applications", len(l))
	}
	if l, _, _ := applications.List(b, db, applications.Filter{Query: "Acme"}); len(l) != 0 {
		t.Errorf("B finds %d applications by name", len(l))
	}
	if l, _, _ := applications.List(b, db, applications.Filter{Query: "the listing"}); len(l) != 0 {
		t.Errorf("B finds %d applications by listing text", len(l))
	}
	if c, _ := applications.Counts(b, db, uuid.Nil); len(c) != 0 {
		t.Errorf("B counts %v", c)
	}
	if e, _ := applications.Events(b, db, app); len(e) != 0 {
		t.Errorf("B reads %d events", len(e))
	}
	if l, _ := documents.ForApplication(b, db, app); len(l) != 0 {
		t.Errorf("B lists %d documents of A's application", len(l))
	}
	if l, _, _ := documents.Search(b, db, "secret", ""); len(l) != 0 {
		t.Errorf("B finds %d documents", len(l))
	}
	if l, _ := documents.PDFs(b, db, app); len(l) != 0 {
		t.Errorf("B lists %d pdfs", len(l))
	}
	if l, _, _ := wins.Jobs(b, db, ""); len(l) != 0 {
		t.Errorf("B lists %d past jobs", len(l))
	}
	if l, _ := wins.JobOptions(b, db); len(l) != 0 {
		t.Errorf("B has %d job options", len(l))
	}
	if l, _, _ := wins.Search(b, db, wins.Filter{}); len(l) != 0 {
		t.Errorf("B lists %d wins", len(l))
	}
	if l, _, _ := wins.Search(b, db, wins.Filter{Skill: "go"}); len(l) != 0 {
		t.Errorf("B finds %d wins by skill", len(l))
	}
	if l, _, _ := wins.Search(b, db, wins.Filter{JobID: uuid.NullUUID{UUID: job, Valid: true}}); len(l) != 0 {
		t.Errorf("B finds %d wins by A's job", len(l))
	}
	if l, _ := wins.SkillCounts(b, db); len(l) != 0 {
		t.Errorf("B sees skills %v", l)
	}
	if l, _ := apitokens.List(b, db); len(l) != 0 {
		t.Errorf("B lists %d tokens", len(l))
	}

	// A's data is exactly as it was.
	got, err := applications.Get(a, db, app)
	if err != nil || got.Company != "Acme" || got.Notes != "private notes" || got.Status != "applied" || got.ListingText != "the listing" {
		t.Errorf("A's application changed: %+v, %v", got, err)
	}
	if e, _ := applications.Events(a, db, app); len(e) != 1 {
		t.Errorf("A has %d events", len(e))
	}
	if d, _ := documents.ForApplication(a, db, app); len(d) != 1 || d[0].Body != "secret letter" {
		t.Errorf("A's documents changed: %+v", d)
	}
	if p, _ := documents.PDFs(a, db, app); len(p) != 1 {
		t.Errorf("A has %d pdfs", len(p))
	}
	if j, err := wins.GetJob(a, db, job); err != nil || j.Employer != "Old Co" {
		t.Errorf("A's job changed: %+v, %v", j, err)
	}
	if w, err := wins.GetWin(a, db, win); err != nil || w.Title != "Shipped it" || !w.PastJobID.Valid {
		t.Errorf("A's win changed: %+v, %v", w, err)
	}
	if tk, _ := apitokens.Get(a, db, tokens[0].ID); tk.RevokedAt != nil {
		t.Error("A's token was revoked by B")
	}
	// The token still names A, and only A.
	tok, err := apitokens.Authenticate(context.Background(), db, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if aid, _ := userctx.From(a); tok.UserID != aid {
		t.Errorf("token belongs to %v, want %v", tok.UserID, aid)
	}
}

// TestTwoUsersMayKeepTheSameListing: the duplicate check is per user.
func TestTwoUsersMayKeepTheSameListing(t *testing.T) {
	db := testutil.NewDB(t)
	a := testutil.NewUser(t, db, "a@example.com")
	b := testutil.NewUser(t, db, "b@example.com")
	in := applications.Input{Company: "Acme", Role: "Staff", ListingURL: "https://acme.example/1"}
	if _, err := applications.Create(a, db, in, "", today); err != nil {
		t.Fatal(err)
	}
	if _, err := applications.Create(b, db, in, "", today); err != nil {
		t.Errorf("B was blocked by A's row: %v", err)
	}
	if _, err := applications.Create(a, db, in, "", today); err == nil {
		t.Error("A saved a duplicate")
	}
}

// TestNoUserFailsClosed: a call with no user is a bug, never an empty list.
func TestNoUserFailsClosed(t *testing.T) {
	db, a := testutil.NewDBAs(t)
	none := context.Background()
	app, err := applications.Create(a, db, applications.Input{Company: "C", Role: "R"}, "", today)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	checks := map[string]error{}
	_, checks["applications.Get"] = applications.Get(none, db, app)
	_, _, checks["applications.List"] = applications.List(none, db, applications.Filter{})
	_, checks["applications.Counts"] = applications.Counts(none, db, uuid.Nil)
	_, checks["searches.Active"] = searches.Active(none, db)
	_, checks["searches.Get"] = searches.Get(none, db, id)
	_, checks["searches.List"] = searches.List(none, db)
	_, checks["searches.Start"] = searches.Start(none, db, "Next")
	checks["searches.Rename"] = searches.Rename(none, db, id, "Next")
	checks["searches.Reopen"] = searches.Reopen(none, db, id)
	checks["searches.Delete"] = searches.Delete(none, db, id)
	_, checks["applications.Create"] = applications.Create(none, db, applications.Input{Company: "C", Role: "R"}, "", today)
	checks["applications.Update"] = applications.Update(none, db, app, applications.Input{Company: "C", Role: "R"})
	checks["applications.SetStatus"] = applications.SetStatus(none, db, app, "applied", "", today)
	_, checks["applications.Events"] = applications.Events(none, db, app)
	_, checks["documents.Add"] = documents.Add(none, db, app, documents.Input{Kind: documents.CoverLetter, Body: "x"})
	checks["documents.Update"] = documents.Update(none, db, id, documents.Input{Kind: documents.CoverLetter, Body: "x"})
	_, checks["documents.Get"] = documents.Get(none, db, id)
	_, checks["documents.ForApplication"] = documents.ForApplication(none, db, app)
	_, _, checks["documents.Search"] = documents.Search(none, db, "", "")
	_, checks["documents.AddPDF"] = documents.AddPDF(none, db, app, "a.pdf", []byte("%PDF-1.7"))
	_, checks["documents.PDFs"] = documents.PDFs(none, db, app)
	_, _, checks["documents.GetPDF"] = documents.GetPDF(none, db, id)
	_, checks["wins.CreateJob"] = wins.CreateJob(none, db, wins.PastJobInput{Employer: "E"})
	checks["wins.UpdateJob"] = wins.UpdateJob(none, db, id, wins.PastJobInput{Employer: "E"})
	_, checks["wins.GetJob"] = wins.GetJob(none, db, id)
	_, _, checks["wins.Jobs"] = wins.Jobs(none, db, "")
	_, checks["wins.JobOptions"] = wins.JobOptions(none, db)
	_, checks["wins.CreateWin"] = wins.CreateWin(none, db, wins.WinInput{Title: "T"})
	checks["wins.UpdateWin"] = wins.UpdateWin(none, db, id, wins.WinInput{Title: "T"})
	_, checks["wins.GetWin"] = wins.GetWin(none, db, id)
	_, _, checks["wins.Search"] = wins.Search(none, db, wins.Filter{})
	_, checks["wins.SkillCounts"] = wins.SkillCounts(none, db)
	_, checks["apitokens.Create"] = apitokens.Create(none, db, "t", false, time.Now())
	_, checks["apitokens.List"] = apitokens.List(none, db)
	_, checks["apitokens.Get"] = apitokens.Get(none, db, id)
	checks["apitokens.Revoke"] = apitokens.Revoke(none, db, id, time.Now())
	for name, err := range checks {
		if !errors.Is(err, userctx.ErrNoUser) {
			t.Errorf("%s with no user: err = %v", name, err)
		}
	}
	if len(checks) < 28 {
		t.Errorf("only %d calls checked", len(checks))
	}
}
