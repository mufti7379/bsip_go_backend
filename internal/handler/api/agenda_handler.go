package api

import (
	"net/http"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type AgendaHandler struct {
	repo repository.MasterRepository
}

func NewAgendaHandler(repo repository.MasterRepository) *AgendaHandler {
	return &AgendaHandler{repo: repo}
}

// Index handles GET /api/agenda.
// Preserves Flutter Kegiatan.fromJson contract: start_clock & end_clock are ALWAYS non-null strings.
func (h *AgendaHandler) Index(c *gin.Context) {
	rows, err := h.repo.ListUpcomingAgenda(c.Request.Context(), time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal memuat agenda."})
		return
	}
	if rows == nil {
		rows = []domain.Agenda{}
	}
	c.JSON(http.StatusOK, rows)
}
