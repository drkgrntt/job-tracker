package views

import (
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"job-tracker/internal/applications"
	"job-tracker/internal/documents"
)

func path(kind string, id uuid.UUID) string { return "/" + kind + "/" + id.String() }

func link(kind string, id uuid.UUID) templ.SafeURL { return templ.SafeURL(path(kind, id)) }

func title(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// isWeb is true for http(s) links, the only kind shown as a link.
func isWeb(url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

// searchParam is the search to keep when the page is filtered: blank for the active one.
func searchParam(p ApplicationsPage) string {
	if p.Search.Active {
		return ""
	}
	return p.Search.ID.String()
}

func statusHref(p ApplicationsPage, status string) string {
	href := "/?status=" + status
	if s := searchParam(p); s != "" {
		href += "&search=" + s
	}
	return href
}

// appliedOnAttrs hands today to app.js on the new form only, so a saved
// record's date is never filled in.
func appliedOnAttrs(creating bool, today string) templ.Attributes {
	if !creating {
		return templ.Attributes{}
	}
	return templ.Attributes{"data-today": today}
}

func draftDocument(draft *documents.Input) documents.Input {
	if draft != nil {
		return *draft
	}
	return documents.Input{Kind: documents.CoverLetter}
}

func itoa(n int) string { return strconv.Itoa(n) }

// closed is true for the statuses that end an application.
func closed(status string) bool { return status == "rejected" || status == "withdrawn" }

// stageClass dims an empty status, sets the closed ones apart and marks where
// the open path ends.
func stageClass(status string, count int) string {
	var c []string
	if count == 0 {
		c = append(c, "stage-empty")
	}
	if closed(status) {
		c = append(c, "path-closed")
	}
	if status == "offer" {
		c = append(c, "path-end")
	}
	return strings.Join(c, " ")
}

// searchSummary adds up the status counts of the search being shown.
func searchSummary(counts map[string]int) string {
	var all, open int
	for status, n := range counts {
		all += n
		if !closed(status) {
			open += n
		}
	}
	return plural(all, "application") + ", " + itoa(open) + " open"
}

func plural(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return itoa(n) + " " + word
}

// late is true for a follow-up date that has passed and still matters.
func late(p ApplicationsPage, a applications.Application) bool {
	return p.Search.Active && !closed(a.Status) && !a.FollowUpOn.IsZero() && a.FollowUpOn.Before(p.Today)
}

func expired(t *time.Time, now time.Time) bool { return t != nil && !now.Before(*t) }
