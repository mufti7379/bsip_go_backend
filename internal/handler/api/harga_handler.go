package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
)

type HargaHandler struct {
	svc *service.HargaService
}

func NewHargaHandler(svc *service.HargaService) *HargaHandler {
	return &HargaHandler{svc: svc}
}

func (h *HargaHandler) Index(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}
	reqID, _ := strconv.ParseInt(c.Query("id_bsu"), 10, 64)

	prices, msg, err := h.svc.GetLatest(c.Request.Context(), reqID, authBsuID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrHargaValidation):
			failMobileValidation(c, msg)
		case errors.Is(err, service.ErrHargaForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": 403, "error": 403, "messages": gin.H{"error": msg}, "message": msg})
		default:
			slog.Error("api harga get failed", "bsu_id", authBsuID, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": msg})
		}
		return
	}

	// Prevent mobile HTTP clients or proxies from serving stale cached prices.
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")
	// Always marshals as JSON object "{}" (never "[]") matching Flutter Map<String, dynamic>.
	c.JSON(http.StatusOK, prices)
}

type rawCreateHargaRequest struct {
	IDBSU any            `json:"id_bsu"`
	Harga map[string]any `json:"harga"`
}

func parseFlexInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case int64:
		return x, true
	case int:
		return int64(x), true
	case string:
		s := strings.TrimSpace(x)
		n, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err == nil {
			return int64(f), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func (h *HargaHandler) Create(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}

	var raw rawCreateHargaRequest
	if err := c.ShouldBindJSON(&raw); err != nil {
		failMobileValidation(c, "Parameter id_bsu dan harga wajib disertakan.")
		return
	}
	idBSU, ok := parseFlexInt64(raw.IDBSU)
	if !ok || idBSU <= 0 || len(raw.Harga) == 0 {
		failMobileValidation(c, "Parameter id_bsu dan harga wajib disertakan.")
		return
	}
	prices := make(map[string]int, len(raw.Harga))
	for k, v := range raw.Harga {
		n, valid := parseFlexInt64(v)
		if !valid {
			failMobileValidation(c, "Nilai harga harus berupa angka tidak negatif.")
			return
		}
		prices[k] = int(n)
	}

	msg, err := h.svc.SaveToday(c.Request.Context(), idBSU, authBsuID, prices)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrHargaValidation):
			failMobileValidation(c, msg)
		case errors.Is(err, service.ErrHargaForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": 403, "error": 403, "messages": gin.H{"error": msg}, "message": msg})
		default:
			slog.Error("api harga save failed", "bsu_id", authBsuID, "items", len(prices), "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Terjadi kesalahan internal."})
		}
		return
	}

	// Flutter ApiService.uploadHarga checks strictly for HTTP 201!
	c.JSON(http.StatusCreated, gin.H{
		"status":   201,
		"messages": gin.H{"success": "Harga berhasil disimpan."},
	})
}
