package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/httpx"
)

// SameOrigin rejects writes that don't come from the app's own pages.
func SameOrigin(baseURL string) (fiber.Handler, error) {
	return httpx.SameOrigin(baseURL, func(path string) bool {
		// MCP and upload links carry their own credential, never a cookie. MCP
		// checks Origin itself.
		return path == MCPPath || strings.HasPrefix(path, UploadPrefix)
	})
}
