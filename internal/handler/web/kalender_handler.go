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

type KalenderHandler struct {
	repo repository.DashboardRepository
}

func NewKalenderHandler(repo repository.DashboardRepository) *KalenderHandler {
	return &KalenderHandler{repo: repo}
}

func (h *KalenderHandler) Index(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":       "admin/kalender",
		"title":      "Kalender Kegiatan",
		"can_mutate": sess.RoleID == domain.RoleSuperAdmin || sess.RoleID == domain.RoleAdmin,
	})
}

func (h *KalenderHandler) GetEvents(c *gin.Context) {
	rows, err := h.repo.ListCalendarEvents(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, []repository.CalendarEvent{})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *KalenderHandler) SaveEvent(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	isAllDay := c.PostForm("is_all_day") == "1" || strings.EqualFold(c.PostForm("is_all_day"), "true")
	startDate := strings.TrimSpace(c.PostForm("start_date"))
	endDate := strings.TrimSpace(c.PostForm("end_date"))
	if endDate == "" {
		endDate = startDate
	}
	startClock := strings.TrimSpace(c.PostForm("start_clock"))
	endClock := strings.TrimSpace(c.PostForm("end_clock"))

	if startDate > endDate {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "Tanggal mulai tidak boleh lebih besar dari tanggal selesai!"})
		return
	}
	if !isAllDay && startClock != "" && endClock != "" && startClock >= endClock {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "Jam mulai tidak boleh sama atau lebih besar dari jam selesai!"})
		return
	}

	if isAllDay || startClock == "" {
		startClock = "00:00:00"
	}
	if isAllDay || endClock == "" {
		endClock = "00:00:00"
	}

	err := h.repo.SaveCalendarEvent(c.Request.Context(), repository.CalendarEvent{
		ID:         id,
		Title:      strings.TrimSpace(c.PostForm("title")),
		Category:   strings.TrimSpace(c.PostForm("category")),
		Start:      startDate,
		End:        endDate,
		StartClock: startClock,
		EndClock:   endClock,
		AllDay:     isAllDay,
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "Terjadi kesalahan saat menyimpan data. Silakan coba lagi."})
		return
	}
	msg := "Kegiatan baru berhasil disimpan."
	if id > 0 {
		msg = "Kegiatan berhasil diperbarui."
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "message": msg})
}

func (h *KalenderHandler) DeleteEvent(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	if id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "ID tidak ditemukan."})
		return
	}
	if err := h.repo.DeleteCalendarEvent(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "Gagal menghapus kegiatan dari database."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "message": "Kegiatan telah dihapus."})
}
