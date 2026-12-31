package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/storage"

	"github.com/gin-gonic/gin"
)

var safeFilenameRe = regexp.MustCompile(`[^A-Za-z0-9_.\-]`)

type PDFExportHandler struct {
	svc     *service.PDFExportService
	storage storage.Service
}

func NewPDFExportHandler(svc *service.PDFExportService, store storage.Service) *PDFExportHandler {
	return &PDFExportHandler{svc: svc, storage: store}
}

func (h *PDFExportHandler) QueueExport(reportType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, sess := middleware.GetWebSession(c)
		f := repository.ReportFilter{
			MinDate:   c.PostForm("min_date"),
			MaxDate:   c.PostForm("max_date"),
			IDBSU:     c.PostForm("id_bsu"),
			Kecamatan: c.PostForm("kecamatan"),
			Kelurahan: c.PostForm("kelurahan"),
			RW:        c.PostForm("rw"),
			Status:    c.PostForm("status"),
		}

		jobID, msg, err := h.svc.QueueExport(c.Request.Context(), reportType, sess.RoleID, sess.Email, f)
		if err != nil {
			switch {
			case errors.Is(err, service.ErrExportUnknownType):
				c.JSON(http.StatusNotFound, gin.H{"error": msg})
			case errors.Is(err, service.ErrExportForbidden):
				c.JSON(http.StatusForbidden, gin.H{"error": msg})
			case errors.Is(err, service.ErrExportUnprocessable):
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": msg})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": msg})
			}
			return
		}
		c.JSON(http.StatusOK, gin.H{"job_id": jobID})
	}
}

func (h *PDFExportHandler) Status(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	jobID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	job, err := h.svc.GetJobForRole(c.Request.Context(), jobID, sess.RoleID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Job tidak ditemukan."})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":        job.Status,
		"error_message": job.ErrorMessage,
	})
}

func (h *PDFExportHandler) Download(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	jobID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	job, err := h.svc.GetJobForRole(c.Request.Context(), jobID, sess.RoleID)
	if err != nil || job.Status != "done" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	if h.storage == nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	key := fmt.Sprintf("pdf_exports/%d.pdf", job.ID)
	raw, err := h.storage.DownloadObject(c.Request.Context(), key)
	if err != nil {
		if h.storage.IsCloudConfigured() {
			if url, uErr := h.storage.GetSignedURL(c.Request.Context(), key); uErr == nil {
				c.Redirect(http.StatusFound, url)
				return
			}
		}
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	name := "laporan.pdf"
	if job.ResultFilename != nil && *job.ResultFilename != "" {
		name = safeFilenameRe.ReplaceAllString(*job.ResultFilename, "_")
	}
	disp := "inline"
	if c.Query("download") == "1" {
		disp = "attachment"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, name))
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, "application/pdf", raw)
}
