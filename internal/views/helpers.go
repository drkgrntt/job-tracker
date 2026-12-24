package views

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"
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

func itoa(n int) string { return strconv.Itoa(n) }
