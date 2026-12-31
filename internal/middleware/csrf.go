package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	CSRFCookieName = "etos_csrf_cookie"
	CSRFFormField  = "etos_csrf_token"
	CSRFHeaderName = "X-CSRF-TOKEN"
	CSRFTokCtxKey  = "csrf_token"
)

// CSRF implements double-submit cookie protection for non-GET web requests,
// automatically exempting /api/* routes (matching CI4 Config\Filters).
func CSRF(cookieSecure bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || path == "/api" {
			c.Next()
			return
		}

		token, err := c.Cookie(CSRFCookieName)
		if err != nil || len(token) < 32 {
			token = generateCSRFToken()
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie(CSRFCookieName, token, 7200, "/", "", cookieSecure, false)
		}
		c.Set(CSRFTokCtxKey, token)

		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		submitted := c.GetHeader(CSRFHeaderName)
		if submitted == "" {
			submitted = c.PostForm(CSRFFormField)
		}

		if submitted == "" || len(submitted) != len(token) ||
			subtle.ConstantTimeCompare([]byte(token), []byte(submitted)) != 1 {
			if strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") ||
				strings.Contains(c.GetHeader("Accept"), "application/json") {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"status":  "error",
					"message": "CSRF token tidak valid.",
				})
				return
			}
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		c.Next()
	}
}

func generateCSRFToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
