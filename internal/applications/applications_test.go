package applications_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/testutil"
)

var (
	today = dates.New(2026, 12, 23)
)

func isInvalid(err error) bool { _, ok := apperr.Message(err); return ok }

func TestCreateSavesTheSnapshotAndFirstEvent(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, err := applications.Create(ctx, db, applications.Input{
		Company: " Acme ", Role: "Staff Engineer", ListingURL: "https://acme.test/jobs/1", ListingText: "Build things.",
	}, "", today)
	if err != nil {
		t.Fatal(err)
	}
	a, err := applications.Get(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Company != "Acme" || a.Status != "saved" || a.ListingText != "Build things." || !a.AppliedOn.IsZero() {
		t.Fatalf("got %+v", a)
	}
	events, _ := applications.Events(ctx, db, id)
	if len(events) != 1 || events[0].Status != "saved" {
		t.Fatalf("events = %+v", events)
	}
}

func TestCreateAsAppliedSetsTheDate(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, err := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "applied", today)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := applications.Get(ctx, db, id)
	if a.AppliedOn != today {
		t.Fatalf("applied_on = %q", a.AppliedOn)
	}
}

func TestDuplicateIsRefusedButANewListingIsNot(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	in := applications.Input{Company: "Acme", Role: "Dev", ListingURL: "https://a.test/1"}
	if _, err := applications.Create(ctx, db, in, "", today); err != nil {
		t.Fatal(err)
	}
	in.Company = "ACME"
	if _, err := applications.Create(ctx, db, in, "", today); !isInvalid(err) {
		t.Fatalf("duplicate err = %v", err)
	}
	in.ListingURL = "https://a.test/2"
	if _, err := applications.Create(ctx, db, in, "", today); err != nil {
		t.Fatalf("same role, new listing: %v", err)
	}
}

func TestInvalidInput(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	for name, in := range map[string]applications.Input{
		"no company":   {Role: "R"},
		"no role":      {Company: "C"},
		"js link":      {Company: "C", Role: "R", ListingURL: "javascript:alert(1)"},
		"bad resume":   {Company: "C", Role: "R", ResumeDocURL: "ftp://x"},
		"huge listing": {Company: "C", Role: "R", ListingText: string(make([]byte, 0)) + repeat("x", applications.ListingMax+1)},
	} {
		if _, err := applications.Create(ctx, db, in, "", today); !isInvalid(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "maybe", today); !isInvalid(err) {
		t.Errorf("unknown status: err = %v", err)
	}
}

func repeat(s string, n int) string {
	out := make([]byte, 0, n)
	for range n {
		out = append(out, s...)
	}
	return string(out)
}

func TestListingSnapshotIsWriteOnce(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", today)
	a, _ := applications.Get(ctx, db, id)
	in := applications.Input{Company: a.Company, Role: a.Role, ListingText: "First text"}
	if err := applications.Update(ctx, db, id, in); err != nil {
		t.Fatalf("filling an empty snapshot: %v", err)
	}
	in.ListingText = "Rewritten"
	if err := applications.Update(ctx, db, id, in); !isInvalid(err) {
		t.Fatalf("changing the snapshot: err = %v", err)
	}
	in.ListingText = "First text"
	in.Notes = "unchanged snapshot, new note"
	if err := applications.Update(ctx, db, id, in); err != nil {
		t.Fatalf("resending the same snapshot: %v", err)
	}
	got, _ := applications.Get(ctx, db, id)
	if got.ListingText != "First text" || got.Notes != in.Notes {
		t.Fatalf("got %+v", got)
	}
}

func TestStatusChangesAreRecorded(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", today)
	later := today.AddDays(3)
	for _, step := range []struct{ status, note string }{
		{"applied", ""}, {"applied", ""}, {"screening", "call on Friday"},
	} {
		if err := applications.SetStatus(ctx, db, id, step.status, step.note, later); err != nil {
			t.Fatal(err)
		}
	}
	events, _ := applications.Events(ctx, db, id)
	var got []string
	for _, e := range events {
		got = append(got, e.Status+":"+e.Note)
	}
	want := []string{"saved:", "applied:", "screening:call on Friday"}
	if len(got) != len(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %v, want %v", got, want)
		}
	}
	a, _ := applications.Get(ctx, db, id)
	if a.Status != "screening" || a.AppliedOn != later {
		t.Fatalf("got status %q applied_on %q", a.Status, a.AppliedOn)
	}
	// A date already set is kept when the status comes back around.
	_ = applications.SetStatus(ctx, db, id, "saved", "", today.AddDays(9))
	_ = applications.SetStatus(ctx, db, id, "applied", "", today.AddDays(9))
	a, _ = applications.Get(ctx, db, id)
	if a.AppliedOn != later {
		t.Fatalf("applied_on moved to %q", a.AppliedOn)
	}
}

