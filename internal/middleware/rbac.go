package middleware

import (
	"log/slog"
	"net/http"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

// RequireRBAC mirrors App\Filters\RbacFilter with the Phase-1 fix:
//   - Role 1 (Super Admin) always bypasses DB submenu checks.
//   - Fail-open if user_sub_menu has 0 rows (same rollout guard as CI4).
//   - When menuURL is specified (e.g. "manage/bsu" for parameterized AJAX routes
//     like /manage/bsu/get/:id), RBAC checks access against the parent menuURL
//     instead of failing exact-match on the parameterized request URI.
func RequireRBAC(rbacRepo repository.RBACRepository, menuURL string) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, sess := GetWebSession(c)
		if sess.RoleID == 0 {
			c.Redirect(http.StatusFound, "/login")
			c.Abort()
			return
		}

		if sess.RoleID == domain.RoleSuperAdmin {
			c.Next()
			return
		}

		cnt, err := rbacRepo.CountSubMenus(c.Request.Context())
		if err != nil {
			slog.Error("rbac submenu count failed", "error", err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		if cnt == 0 {
			slog.Warn("RequireRBAC: user_sub_menu is empty; failing open")
			c.Next()
			return
		}

		targetURI := menuURL
		if targetURI == "" {
			targetURI = c.Request.URL.Path
		}

		allowed, err := rbacRepo.HasSubmenuAccess(c.Request.Context(), sess.RoleID, targetURI)
		if err != nil {
			slog.Error("rbac submenu check failed", "error", err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		if !allowed {
			if isAJAXRequest(c) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
				return
			}
			c.Redirect(http.StatusFound, "/auth/blocked")
			c.Abort()
			return
		}

		c.Next()
	}
}
