package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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
	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"induk":          det.Induk,
		"bukti_foto_url": buktiURL,
		"detail":         det.Detail,
	})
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