func TestSetStatusRefusals(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "C", Role: "R"}, "", today)
	if err := applications.SetStatus(ctx, db, id, "ghosted", "", today); !isInvalid(err) {
		t.Errorf("unknown status: err = %v", err)
	}
	missing := [16]byte{1}
	if err := applications.SetStatus(ctx, db, missing, "applied", "", today); err != apperr.ErrNotFound {
		t.Errorf("missing application: err = %v", err)
	}
}

func TestListFilters(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	mk := func(company, role, status, text string, applied dates.Date) {
		t.Helper()
		_, err := applications.Create(ctx, db, applications.Input{
			Company: company, Role: role, ListingText: text, AppliedOn: applied,
		}, status, today)
		if err != nil {
			t.Fatal(err)
		}
	}
	mk("Acme", "Backend", "applied", "Go and Postgres", today.AddDays(-10))
	mk("Globex", "Full stack", "rejected", "React and Node", today.AddDays(-2))
	mk("Initech", "Tech lead", "saved", "Go services", dates.Date{})

	names := func(f applications.Filter) []string {
		list, _, err := applications.List(ctx, db, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range list {
			out = append(out, a.Company)
		}
		return out
	}
	if got := names(applications.Filter{}); len(got) != 3 {
		t.Errorf("all = %v", got)
	}
	if got := names(applications.Filter{Query: "postgres"}); len(got) != 1 || got[0] != "Acme" {
		t.Errorf("listing text search = %v", got)
	}
	if got := names(applications.Filter{Status: "rejected"}); len(got) != 1 || got[0] != "Globex" {
		t.Errorf("status = %v", got)
	}
	if got := names(applications.Filter{From: today.AddDays(-5)}); len(got) != 1 || got[0] != "Globex" {
		t.Errorf("from = %v", got)
	}
	if got := names(applications.Filter{To: today.AddDays(-5)}); len(got) != 1 || got[0] != "Acme" {
		t.Errorf("to = %v", got)
	}
	if _, _, err := applications.List(ctx, db, applications.Filter{Status: "ghosted"}); !isInvalid(err) {
		t.Errorf("unknown status filter: err = %v", err)
	}
	// The listing text is only in Get, so a list stays small.
	list, _, _ := applications.List(ctx, db, applications.Filter{})
	for _, a := range list {
		if a.ListingText != "" {
			t.Errorf("%s: list returned the listing text", a.Company)
		}
	}
}

func TestFollowUpContactAndPrioritySaveAndUpdate(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	due := dates.New(2027, 1, 5)
	id, err := applications.Create(ctx, db, applications.Input{
		Company: "A", Role: "R", FollowUpOn: due, Contact: " Sam Lee ", Priority: "hot",
	}, "applied", today)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := applications.Get(ctx, db, id)
	if a.FollowUpOn != due || a.Contact != "Sam Lee" || a.Priority != "hot" {
		t.Fatalf("got %+v", a)
	}
	// Clearing all three works: blank means not set.
	if err := applications.Update(ctx, db, id, applications.Input{Company: "A", Role: "R"}); err != nil {
		t.Fatal(err)
	}
	a, _ = applications.Get(ctx, db, id)
	if !a.FollowUpOn.IsZero() || a.Contact != "" || a.Priority != "" {
		t.Fatalf("not cleared: %+v", a)
	}
}

func TestPriorityMustBeHotWarmOrCold(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	if _, err := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R", Priority: "urgent"}, "", today); !isInvalid(err) {
		t.Fatalf("create err = %v", err)
	}
	if _, err := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R", Contact: repeat("x", 201)}, "", today); !isInvalid(err) {
		t.Fatalf("long contact err = %v", err)
	}
	if _, _, err := applications.List(ctx, db, applications.Filter{Priority: "urgent"}); !isInvalid(err) {
		t.Fatalf("list priority err = %v", err)
	}
	if _, _, err := applications.List(ctx, db, applications.Filter{Sort: "random(); drop table applications"}); !isInvalid(err) {
		t.Fatalf("list sort err = %v", err)
	}
}

