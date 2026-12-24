package wins_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"job-tracker/internal/apperr"
	"job-tracker/internal/dates"
	"job-tracker/internal/testutil"
	"job-tracker/internal/wins"
)

func isInvalid(err error) bool { _, ok := apperr.Message(err); return ok }

func TestSkillsAreCleanedAndSearchable(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	job, err := wins.CreateJob(ctx, db, wins.PastJobInput{Employer: "Old Co", Pros: "Great team", Cons: "No growth"})
	if err != nil {
		t.Fatal(err)
	}
	link := uuid.NullUUID{UUID: job, Valid: true}
	id, err := wins.CreateWin(ctx, db, wins.WinInput{
		PastJobID: link, Title: "Cut deploy time 80%", Story: "Moved CI to caching.",
		Skills: wins.ParseSkills(" Go,  CI/CD , go,, Mentoring "),
	})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := wins.GetWin(ctx, db, id)
	if want := []string{"go", "ci/cd", "mentoring"}; !slices.Equal(w.Skills, want) {
		t.Fatalf("skills = %v, want %v", w.Skills, want)
	}
	if w.Job != "Old Co" {
		t.Fatalf("job = %q", w.Job)
	}
	wins.CreateWin(ctx, db, wins.WinInput{Title: "Shipped billing", Skills: []string{"postgres"}})

	list, _, _ := wins.Search(ctx, db, wins.Filter{Skill: "GO"})
	if len(list) != 1 || list[0].Title != "Cut deploy time 80%" {
		t.Fatalf("by skill = %+v", list)
	}
	if list, _, _ := wins.Search(ctx, db, wins.Filter{Query: "old co"}); len(list) != 1 {
		t.Fatalf("by employer = %+v", list)
	}
	if list, _, _ := wins.Search(ctx, db, wins.Filter{Query: "caching"}); len(list) != 1 {
		t.Fatalf("by story = %+v", list)
	}
	if list, _, _ := wins.Search(ctx, db, wins.Filter{JobID: link}); len(list) != 1 {
		t.Fatalf("by job = %+v", list)
	}
	if list, _, _ := wins.Search(ctx, db, wins.Filter{Skill: "rust"}); len(list) != 0 {
		t.Fatalf("unused skill matched %+v", list)
	}
	counts, _ := wins.SkillCounts(ctx, db)
	if len(counts) != 4 {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestWinRefusals(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	if _, err := wins.CreateWin(ctx, db, wins.WinInput{}); !isInvalid(err) {
		t.Errorf("no title: err = %v", err)
	}
	ghost := uuid.NullUUID{UUID: uuid.New(), Valid: true}
	if _, err := wins.CreateWin(ctx, db, wins.WinInput{Title: "x", PastJobID: ghost}); !isInvalid(err) {
		t.Errorf("unknown job: err = %v", err)
	}
	many := make([]string, wins.SkillsMax+1)
	for i := range many {
		many[i] = "skill" + string(rune('a'+i))
	}
	if _, err := wins.CreateWin(ctx, db, wins.WinInput{Title: "x", Skills: many}); !isInvalid(err) {
		t.Errorf("too many skills: err = %v", err)
	}
	if err := wins.UpdateWin(ctx, db, uuid.New(), wins.WinInput{Title: "x"}); err != apperr.ErrNotFound {
		t.Errorf("update missing: err = %v", err)
	}
}

func TestPastJobRoundTripAndOrder(t *testing.T) {
	db, ctx := testutil.NewDBAs(t)
	wins.CreateJob(ctx, db, wins.PastJobInput{Employer: "First", StartedOn: dates.New(2015, 1, 1), EndedOn: dates.New(2019, 1, 1)})
	wins.CreateJob(ctx, db, wins.PastJobInput{Employer: "Current", StartedOn: dates.New(2020, 1, 1)})
	if _, err := wins.CreateJob(ctx, db, wins.PastJobInput{}); !isInvalid(err) {
		t.Errorf("no employer: err = %v", err)
	}
	list, _, err := wins.Jobs(ctx, db, "")
	if err != nil || len(list) != 2 || list[0].Employer != "Current" {
		t.Fatalf("jobs = %+v, %v", list, err)
	}
	if !list[0].EndedOn.IsZero() || list[1].EndedOn != dates.New(2019, 1, 1) {
		t.Fatalf("dates = %+v", list)
	}
}
