package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/pdf"
	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
)

type PenyetoranCorrectionHandler struct {
	svc *service.PenyetoranCorrectionService
}

func NewPenyetoranCorrectionHandler(svc *service.PenyetoranCorrectionService) *PenyetoranCorrectionHandler {
	return &PenyetoranCorrectionHandler{svc: svc}
}

func requireAJAX(c *gin.Context) bool {
	if !strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Akses langsung tidak diperbolehkan."})
		return false
	}
	return true
}

func (h *PenyetoranCorrectionHandler) DetailAjax(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	det, buktiURL, err := h.svc.GetDetail(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrCorrectionNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Data penimbangan tidak ditemukan."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Terjadi kesalahan internal saat memuat detail penyetoran."})
		return
	}

	canSeeFinance := true
	if _, sess := middleware.GetWebSession(c); sess != nil && sess.RoleID == domain.RoleUser {
		canSeeFinance = false
	}

	induk := det.Induk
	detail := det.Detail
	if !canSeeFinance {
		if induk != nil {
			cp := *induk
			cp.TotalTabunganAll = 0
			induk = &cp
		}
		masked := make([]domain.PenimbanganDetailItem, len(detail))
		for i, item := range detail {
			item.HargaSaatIni = 0
			item.SubtotalHarga = 0
			masked[i] = item
		}
		detail = masked
	}

	c.JSON(http.StatusOK, gin.H{
		"status":          "success",
		"can_see_finance": canSeeFinance,
		"induk":           induk,
		"bukti_foto_url":  buktiURL,
		"detail":          detail,
	})
}

// BuktiPDF renders the official A4 portrait Bukti Penyetoran PDF inline (for modal iframe preview)
// or as an attachment (?download=1), matching the exact format of all other PDF reports.
func (h *PenyetoranCorrectionHandler) BuktiPDF(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Data penimbangan tidak ditemukan."})
		return
	}
	det, _, err := h.svc.GetDetail(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrCorrectionNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Data penimbangan tidak ditemukan."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat data bukti penyetoran."})
		return
	}

	canSeeFinance := true
	if _, sess := middleware.GetWebSession(c); sess != nil && sess.RoleID == domain.RoleUser {
		canSeeFinance = false
	}

	var photoBytes []byte
	if det.Induk != nil && det.Induk.BuktiFoto != nil && strings.TrimSpace(*det.Induk.BuktiFoto) != "" {
		photoBytes = h.svc.ReadBuktiImage(c.Request.Context(), *det.Induk.BuktiFoto)
	}

	built, err := pdf.RenderBuktiPenyetoranPDF(det.Induk, det.Detail, canSeeFinance, photoBytes)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal merender PDF bukti penyetoran."})
		return
	}

	disp := "inline"
	if c.Query("download") == "1" {
		disp = "attachment"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, built.Filename))
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/pdf", built.Bytes)
}

func (h *PenyetoranCorrectionHandler) LapakByBSU(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	idBsu, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	rows, _ := h.svc.LapakByBSU(c.Request.Context(), idBsu)
	c.JSON(http.StatusOK, rows)
}

func (h *PenyetoranCorrectionHandler) UpdatePenyetoran(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tgl := c.PostForm("tgl_penimbangan")
	lapakSetor, _ := strconv.ParseInt(c.PostForm("lapak_setor"), 10, 64)

	msg, err := h.svc.UpdateHeader(c.Request.Context(), id, tgl, lapakSetor)
	writeCorrectionResp(c, msg, err)
}

func (h *PenyetoranCorrectionHandler) UpdateDetailPenyetoran(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	berat, _ := strconv.ParseFloat(c.PostForm("berat"), 64)
	harga, _ := strconv.ParseFloat(c.PostForm("harga_saat_ini"), 64)

	msg, err := h.svc.UpdateDetail(c.Request.Context(), id, berat, harga)
	writeCorrectionResp(c, msg, err)
}

func (h *PenyetoranCorrectionHandler) AddDetailPenyetoran(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	idPen, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	idProduk, _ := strconv.ParseInt(c.PostForm("id_produk"), 10, 64)
	berat, _ := strconv.ParseFloat(c.PostForm("berat"), 64)
	harga, _ := strconv.ParseFloat(c.PostForm("harga_saat_ini"), 64)

	msg, err := h.svc.AddDetail(c.Request.Context(), idPen, idProduk, berat, harga)
	writeCorrectionResp(c, msg, err)
}

func (h *PenyetoranCorrectionHandler) DeleteDetailPenyetoran(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	msg, err := h.svc.DeleteDetail(c.Request.Context(), id)
	writeCorrectionResp(c, msg, err)
}

func (h *PenyetoranCorrectionHandler) DeletePenyetoran(c *gin.Context) {
	if !requireAJAX(c) {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	msg, err := h.svc.DeletePenyetoran(c.Request.Context(), id)
	writeCorrectionResp(c, msg, err)
}

func writeCorrectionResp(c *gin.Context, msg string, err error) {
	if err != nil {
		switch {
		case errors.Is(err, service.ErrCorrectionNotFound):
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": msg})
		case errors.Is(err, service.ErrCorrectionUnprocessable):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"status": "error", "message": msg})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": msg})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": msg})
}
