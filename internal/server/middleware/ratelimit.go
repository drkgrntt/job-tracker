package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/httpx"
)

// Budget caps failed attempts per (client, account) and per account.
type Budget = httpx.Budget

// RateLimit allows max requests per window per client, then answers 429.
func RateLimit(max int, window time.Duration, now func() time.Time) fiber.Handler {
	return httpx.RateLimit(max, window, now)
}

// NewBudget makes a budget of perPair failures per client and account, and
// perKey per account across all clients.
func NewBudget(perPair, perKey int, window time.Duration, now func() time.Time) *Budget {
	return httpx.NewBudget(perPair, perKey, window, now)
}

// ClientKey identifies the visitor for rate limiting. It trusts the proxy
// headers, so the server must only be reachable through the tunnel or nginx.
func ClientKey(c *fiber.Ctx) string { return httpx.ClientKey(c) }

// AccountKey is the budget key for a login email: case and outer spaces don't
// matter, and a huge value can't be used to fill memory.
func AccountKey(email string) string {
	k := strings.ToLower(strings.TrimSpace(email))
	if len(k) > 254 {
		k = k[:254]
	}
	return "acct:" + k
}
