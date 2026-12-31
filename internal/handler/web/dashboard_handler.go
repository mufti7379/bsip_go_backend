package web

import (
	"net/http"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type DashboardHandler struct {
	svc  *service.DashboardService
	rbac repository.RBACRepository
	tpl  *webtpl.Renderer
}

func NewDashboardHandler(svc *service.DashboardService, rbac repository.RBACRepository, tpl *webtpl.Renderer) *DashboardHandler {
	return &DashboardHandler{svc: svc, rbac: rbac, tpl: tpl}
}

func (h *DashboardHandler) Index(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	payload, err := h.svc.GetDashboard(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat dashboard."})
		return
	}
	var sidebar any
	if h.rbac != nil {
		sidebar, _ = h.rbac.GetSidebarTree(c.Request.Context(), sess.RoleID)
	}
	data := gin.H{
		"view":        "admin/dashboard",
		"title":       "Dashboard",
		"counts":      payload.Counts,
		"total_berat": payload.TotalBerat,
		"akt":         payload.Akt,
		"bulanan":     payload.Bulanan,
		"banding":     payload.Banding,
		"aktivitas":   payload.Aktivitas,
		"sidebar":     sidebar,
		"user_email":  sess.Email,
		"user_name":   sess.NamaLengkap,
		"role_id":     sess.RoleID,
	}
	if h.tpl != nil && h.tpl.WantsHTML(c) {
		h.tpl.Render(c, http.StatusOK, "dashboard.html", data)
		return
	}
	c.JSON(http.StatusOK, data)
}
