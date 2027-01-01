package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// SecurityHeaders applies baseline HTTP hardening headers to all web & API responses.
// Uses X-Frame-Options: SAMEORIGIN (not DENY) so same-origin PDF preview iframes keep working.
// Strict-Transport-Security is emitted only over HTTPS (direct TLS or X-Forwarded-Proto: https).
func SecurityHeaders(forceHSTS bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "geolocation=(self), microphone=(), camera=()")

		isHTTPS := forceHSTS || c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
		if isHTTPS {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}
