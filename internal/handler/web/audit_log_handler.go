package web

import (
	"net/http"
	"strconv"
	"strings"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type AuditLogHandler struct {
	repo repository.AuditLogRepository
}

func NewAuditLogHandler(repo repository.AuditLogRepository) *AuditLogHandler {
	return &AuditLogHandler{repo: repo}
}

func (h *AuditLogHandler) ensureSuperAdmin(c *gin.Context) bool {
	_, sess := middleware.GetWebSession(c)
	if sess == nil || sess.RoleID != domain.RoleSuperAdmin {
		if strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") {
			c.JSON(http.StatusForbidden, gin.H{"error": "Hanya Super Admin (Role 1) yang dapat mengakses log perubahan data."})
			return false
		}
		c.Redirect(http.StatusFound, "/forbidden")
		return false
	}
	return true
}

func (h *AuditLogHandler) Index(c *gin.Context) {
	if !h.ensureSuperAdmin(c) {
		return
	}
	modules := []string{
		"Master BSU",
		"Penyetoran Sampah",
		"Banner Mobile",
		"Koorlap",
		"Pengurus Pusat",
		"Lapak",
		"Peta Lokasi BSU",
		"Kalender Kegiatan",
		"Import Excel",
		"Role & Hak Akses",
		"User Sistem",
		"Profil & Akun",
		"Mobile BSU",
	}
	actions := []string{
		"CREATE",
		"UPDATE",
		"DELETE",
		"ACTIVATE",
		"DEACTIVATE",
		"BULK_ACTIVATE",
		"BULK_DEACTIVATE",
		"IMPORT",
		"ACCESS",
		"RESET",
		"REVOKE",
	}
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":    "admin/audit_logs",
		"title":   "Log Perubahan Data",
		"modules": modules,
		"actions": actions,
	})
}

func (h *AuditLogHandler) Data(c *gin.Context) {
	if !h.ensureSuperAdmin(c) {
		return
	}
	draw, _ := strconv.Atoi(c.DefaultQuery("draw", "1"))
	start, _ := strconv.Atoi(c.DefaultQuery("start", "0"))
	length := 25
	if raw := c.Query("length"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			length = v
		}
	}

	f := domain.AuditLogFilter{
		MinDate:   parseDateParam(c.Query("min_date")),
		MaxDate:   parseDateParam(c.Query("max_date")),
		Module:    strings.TrimSpace(c.Query("module")),
		Action:    strings.TrimSpace(c.Query("action")),
		ActorType: strings.TrimSpace(c.Query("actor_type")),
		Search:    strings.TrimSpace(c.Query("search[value]")),
		Start:     start,
		Length:    length,
	}

	total, filtered, rows, summary, err := h.repo.QueryDataTablePage(c.Request.Context(), f)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat log perubahan data."})
		return
	}
	if rows == nil {
		rows = []domain.AuditLog{}
	}
	c.JSON(http.StatusOK, gin.H{
		"draw":            draw,
		"recordsTotal":    total,
		"recordsFiltered": filtered,
		"data":            rows,
		"summary":         summary,
	})
}
