package middleware

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const PublicAPIKeyHeader = "X-Public-Api-Key"

// PublicIPAllowlist mirrors App\Filters\PublicApiIpFilter:
// allows access if client IP matches allowedIPs (exact IP or CIDR) OR
// X-Public-Api-Key matches any comma-separated key in apiKey.
// Intentionally fails open (with warning) if BOTH are unconfigured.
func PublicIPAllowlist(allowedIPs []string, apiKey string) gin.HandlerFunc {
	ipSet := make(map[string]struct{}, len(allowedIPs))
	var cidrs []*net.IPNet
	for _, raw := range allowedIPs {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, ipNet, err := net.ParseCIDR(entry); err == nil && ipNet != nil {
				cidrs = append(cidrs, ipNet)
				continue
			}
		}
		ipSet[entry] = struct{}{}
	}

	var keys []string
	for _, part := range strings.Split(apiKey, ",") {
		if k := strings.TrimSpace(part); k != "" {
			keys = append(keys, k)
		}
	}

	return func(c *gin.Context) {
		if len(ipSet) == 0 && len(cidrs) == 0 && len(keys) == 0 {
			slog.Warn("PublicIPAllowlist: PUBLIC_API_ALLOWED_IPS and PUBLIC_API_KEY are empty; endpoint open")
			c.Next()
			return
		}

		clientIP := strings.TrimSpace(c.ClientIP())
		if _, ok := ipSet[clientIP]; ok {
			c.Next()
			return
		}
		if len(cidrs) > 0 {
			if parsed := net.ParseIP(clientIP); parsed != nil {
				for _, ipNet := range cidrs {
					if ipNet.Contains(parsed) {
						c.Next()
						return
					}
				}
			}
		}

		sentKey := strings.TrimSpace(c.GetHeader(PublicAPIKeyHeader))
		if sentKey != "" {
			for _, k := range keys {
				if len(sentKey) == len(k) && subtle.ConstantTimeCompare([]byte(k), []byte(sentKey)) == 1 {
					c.Next()
					return
				}
			}
		}

		slog.Warn("PublicIPAllowlist rejected request", "ip", clientIP, "uri", c.Request.URL.RequestURI())
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "Akses ditolak."})
	}
}
