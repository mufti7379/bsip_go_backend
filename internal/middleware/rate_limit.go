package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/cache"

	"github.com/gin-gonic/gin"
)

// IPRateLimit enforces a fixed-window per-client-IP request cap backed by cache.Store
// (Redis in production, in-memory store in tests/dev).
func IPRateLimit(store cache.Store, prefix string, maxRequests int, window time.Duration) gin.HandlerFunc {
	if store == nil || maxRequests <= 0 || window <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	windowSec := int64(window.Seconds())
	if windowSec <= 0 {
		windowSec = 60
	}

	return func(c *gin.Context) {
		ip := strings.TrimSpace(c.ClientIP())
		if ip == "" {
			ip = "unknown"
		}
		bucket := time.Now().Unix() / windowSec
		sum := sha256.Sum256([]byte(ip))
		key := fmt.Sprintf("rl:%s:%s:%d", prefix, hex.EncodeToString(sum[:8]), bucket)

		count := 0
		if raw, ok, err := store.Get(c.Request.Context(), key); err == nil && ok {
			count, _ = strconv.Atoi(raw)
		}
		count++
		_ = store.Set(c.Request.Context(), key, strconv.Itoa(count), window+5*time.Second)

		if count > maxRequests {
			c.Header("Retry-After", strconv.FormatInt(windowSec, 10))
			if strings.HasPrefix(c.Request.URL.Path, "/api/") ||
				isAJAXRequest(c) ||
				strings.Contains(c.GetHeader("Accept"), "application/json") {
				c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
					"status":  http.StatusTooManyRequests,
					"error":   "Too Many Requests",
					"message": "Terlalu banyak permintaan dari alamat IP Anda. Silakan coba lagi beberapa saat.",
				})
				return
			}
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "Terlalu banyak permintaan. Silakan coba lagi dalam beberapa saat.",
			})
			return
		}
		c.Next()
	}
}
