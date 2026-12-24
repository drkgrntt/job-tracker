package middleware

import (
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

// RateLimit allows max requests per window per client, then answers 429. Counts
// are in memory only; a restart clears them.
func RateLimit(max int, window time.Duration, now func() time.Time) fiber.Handler {
	l := &windowLimiter{max: max, window: window, hits: map[string]*hitWindow{}}
	return func(c *fiber.Ctx) error {
		if !l.allow(clientKey(c), now()) {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many tries. Wait a few minutes and try again.")
		}
		return c.Next()
	}
}

type hitWindow struct {
	start time.Time
	count int
}

type windowLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hitWindow
	swept  time.Time
}

func (l *windowLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Drop expired windows so the map can't grow without bound. At most once a
	// minute, so a crowd of addresses can't make every request scan it.
	if len(l.hits) > 10000 && now.Sub(l.swept) >= time.Minute {
		l.swept = now
		for k, h := range l.hits {
			if now.Sub(h.start) >= l.window {
				delete(l.hits, k)
			}
		}
	}

	h := l.hits[key]
	if h == nil || now.Sub(h.start) >= l.window {
		l.hits[key] = &hitWindow{start: now, count: 1}
		return true
	}
	h.count++
	return h.count <= l.max
}

// refund takes back one hit counted by allow.
func (l *windowLimiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h := l.hits[key]; h != nil && h.count > 0 {
		h.count--
	}
}

// Budget caps failures per key, for guessing spread across many addresses. Use
// one key per account to protect that account, and a single fixed key as a
// backstop across all accounts.
type Budget struct {
	l   windowLimiter
	now func() time.Time
}

func NewBudget(max int, window time.Duration, now func() time.Time) *Budget {
	return &Budget{l: windowLimiter{max: max, window: window, hits: map[string]*hitWindow{}}, now: now}
}

// Take counts an attempt before it is made, so a burst can't slip past the cap.
// It reports false when none are left for that key.
func (b *Budget) Take(key string) bool { return b.l.allow(key, b.now()) }

// Refund returns an attempt that turned out to be good.
func (b *Budget) Refund(key string) { b.l.refund(key) }

// AccountKey is the budget key for a login email: case and outer spaces don't
// matter, and a huge value can't be used to fill memory.
func AccountKey(email string) string {
	k := strings.ToLower(strings.TrimSpace(email))
	if len(k) > 254 {
		k = k[:254]
	}
	return "acct:" + k
}

// clientKey identifies the visitor for rate limiting. Production traffic arrives
// through the Cloudflare tunnel, which sets CF-Connecting-IP and overwrites any
// value the visitor sent; the server only listens on loopback, so nothing else
// can reach it. X-Real-IP (set by nginx) is the fallback for local runs and
// for any host still behind nginx. The socket address alone would always be the
// proxy's.
func clientKey(c *fiber.Ctx) string {
	ip := ""
	if a, err := netip.ParseAddr(strings.TrimSpace(c.Get("CF-Connecting-IP"))); err == nil {
		ip = a.String()
	}
	if ip == "" {
		ip = strings.TrimSpace(c.Get("X-Real-IP"))
	}
	if ip == "" {
		ip = c.IP()
	}
	// One IPv6 customer holds a whole /64, so count the block, not the address.
	if a, err := netip.ParseAddr(ip); err == nil && a.Is6() && !a.Is4In6() {
		if block, err := a.WithZone("").Prefix(64); err == nil {
			return block.String()
		}
	}
	return ip
}