func names(list []applications.Application) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Company)
	}
	return out
}

func TestListSortsByPriorityAndFollowUp(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	for _, in := range []applications.Input{
		{Company: "none", Role: "R"},
		{Company: "cold", Role: "R", Priority: "cold", FollowUpOn: dates.New(2027, 1, 1)},
		{Company: "hot", Role: "R", Priority: "hot", FollowUpOn: dates.New(2027, 3, 1)},
		{Company: "warm", Role: "R", Priority: "warm", FollowUpOn: dates.New(2027, 2, 1)},
	} {
		if _, err := applications.Create(ctx, db, in, "applied", today); err != nil {
			t.Fatal(err)
		}
	}
	byPriority, _, _ := applications.List(ctx, db, applications.Filter{Sort: "priority"})
	if got := names(byPriority); !slices.Equal(got, []string{"hot", "warm", "cold", "none"}) {
		t.Fatalf("priority order = %v", got)
	}
	byDate, _, _ := applications.List(ctx, db, applications.Filter{Sort: "follow_up"})
	if got := names(byDate); !slices.Equal(got, []string{"cold", "warm", "hot", "none"}) {
		t.Fatalf("follow-up order = %v (undated must be last)", got)
	}
	hot, _, _ := applications.List(ctx, db, applications.Filter{Priority: "hot"})
	if got := names(hot); !slices.Equal(got, []string{"hot"}) {
		t.Fatalf("hot filter = %v", got)
	}
}

