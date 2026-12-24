package searches_test

import (
	"github.com/google/uuid"
	"testing"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/searches"
	"job-tracker/internal/testutil"
)

var today = dates.New(2026, 12, 23)

func TestTheFirstSearchIsMadeOnceAndReused(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	a, err := searches.Active(ctx, db)
	if err != nil || a.Name != searches.DefaultName || !a.Active {
		t.Fatalf("got %+v, %v", a, err)
	}
	b, _ := searches.Active(ctx, db)
	if a.ID != b.ID {
		t.Fatal("a second call made another search")
	}
	if l, _ := searches.List(ctx, db); len(l) != 1 {
		t.Fatalf("%d searches", len(l))
	}
}

func TestStartingASearchClosesTheOldOneAndKeepsItsApplications(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	old, _ := searches.Active(ctx, db)
	app, err := applications.Create(ctx, db, applications.Input{Company: "Acme", Role: "Dev"}, "applied", today)
	if err != nil {
		t.Fatal(err)
	}
	next, err := searches.Start(ctx, db, " Spring 2030 ")
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := searches.Active(ctx, db)
	if cur.ID != next || cur.Name != "Spring 2030" {
		t.Fatalf("active = %+v", cur)
	}
	closed, _ := searches.Get(ctx, db, old.ID)
	if closed.Active || closed.EndedAt == nil {
		t.Fatalf("old search still open: %+v", closed)
	}

	// The home view of the new search starts empty; the old one still has its row.
	fresh, _, _ := applications.List(ctx, db, applications.Filter{})
	if len(fresh) != 0 {
		t.Fatalf("new search shows %d applications", len(fresh))
	}
	kept, _, _ := applications.List(ctx, db, applications.Filter{SearchID: old.ID})
	if len(kept) != 1 || kept[0].ID != app {
		t.Fatalf("old search has %+v", kept)
	}
	if c, _ := applications.Counts(ctx, db, uuid.Nil); len(c) != 0 {
		t.Fatalf("new search counts %v", c)
	}
	if c, _ := applications.Counts(ctx, db, old.ID); c["applied"] != 1 {
		t.Fatalf("old search counts %v", c)
	}
	all, _, _ := applications.List(ctx, db, applications.Filter{AllSearches: true})
	if len(all) != 1 {
		t.Fatalf("all searches shows %d", len(all))
	}
	// Direct reads and edits of an application in a closed search still work.
	if _, err := applications.Get(ctx, db, app); err != nil {
		t.Fatal(err)
	}
}

func TestNewApplicationsGoToTheActiveSearch(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	first, _ := searches.Active(ctx, db)
	searches.Start(ctx, db, "Second")
	second, _ := searches.Active(ctx, db)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", today)
	a, _ := applications.Get(ctx, db, id)
	if a.SearchID != second.ID || a.SearchID == first.ID {
		t.Fatalf("application went to %v, want %v", a.SearchID, second.ID)
	}
}

func TestTheSameRoleCanBeAppliedForAgainInALaterSearch(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	in := applications.Input{Company: "Acme", Role: "Dev", ListingURL: "https://a.test/1"}
	if _, err := applications.Create(ctx, db, in, "", today); err != nil {
		t.Fatal(err)
	}
	if _, err := applications.Create(ctx, db, in, "", today); err == nil {
		t.Fatal("duplicate in the same search was allowed")
	}
	searches.Start(ctx, db, "Later")
	if _, err := applications.Create(ctx, db, in, "", today); err != nil {
		t.Fatalf("same role in a new search: %v", err)
	}
}

func TestNamesAreRequiredAndCanBeChanged(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	cur, _ := searches.Active(ctx, db)
	if _, err := searches.Start(ctx, db, "  "); !isInvalid(err) {
		t.Fatalf("blank start err = %v", err)
	}
	if err := searches.Rename(ctx, db, cur.ID, ""); !isInvalid(err) {
		t.Fatalf("blank rename err = %v", err)
	}
	if active, _ := searches.Active(ctx, db); active.ID != cur.ID {
		t.Fatal("a refused start closed the active search")
	}
	if err := searches.Rename(ctx, db, cur.ID, "Fall 2026"); err != nil {
		t.Fatal(err)
	}
	if got, _ := searches.Get(ctx, db, cur.ID); got.Name != "Fall 2026" {
		t.Fatalf("name = %q", got.Name)
	}
}

func TestListShowsTheActiveSearchFirstWithCounts(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "", today)
	applications.Create(ctx, db, applications.Input{Company: "B", Role: "R"}, "", today)
	searches.Start(ctx, db, "Next")
	l, _ := searches.List(ctx, db)
	if len(l) != 2 || !l[0].Active || l[0].Name != "Next" || l[0].Applications != 0 || l[1].Applications != 2 {
		t.Fatalf("list = %+v", l)
	}
}

func isInvalid(err error) bool { _, ok := apperr.Message(err); return ok }

func TestAMistakenSearchCanBeUndoneByReopeningOrDeleting(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	old, _ := searches.Active(ctx, db)
	app, _ := applications.Create(ctx, db, applications.Input{Company: "Acme", Role: "Dev"}, "applied", today)
	mistake, _ := searches.Start(ctx, db, "Oops")

	// Undo by reopening the old one: the mistake is closed, the old one is active again.
	if err := searches.Reopen(ctx, db, old.ID); err != nil {
		t.Fatal(err)
	}
	cur, _ := searches.Active(ctx, db)
	if cur.ID != old.ID || cur.EndedAt != nil {
		t.Fatalf("active = %+v", cur)
	}
	if m, _ := searches.Get(ctx, db, mistake); m.Active {
		t.Fatal("the mistaken search is still active")
	}
	if l, _, _ := applications.List(ctx, db, applications.Filter{}); len(l) != 1 || l[0].ID != app {
		t.Fatalf("home shows %+v", l)
	}
	// Reopening the active one is harmless.
	if err := searches.Reopen(ctx, db, old.ID); err != nil {
		t.Fatal(err)
	}

	// Undo the other way: start again, then delete the empty new one.
	again, _ := searches.Start(ctx, db, "Oops again")
	if err := searches.Delete(ctx, db, again); err != nil {
		t.Fatal(err)
	}
	cur, _ = searches.Active(ctx, db)
	if cur.ID != old.ID {
		t.Fatalf("after deleting the active one, active = %q, want the one just closed", cur.Name)
	}
	if _, err := searches.Get(ctx, db, again); err == nil {
		t.Fatal("deleted search is still there")
	}
}

func TestOnlyAnEmptySearchCanBeDeleted(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	full, _ := searches.Active(ctx, db)
	applications.Create(ctx, db, applications.Input{Company: "Acme", Role: "Dev"}, "applied", today)
	if err := searches.Delete(ctx, db, full.ID); !isInvalid(err) {
		t.Fatalf("delete with applications: %v", err)
	}
	if _, err := searches.Get(ctx, db, full.ID); err != nil {
		t.Fatal("the search with applications was deleted")
	}
	if l, _, _ := applications.List(ctx, db, applications.Filter{}); len(l) != 1 {
		t.Fatal("applications were lost")
	}
}

func TestDeletingTheOnlySearchLeavesAFreshActiveOne(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	only, _ := searches.Active(ctx, db)
	if err := searches.Delete(ctx, db, only.ID); err != nil {
		t.Fatal(err)
	}
	cur, err := searches.Active(ctx, db)
	if err != nil || cur.ID == only.ID || !cur.Active {
		t.Fatalf("active = %+v, %v", cur, err)
	}
}
