// Package deps is what controllers are handed.
package deps

import (
	"database/sql"
	"time"

	"job-tracker/internal/auth"
	"job-tracker/internal/dates"
	"job-tracker/internal/desk"
)

// Deps is shared by every controller. Use Now instead of time.Now so tests can
// control the clock.
type Deps struct {
	DB            *sql.DB
	Auth          *auth.Service
	Now           func() time.Time
	Location      *time.Location // decides what "today" means
	SecureCookies bool
	// AccessFormURL is where "Request access" posts. Empty turns the feature off.
	AccessFormURL string
	// TurnstileSiteKey is the public key of the human check on that form. "" leaves
	// the check off, which the forms service refuses if it requires one.
	TurnstileSiteKey string
	Desk             *desk.Link // nil hides the Feedback link
}

// Today is the current date where the user is.
func (d Deps) Today() dates.Date { return dates.Today(d.Now(), d.Location) }

// New wires the standard dependencies with the real clock.
func New(db *sql.DB, secureCookies bool, loc *time.Location) Deps {
	return Deps{DB: db, Auth: auth.New(db), Now: time.Now, Location: loc, SecureCookies: secureCookies, Desk: desk.FromEnv()}
}
