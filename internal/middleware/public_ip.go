package middleware

import (
	"crypto/subtle"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

const PublicAPIKeyHeader = "X-Public-Api-Key"

// PublicIPAllowlist mirrors App\Filters\PublicApiIpFilter:
// allows access if client IP is in allowedIPs OR X-Public-Api-Key matches apiKey.
// Intentionally fails open (with warning) if BOTH are unconfigured.
func PublicIPAllowlist(allowedIPs []string, apiKey string) gin.HandlerFunc {
	ipSet := make(map[string]struct{}, len(allowedIPs))
	for _, ip := range allowedIPs {
		ipSet[ip] = struct{}{}
	}

	return func(c *gin.Context) {
		if len(ipSet) == 0 && apiKey == "" {
			slog.Warn("PublicIPAllowlist: PUBLIC_API_ALLOWED_IPS and PUBLIC_API_KEY are empty; endpoint open")
			c.Next()
			return
		}

		clientIP := c.ClientIP()
		if _, ok := ipSet[clientIP]; ok {
			c.Next()
			return
		}

		sentKey := c.GetHeader(PublicAPIKeyHeader)
		if apiKey != "" && sentKey != "" &&
			len(sentKey) == len(apiKey) &&
			subtle.ConstantTimeCompare([]byte(apiKey), []byte(sentKey)) == 1 {
			c.Next()
			return
		}

		slog.Warn("PublicIPAllowlist rejected request", "ip", clientIP, "uri", c.Request.URL.RequestURI())
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "Akses ditolak."})
	}
}
