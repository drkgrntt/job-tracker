// Package deps is what controllers are handed.
package deps

import (
	"database/sql"
	"github.com/drkgrntt/appkit/account"
	"github.com/drkgrntt/appkit/mail"
	"time"

	"job-tracker/internal/auth"
	"job-tracker/internal/desk"
)

// Deps is shared by every controller. Use Now instead of time.Now so tests can
// control the clock.
type Deps struct {
	DB            *sql.DB
	Auth          *auth.Service
	Now           func() time.Time
	Location      *time.Location // configured zone; web requests prefer the browser's (see controllers)
	SecureCookies bool
	// AccessFormURL is where "Request access" posts. Empty turns the feature off.
	AccessFormURL string
	// TurnstileSiteKey is the public key of the human check on that form. "" leaves
	// the check off, which the forms service refuses if it requires one.
	TurnstileSiteKey string
	Desk             *desk.Link // nil hides the Feedback link
	// Tasks sends account email after the response has gone.
	Tasks   *account.Tasks
	Mail    mail.Sender // nil when email is off
	BaseURL string      // for links in email
}

// New wires the standard dependencies with the real clock.
func New(db *sql.DB, secureCookies bool, loc *time.Location) Deps {
	return Deps{DB: db, Tasks: account.NewTasks(), Mail: mail.FromEnv(), Auth: auth.New(db), Now: time.Now, Location: loc, SecureCookies: secureCookies, Desk: desk.FromEnv()}
}
