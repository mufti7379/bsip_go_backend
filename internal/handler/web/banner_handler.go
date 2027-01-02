package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type BannerHandler struct {
	repo    repository.MasterRepository
	sessMgr *session.Manager
	storage storage.Service
}

func NewBannerHandler(repo repository.MasterRepository, sessMgr *session.Manager, store storage.Service) *BannerHandler {
	return &BannerHandler{repo: repo, sessMgr: sessMgr, storage: store}
}

func (h *BannerHandler) Index(c *gin.Context) {
	rows, _ := h.repo.ListBanners(c.Request.Context(), false)
	if h.storage != nil {
		for i := range rows {
			rows[i].GambarURL = h.storage.ResolveImageURL(c.Request.Context(), "banner", rows[i].Gambar)
		}
	}
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/banner", "title": "Kelola Banner/Iklan", "banner": rows})
}

func (h *BannerHandler) Get(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	row, _ := h.repo.GetBanner(c.Request.Context(), id)
	if row != nil && h.storage != nil {
		row.GambarURL = h.storage.ResolveImageURL(c.Request.Context(), "banner", row.Gambar)
	}
	c.JSON(http.StatusOK, row)
}

func (h *BannerHandler) Save(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	urutan, _ := strconv.Atoi(c.PostForm("urutan"))

	var newFilename string
	fileHeader, err := c.FormFile("gambar")
	if err == nil && fileHeader != nil {
		f, err := fileHeader.Open()
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(f, storage.MaxBannerBytes+1))
			_ = f.Close()
			info, err := storage.InspectImageBytes(raw, storage.MaxBannerBytes, 0)
			if err != nil {
				sess.FlashError = err.Error()
				_, _ = h.sessMgr.Save(c, sid, sess)
				c.Redirect(http.StatusFound, "/manage/banner")
				return
			}
			rb := make([]byte, 10)
			_, _ = rand.Read(rb)
			newFilename = fmt.Sprintf("%d_%s.%s", time.Now().Unix(), hex.EncodeToString(rb), info.Ext)
			if h.storage != nil {
				if err := h.storage.SavePublicImage(c.Request.Context(), "banner", newFilename, raw, info.MIME); err != nil {
					sess.FlashError = "Gagal mengunggah gambar banner."
					_, _ = h.sessMgr.Save(c, sid, sess)
					c.Redirect(http.StatusFound, "/manage/banner")
					return
				}
			}
		}
	}

	if id > 0 {
		if newFilename != "" && h.storage != nil {
			if old, _ := h.repo.GetBanner(c.Request.Context(), id); old != nil && old.Gambar != "" {
				h.storage.DeleteStoredImage(c.Request.Context(), "banner", old.Gambar)
			}
		}
		if _, err := h.repo.SaveBanner(c.Request.Context(), &domain.Banner{ID: id, Gambar: newFilename, Urutan: urutan}); err != nil {
			slog.Error("save banner update failed", "id", id, "error", err)
			sess.FlashError = "Gagal memperbarui banner."
			sess.FlashMessage = ""
		} else {
			sess.FlashMessage = "Banner berhasil diupdate."
			sess.FlashError = ""
		}
	} else {
		if newFilename == "" {
			sess.FlashError = "Gambar banner wajib diunggah."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/manage/banner")
			return
		}
		if _, err := h.repo.SaveBanner(c.Request.Context(), &domain.Banner{Gambar: newFilename, Urutan: urutan, IsActive: 1}); err != nil {
			slog.Error("save banner create failed", "error", err)
			if h.storage != nil {
				h.storage.DeleteStoredImage(c.Request.Context(), "banner", newFilename)
			}
			sess.FlashError = "Gagal menambahkan banner."
			sess.FlashMessage = ""
		} else {
			sess.FlashMessage = "Banner berhasil ditambahkan."
			sess.FlashError = ""
		}
	}

	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Activate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.SetBannerActive(c.Request.Context(), id, 1); err != nil {
		slog.Error("activate banner failed", "id", id, "error", err)
		sess.FlashError = "Gagal mengaktifkan banner."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Banner berhasil diaktifkan."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Deactivate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.repo.SetBannerActive(c.Request.Context(), id, 0); err != nil {
		slog.Error("deactivate banner failed", "id", id, "error", err)
		sess.FlashError = "Gagal menonaktifkan banner."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Banner berhasil dinonaktifkan."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Delete(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	old, err := h.repo.GetBanner(c.Request.Context(), id)
	if err != nil || old == nil {
		sess.FlashError = "Banner tidak ditemukan."
		sess.FlashMessage = ""
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/manage/banner")
		return
	}
	if err := h.repo.DeleteBanner(c.Request.Context(), id); err != nil {
		slog.Error("delete banner failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus banner."
		sess.FlashMessage = ""
	} else {
		if h.storage != nil && old.Gambar != "" {
			h.storage.DeleteStoredImage(c.Request.Context(), "banner", old.Gambar)
		}
		sess.FlashMessage = "Banner berhasil dihapus."
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}
