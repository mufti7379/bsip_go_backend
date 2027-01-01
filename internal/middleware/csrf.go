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
	csrfCookieTTL  = 7200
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

		isStatic := strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/uploads/")

		// Collect all valid etos_csrf_cookie values sent by the browser (guards against
		// legacy duplicate cookies across paths/domains).
		validCookies := make([]string, 0, 2)
		for _, ck := range c.Request.Cookies() {
			if ck.Name == CSRFCookieName && len(ck.Value) >= 32 {
				validCookies = append(validCookies, ck.Value)
			}
		}

		token := ""
		needSetCookie := false
		if len(validCookies) > 0 {
			token = validCookies[0]
			// Sliding TTL renewal on active non-static safe requests keeps the same token
			// alive throughout the session and ensures HttpOnly=false so JS double-submit
			// helpers can read the live cookie.
			if !isStatic && (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
				needSetCookie = true
			}
		} else {
			token = generateCSRFToken()
			needSetCookie = true
		}

		if needSetCookie {
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie(CSRFCookieName, token, csrfCookieTTL, "/", "", cookieSecure, false)
		}
		c.Set(CSRFTokCtxKey, token)

		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		matchAnyCookie := func(cand string) (string, bool) {
			cand = strings.TrimSpace(cand)
			if cand == "" {
				return "", false
			}
			for _, ckVal := range validCookies {
				if len(cand) == len(ckVal) && subtle.ConstantTimeCompare([]byte(ckVal), []byte(cand)) == 1 {
					return ckVal, true
				}
			}
			return "", false
		}

		matched := false
		if len(validCookies) > 0 {
			if hit, ok := matchAnyCookie(c.GetHeader(CSRFHeaderName)); ok {
				matched = true
				token = hit
				c.Set(CSRFTokCtxKey, token)
			} else if hit, ok := matchAnyCookie(c.PostForm(CSRFFormField)); ok {
				matched = true
				token = hit
				c.Set(CSRFTokCtxKey, token)
			}
		}

		if !matched {
			if strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") ||
				strings.Contains(c.GetHeader("Accept"), "application/json") {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"status":    "error",
					"message":   "CSRF token tidak valid.",
					"csrf_hash": token,
				})
				return
			}
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		// Sliding TTL renewal on valid state-changing requests as well.
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(CSRFCookieName, token, csrfCookieTTL, "/", "", cookieSecure, false)

		c.Next()
	}
}

func generateCSRFToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
