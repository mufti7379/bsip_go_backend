package api

import (
	"net/http"
	"strconv"
	"strings"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type LapakHandler struct {
	repo repository.MasterRepository
}

func NewLapakHandler(repo repository.MasterRepository) *LapakHandler {
	return &LapakHandler{repo: repo}
}

// Index handles GET /api/lapak and GET /api/lapak?id_user=X.
// Phase-1 security fix: when id_user is supplied, it MUST equal authBsuID (prevents IDOR).
func (h *LapakHandler) Index(c *gin.Context) {
	idUserRaw := strings.TrimSpace(c.Query("id_user"))
	if idUserRaw == "" {
		rows, err := h.repo.ListLapak(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal memuat data lapak."})
			return
		}
		out := make([]domain.MobileLapakItem, 0, len(rows))
		for _, r := range rows {
			out = append(out, domain.MobileLapakItem{
				ID:        r.ID,
				Nama:      r.NamaLapak,
				Alamat:    nonEmptyOrDash(r.AlamatLapak),
				Kecamatan: nonEmptyOrDash(r.Domisili),
				Tipe:      nonEmptyOrDash(r.TipeLapak),
			})
		}
		c.JSON(http.StatusOK, out)
		return
	}

	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}
	reqID, err := strconv.ParseInt(idUserRaw, 10, 64)
	if err != nil || reqID != authBsuID {
		c.JSON(http.StatusForbidden, gin.H{
			"status":   403,
			"error":    403,
			"messages": gin.H{"error": "id_user tidak sesuai dengan akun yang sedang login."},
			"message":  "id_user tidak sesuai dengan akun yang sedang login.",
		})
		return
	}

	found, rows, err := h.repo.ListLapakByBSU(c.Request.Context(), authBsuID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal memuat data lapak."})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": "BSU tidak ditemukan."})
		return
	}

	out := make([]domain.MobileLapakItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.MobileLapakItem{
			ID:     r.ID,
			Nama:   r.NamaLapak,
			Alamat: nonEmptyOrDash(r.AlamatLapak),
			Tipe:   nonEmptyOrDash(r.TipeLapak),
		})
	}
	c.JSON(http.StatusOK, out)
}

func nonEmptyOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
