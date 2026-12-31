package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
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
		_, _ = h.repo.SaveBanner(c.Request.Context(), &domain.Banner{ID: id, Gambar: newFilename, Urutan: urutan})
		sess.FlashMessage = "Banner berhasil diupdate."
	} else {
		if newFilename == "" {
			sess.FlashError = "Gambar banner wajib diunggah."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/manage/banner")
			return
		}
		_, _ = h.repo.SaveBanner(c.Request.Context(), &domain.Banner{Gambar: newFilename, Urutan: urutan, IsActive: 1})
		sess.FlashMessage = "Banner berhasil ditambahkan."
	}

	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Activate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.SetBannerActive(c.Request.Context(), id, 1)
	sess.FlashMessage = "Banner berhasil diaktifkan."
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Deactivate(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_ = h.repo.SetBannerActive(c.Request.Context(), id, 0)
	sess.FlashMessage = "Banner berhasil dinonaktifkan."
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}

func (h *BannerHandler) Delete(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if old, _ := h.repo.GetBanner(c.Request.Context(), id); old != nil {
		if h.storage != nil {
			h.storage.DeleteStoredImage(c.Request.Context(), "banner", old.Gambar)
		}
		_ = h.repo.DeleteBanner(c.Request.Context(), id)
	}
	sess.FlashMessage = "Banner berhasil dihapus."
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/manage/banner")
}