func TestFollowUpByLeavesOutDateBoundaryAndClosedApplications(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	limit := dates.New(2027, 1, 10)
	mk := func(company string, on dates.Date, status string) uuid.UUID {
		id, err := applications.Create(ctx, db, applications.Input{Company: company, Role: "R", FollowUpOn: on}, "applied", today)
		if err != nil {
			t.Fatal(err)
		}
		if status != "applied" {
			if err := applications.SetStatus(ctx, db, id, status, "", today); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	mk("late", dates.New(2026, 12, 1), "applied")
	mk("on the day", limit, "screening")
	mk("too far", limit.AddDays(1), "applied")
	mk("no date", dates.Date{}, "applied")
	mk("rejected", dates.New(2026, 12, 1), "rejected")
	mk("withdrawn", dates.New(2026, 12, 1), "withdrawn")
	list, _, err := applications.List(ctx, db, applications.Filter{FollowUpBy: limit, Sort: "follow_up"})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(list); !slices.Equal(got, []string{"late", "on the day"}) {
		t.Fatalf("due = %v", got)
	}
}

func TestPatchAppendsAndReplacesNotesAndKeepsTheRest(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	due := dates.New(2027, 1, 5)
	id, err := applications.Create(ctx, db, applications.Input{
		Company: "A", Role: "R", Notes: "NOT APPLIED YET", PayNote: "$200k", Contact: "Sam", Priority: "cold",
	}, "saved", today)
	if err != nil {
		t.Fatal(err)
	}
	add := "Applied 2026-12-30."
	if err := applications.Patch(ctx, db, id, applications.Change{Notes: &add, AppendNotes: true, FollowUpOn: &due}); err != nil {
		t.Fatal(err)
	}
	a, _ := applications.Get(ctx, db, id)
	if a.Notes != "NOT APPLIED YET\n\nApplied 2026-12-30." || a.FollowUpOn != due || a.PayNote != "$200k" || a.Contact != "Sam" || a.Priority != "cold" || a.Status != "saved" {
		t.Fatalf("got %+v", a)
	}
	// Appending to empty notes adds no leading blank lines.
	id2, _ := applications.Create(ctx, db, applications.Input{Company: "B", Role: "R"}, "", today)
	if err := applications.Patch(ctx, db, id2, applications.Change{Notes: &add, AppendNotes: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := applications.Get(ctx, db, id2); b.Notes != add {
		t.Fatalf("notes = %q", b.Notes)
	}
	// Replace swaps the notes; a blank pay note and priority clear; a zero date clears the follow-up.
	fresh, blank, none := "Rewritten.", "", dates.Date{}
	if err := applications.Patch(ctx, db, id, applications.Change{Notes: &fresh, PayNote: &blank, Priority: &blank, FollowUpOn: &none}); err != nil {
		t.Fatal(err)
	}
	a, _ = applications.Get(ctx, db, id)
	if a.Notes != fresh || a.PayNote != "" || a.Priority != "" || !a.FollowUpOn.IsZero() {
		t.Fatalf("got %+v", a)
	}
}

func TestPatchLogsEachChangeInTheHistoryWithoutChangingStatus(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R"}, "applied", today)
	n, hot := "More.", "hot"
	if err := applications.Patch(ctx, db, id, applications.Change{Notes: &n, AppendNotes: true, Priority: &hot}); err != nil {
		t.Fatal(err)
	}
	events, _ := applications.Events(ctx, db, id)
	if len(events) != 2 || events[1].Status != "applied" || events[1].Note != "Edited: notes (added to), priority" {
		t.Fatalf("events = %+v", events)
	}
	// A patch that changes nothing records nothing.
	if err := applications.Patch(ctx, db, id, applications.Change{Priority: &hot}); err != nil {
		t.Fatal(err)
	}
	if events, _ = applications.Events(ctx, db, id); len(events) != 2 {
		t.Fatalf("no-op logged: %+v", events)
	}
}

func TestPatchRefusals(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R", Notes: strings.Repeat("x", 4990)}, "", today)
	long, bad := strings.Repeat("y", 20), "lukewarm"
	if err := applications.Patch(ctx, db, id, applications.Change{Notes: &long, AppendNotes: true}); !isInvalid(err) {
		t.Errorf("an append past the notes limit: %v", err)
	}
	if err := applications.Patch(ctx, db, id, applications.Change{Priority: &bad}); !isInvalid(err) {
		t.Errorf("bad priority: %v", err)
	}
	if err := applications.Patch(ctx, db, id, applications.Change{}); !isInvalid(err) {
		t.Errorf("an empty patch: %v", err)
	}
	if err := applications.Patch(ctx, db, uuid.New(), applications.Change{Priority: &bad}); err != apperr.ErrNotFound {
		t.Errorf("missing id: %v", err)
	}
	a, _ := applications.Get(ctx, db, id)
	if len(a.Notes) != 4990 || a.Priority != "" {
		t.Errorf("a refused patch changed the row: %+v", a)
	}
}

func TestPatchCannotTouchAnotherUsersApplication(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	id, _ := applications.Create(ctx, db, applications.Input{Company: "A", Role: "R", Notes: "mine"}, "", today)
	other := testutil.NewUser(t, db, "other@example.test")
	n := "hijack"
	if err := applications.Patch(other, db, id, applications.Change{Notes: &n}); err != apperr.ErrNotFound {
		t.Fatalf("got %v, want not found", err)
	}
	if a, _ := applications.Get(ctx, db, id); a.Notes != "mine" {
		t.Fatalf("row changed: %+v", a)
	}
}
