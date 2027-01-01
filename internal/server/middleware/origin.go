package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/httpx"
	"github.com/drkgrntt/appkit/oauth"
)

// SameOrigin rejects writes that don't come from the app's own pages.
func SameOrigin(baseURL string) (fiber.Handler, error) {
	return httpx.SameOrigin(baseURL, func(path string) bool {
		// MCP and upload links carry their own credential, never a cookie. MCP
		// checks Origin itself.
		// A connector's server registers and gets tokens with no cookie either.
		return path == MCPPath || strings.HasPrefix(path, UploadPrefix) || oauth.CookieFree(path)
	})
}
