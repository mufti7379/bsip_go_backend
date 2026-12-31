package api

import (
	"errors"
	"net/http"
	"strconv"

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
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": msg})
		}
		return
	}

	// Always marshals as JSON object "{}" (never "[]") matching Flutter Map<String, dynamic>.
	c.JSON(http.StatusOK, prices)
}

type createHargaRequest struct {
	IDBSU int64          `json:"id_bsu"`
	Harga map[string]int `json:"harga"`
}

func (h *HargaHandler) Create(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}

	var req createHargaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		failMobileValidation(c, "Parameter id_bsu dan harga wajib disertakan.")
		return
	}

	msg, err := h.svc.SaveToday(c.Request.Context(), req.IDBSU, authBsuID, req.Harga)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrHargaValidation):
			failMobileValidation(c, msg)
		case errors.Is(err, service.ErrHargaForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": 403, "error": 403, "messages": gin.H{"error": msg}, "message": msg})
		default:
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
