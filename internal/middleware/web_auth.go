package middleware

import (
	"net/http"
	"strings"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/session"

	"github.com/gin-gonic/gin"
)

const (
	WebSessionIDCtxKey    = "web_session_id"
	WebSessionDataCtxKey  = "web_session_data"
	WebSessMgrCtxKey      = "web_session_mgr"
	WebPrevFlashErrCtxKey = "web_prev_flash_err"
	WebPrevFlashMsgCtxKey = "web_prev_flash_msg"
)

// RequireWebAuth mirrors App\Filters\AuthFilter:
// checks logged-in email, stable device_uid presence, login_sessions revocation,
// and allowed role_id list. Always sets no-store cache headers on protected responses.
func RequireWebAuth(sessMgr *session.Manager, loginSessions repository.LoginSessionRepository, allowedRoles ...int) gin.HandlerFunc {
	roleSet := make(map[int]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		roleSet[r] = struct{}{}
	}

	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private")
		c.Header("Pragma", "no-cache")

		sid, data := sessMgr.Load(c)
		if data.Email == "" {
			denyWebAuth(c, sessMgr, sid, "Silakan login terlebih dahulu.")
			return
		}

		if data.DeviceUID == "" {
			forceLogout(c, sessMgr, sid, "Sesi Anda perlu diperbarui. Silakan login ulang.")
			return
		}

		if loginSessions.IsRevoked(c.Request.Context(), data.DeviceUID) {
			forceLogout(c, sessMgr, sid, "Sesi ini sudah di-logout dari perangkat lain.")
			return
		}

		if len(roleSet) > 0 {
			if _, ok := roleSet[data.RoleID]; !ok {
				if isAJAXRequest(c) {
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
					return
				}
				data.FlashError = "Akses ditolak. Anda tidak memiliki izin untuk halaman ini."
				_, _ = sessMgr.Save(c, sid, data)
				c.Redirect(http.StatusFound, "/forbidden")
				c.Abort()
				return
			}
		}

		c.Set(WebSessionIDCtxKey, sid)
		c.Set(WebSessionDataCtxKey, data)
		c.Set(WebSessMgrCtxKey, sessMgr)
		c.Set(WebPrevFlashErrCtxKey, data.FlashError)
		c.Set(WebPrevFlashMsgCtxKey, data.FlashMessage)
		c.Set("enduser.id", data.Email)
		c.Next()
	}
}

func GetWebSessionManager(c *gin.Context) *session.Manager {
	if v, ok := c.Get(WebSessMgrCtxKey); ok {
		if m, ok := v.(*session.Manager); ok {
			return m
		}
	}
	return nil
}

func GetWebSession(c *gin.Context) (string, *domain.WebSessionData) {
	sid, _ := c.Get(WebSessionIDCtxKey)
	data, _ := c.Get(WebSessionDataCtxKey)
	s, _ := sid.(string)
	d, _ := data.(*domain.WebSessionData)
	if d == nil {
		d = &domain.WebSessionData{}
	}
	return s, d
}

func forceLogout(c *gin.Context, sessMgr *session.Manager, sid, msg string) {
	fresh := &domain.WebSessionData{FlashError: msg}
	_, _ = sessMgr.Regenerate(c, sid, fresh)
	if isAJAXRequest(c) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": msg})
		return
	}
	c.Redirect(http.StatusFound, "/login")
	c.Abort()
}

func denyWebAuth(c *gin.Context, sessMgr *session.Manager, sid, msg string) {
	if isAJAXRequest(c) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": msg})
		return
	}
	fresh := &domain.WebSessionData{FlashError: msg}
	_, _ = sessMgr.Save(c, sid, fresh)
	c.Redirect(http.StatusFound, "/login")
	c.Abort()
}

func isAJAXRequest(c *gin.Context) bool {
	return strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest")
}
