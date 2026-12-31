package views

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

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
