package documents_test

import (
	"strings"
	"testing"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/documents"
	"job-tracker/internal/testutil"
)

func isInvalid(err error) bool { _, ok := apperr.Message(err); return ok }

func pdf(s string) []byte { return []byte("%PDF-1.7\n" + s) }

func TestMarkdownIsKeptExactly(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", dates.Date{})
	body := "## Why this role\n\nI like **small teams**.\n\n- one\n- two\n"
	id, err := documents.Add(ctx, db, appID, documents.Input{Kind: documents.CoverLetter, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := documents.Get(ctx, db, id)
	if d.Body != strings.TrimSpace(body) {
		t.Fatalf("body = %q", d.Body)
	}
}

func TestAnswerNeedsItsQuestion(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", dates.Date{})
	if _, err := documents.Add(ctx, db, appID, documents.Input{Kind: documents.Answer, Body: "text"}); !isInvalid(err) {
		t.Errorf("answer without question: err = %v", err)
	}
	if _, err := documents.Add(ctx, db, appID, documents.Input{Kind: documents.CoverLetter}); !isInvalid(err) {
		t.Errorf("empty letter: err = %v", err)
	}
	if _, err := documents.Add(ctx, db, appID, documents.Input{Kind: "poem", Body: "x"}); !isInvalid(err) {
		t.Errorf("unknown kind: err = %v", err)
	}
	if _, err := documents.Add(ctx, db, [16]byte{9}, documents.Input{Kind: documents.CoverLetter, Body: "x"}); err != apperr.ErrNotFound {
		t.Errorf("missing application: err = %v", err)
	}
}

func TestSearchFindsAnswersAcrossApplications(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	a1, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", dates.Date{})
	a2, _ := applications.Create(ctx, db, applications.Input{Company: "B", Role: "R"}, "", dates.Date{})
	documents.Add(ctx, db, a1, documents.Input{Kind: documents.Answer, Title: "Why us?", Body: "Your mission."})
	documents.Add(ctx, db, a2, documents.Input{Kind: documents.CoverLetter, Body: "Dear team, mission first."})
	got, _, err := documents.Search(ctx, db, "mission", documents.Answer)
	if err != nil || len(got) != 1 || got[0].Title != "Why us?" {
		t.Fatalf("answers = %+v, %v", got, err)
	}
	if got, _, _ := documents.Search(ctx, db, "mission", ""); len(got) != 2 {
		t.Fatalf("both kinds = %d", len(got))
	}
}

func TestPDFVersionsAreKeptAndNeverOverwritten(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", dates.Date{})
	first, err := documents.AddPDF(ctx, db, appID, "resume.pdf", pdf("one"))
	if err != nil || first.Version != 1 {
		t.Fatalf("first = %+v, %v", first, err)
	}
	second, err := documents.AddPDF(ctx, db, appID, "resume-v2.pdf", pdf("two"))
	if err != nil || second.Version != 2 {
		t.Fatalf("second = %+v, %v", second, err)
	}
	_, data, err := documents.GetPDF(ctx, db, first.ID)
	if err != nil || string(data) != string(pdf("one")) {
		t.Fatalf("v1 changed: %q, %v", data, err)
	}
	list, _ := documents.PDFs(ctx, db, appID)
	if len(list) != 2 || list[0].Version != 2 {
		t.Fatalf("list = %+v", list)
	}
	// Even straight SQL cannot rewrite a saved PDF.
	if _, err := db.Exec(`UPDATE resume_pdfs SET data = '\x25504446'`); err == nil {
		t.Fatal("a saved PDF was updated")
	}
}

func TestPDFRefusals(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", dates.Date{})
	big := append(pdf(""), make([]byte, documents.PDFMax)...)
	for name, tc := range map[string]struct {
		file string
		data []byte
	}{
		"empty":     {"a.pdf", nil},
		"not a pdf": {"a.pdf", []byte("hello")},
		"too big":   {"a.pdf", big},
		"no name":   {"", pdf("x")},
	} {
		if _, err := documents.AddPDF(ctx, db, appID, tc.file, tc.data); !isInvalid(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := documents.AddPDF(ctx, db, [16]byte{9}, "a.pdf", pdf("x")); err != apperr.ErrNotFound {
		t.Errorf("missing application: err = %v", err)
	}
	if list, _ := documents.PDFs(ctx, db, appID); len(list) != 0 {
		t.Errorf("refused uploads were saved: %+v", list)
	}
}
