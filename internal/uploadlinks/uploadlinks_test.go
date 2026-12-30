package uploadlinks_test

import (
	"strings"
	"testing"
	"time"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/documents"
	"job-tracker/internal/testutil"
	"job-tracker/internal/uploadlinks"
)

var now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

var pdf = []byte("%PDF-1.7 resume")

func TestALinkSavesOnePDFAsTheNextVersionThenStopsWorking(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", dates.New(2026, 12, 30))
	first, _, err := uploadlinks.Create(ctx, db, appID, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := uploadlinks.Redeem(ctx, db, first, "resume.pdf", pdf, now.Add(time.Minute))
	if err != nil || got.Version != 1 || got.ApplicationID != appID {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := uploadlinks.Redeem(ctx, db, first, "again.pdf", pdf, now.Add(2*time.Minute)); err != uploadlinks.ErrNoLink {
		t.Fatalf("second use: %v", err)
	}
	second, _, _ := uploadlinks.Create(ctx, db, appID, now)
	if got, err = uploadlinks.Redeem(ctx, db, second, "resume2.pdf", pdf, now); err != nil || got.Version != 2 {
		t.Fatalf("second link: %+v, %v", got, err)
	}
	if list, _ := documents.PDFs(ctx, db, appID); len(list) != 2 {
		t.Fatalf("pdfs = %+v", list)
	}
}

func TestALinkExpiresAndAGuessedSecretFails(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", dates.New(2026, 12, 30))
	secret, expires, _ := uploadlinks.Create(ctx, db, appID, now)
	if !expires.Equal(now.Add(uploadlinks.Lifetime)) {
		t.Errorf("expires = %v", expires)
	}
	if _, err := uploadlinks.Redeem(ctx, db, secret, "r.pdf", pdf, expires); err != uploadlinks.ErrNoLink {
		t.Errorf("at the expiry time: %v", err)
	}
	for _, bad := range []string{"", "nope", "up_" + strings.Repeat("a", 43), strings.ToUpper(secret)} {
		if _, err := uploadlinks.Redeem(ctx, db, bad, "r.pdf", pdf, now); err != uploadlinks.ErrNoLink {
			t.Errorf("secret %q: %v", bad, err)
		}
	}
	if list, _ := documents.PDFs(ctx, db, appID); len(list) != 0 {
		t.Errorf("something was saved: %+v", list)
	}
}

func TestABadFileIsRefusedWithoutUsingUpTheLink(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", dates.New(2026, 12, 30))
	secret, _, _ := uploadlinks.Create(ctx, db, appID, now)
	for name, data := range map[string][]byte{"empty": nil, "not a pdf": []byte("hello"), "too big": append([]byte("%PDF-"), make([]byte, documents.PDFMax)...)} {
		if _, err := uploadlinks.Redeem(ctx, db, secret, "r.pdf", data, now); err == nil || !isInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := uploadlinks.Redeem(ctx, db, secret, "r.pdf", pdf, now); err != nil {
		t.Fatalf("the link was used up by bad files: %v", err)
	}
}

func isInvalid(err error) bool { _, ok := apperr.Message(err); return ok }

func TestALinkCanOnlyBeMadeForYourOwnApplicationAndSavesUnderYou(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	appID, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", dates.New(2026, 12, 30))
	other := testutil.NewUser(t, db, "other@example.test")
	if _, _, err := uploadlinks.Create(other, db, appID, now); err != apperr.ErrNotFound {
		t.Fatalf("another user's application: %v", err)
	}
	secret, _, _ := uploadlinks.Create(ctx, db, appID, now)
	// Redeeming has no signed-in user: the link decides whose it is, even when
	// the caller's context belongs to someone else.
	if _, err := uploadlinks.Redeem(other, db, secret, "r.pdf", pdf, now); err != nil {
		t.Fatal(err)
	}
	if list, _ := documents.PDFs(ctx, db, appID); len(list) != 1 {
		t.Errorf("owner sees %+v", list)
	}
	if list, _ := documents.PDFs(other, db, appID); len(list) != 0 {
		t.Errorf("the other user sees %+v", list)
	}
}
