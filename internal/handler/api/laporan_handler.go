package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/pdf"
	"bsip-backend/internal/service"
	"bsip-backend/internal/storage"

	"github.com/gin-gonic/gin"
)

type LaporanHandler struct {
	svc *service.LaporanService
}

func NewLaporanHandler(svc *service.LaporanService) *LaporanHandler {
	return &LaporanHandler{svc: svc}
}

func (h *LaporanHandler) Create(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}

	rawJSON := c.PostForm("data_laporan")

	var photoBytes []byte
	if fh, err := c.FormFile("bukti_foto"); err == nil && fh != nil {
		f, err := fh.Open()
		if err == nil {
			photoBytes, _ = io.ReadAll(io.LimitReader(f, storage.MaxBuktiFotoBytes+1))
			_ = f.Close()
		}
	}

	_, msg, err := h.svc.Create(c.Request.Context(), authBsuID, rawJSON, photoBytes)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrLaporanValidation):
			failMobileValidation(c, msg)
		case errors.Is(err, service.ErrLaporanForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": 403, "error": 403, "messages": gin.H{"error": msg}, "message": msg})
		case errors.Is(err, service.ErrLaporanNotFound):
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "error": 404, "messages": gin.H{"error": msg}, "message": msg})
		case errors.Is(err, service.ErrLaporanUnprocessable):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"status": 422, "error": 422, "messages": gin.H{"error": msg}, "message": msg})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Terjadi kesalahan internal. Silakan coba lagi."})
		}
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"status":   201,
		"error":    nil,
		"messages": gin.H{"success": "Data laporan berhasil disimpan."},
	})
}

func (h *LaporanHandler) Index(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}
	reqID, _ := strconv.ParseInt(c.Query("id_user"), 10, 64)

	rows, msg, err := h.svc.ListForBSU(c.Request.Context(), reqID, authBsuID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrLaporanValidation):
			failMobileValidation(c, msg)
		case errors.Is(err, service.ErrLaporanForbidden):
			c.JSON(http.StatusForbidden, gin.H{"status": 403, "error": 403, "messages": gin.H{"error": msg}, "message": msg})
		case errors.Is(err, service.ErrLaporanNotFound):
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "error": 404, "messages": gin.H{"error": msg}, "message": msg})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": msg})
		}
		return
	}

	c.JSON(http.StatusOK, rows)
}

func (h *LaporanHandler) Show(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)

	_, detail, err := h.svc.BuildDetail(c.Request.Context(), id, authBsuID)
	if err != nil {
		if errors.Is(err, service.ErrLaporanNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": "Detail transaksi penimbangan tidak ditemukan."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal memuat detail laporan."})
		return
	}
	c.JSON(http.StatusOK, detail)
}

func (h *LaporanHandler) PDF(c *gin.Context) {
	authBsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)

	header, detail, err := h.svc.BuildDetail(c.Request.Context(), id, authBsuID)
	if err != nil {
		if errors.Is(err, service.ErrLaporanNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": "Data laporan tidak ditemukan."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal membuat PDF laporan."})
		return
	}

	pdfBytes, err := pdf.RenderMobileLaporanPDF(header, detail)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal merender PDF."})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf(`inline; filename="laporan_%d.pdf"`, id))
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}
