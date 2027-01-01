package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type ProfileHandler struct {
	users    repository.UserRepository
	rbac     repository.RBACRepository
	sessions repository.LoginSessionRepository
	sessMgr  *session.Manager
	storage  storage.Service
	authSvc  *service.WebAuthService
}

func NewProfileHandler(
	users repository.UserRepository,
	rbac repository.RBACRepository,
	sessions repository.LoginSessionRepository,
	sessMgr *session.Manager,
	store storage.Service,
) *ProfileHandler {
	return &ProfileHandler{
		users:    users,
		rbac:     rbac,
		sessions: sessions,
		sessMgr:  sessMgr,
		storage:  store,
	}
}

func (h *ProfileHandler) WithWebAuthService(authSvc *service.WebAuthService) *ProfileHandler {
	h.authSvc = authSvc
	return h
}

func (h *ProfileHandler) Profile(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	user, _ := h.users.FindByEmail(c.Request.Context(), sess.Email)
	role, _ := h.rbac.FindRoleByID(c.Request.Context(), sess.RoleID)
	sidebar, _ := h.rbac.GetSidebarTree(c.Request.Context(), sess.RoleID)

	flashErr, flashMsg := sess.FlashError, sess.FlashMessage
	if flashErr != "" || flashMsg != "" {
		sess.FlashError, sess.FlashMessage = "", ""
		_, _ = h.sessMgr.Save(c, sid, sess)
	}

	totpEnabled := false
	if h.authSvc != nil && user != nil {
		if rec, err := h.authSvc.GetUserTOTPStatus(c.Request.Context(), user.ID); err == nil && rec != nil && rec.Enabled {
			totpEnabled = true
		}
	}

	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":          "admin/profile",
		"title":         "Profil Saya",
		"user":          user,
		"role":          role,
		"sidebar":       sidebar,
		"totp_enabled":  totpEnabled,
		"flash_error":   flashErr,
		"flash_message": flashMsg,
	})
}

func (h *ProfileHandler) UpdateProfile(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	user, err := h.users.FindByEmail(c.Request.Context(), sess.Email)
	if err != nil || user == nil {
		sess.FlashError = "User tidak ditemukan."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/profile")
		return
	}

	namaLengkap := strings.TrimSpace(c.PostForm("nama_lengkap"))
	jabatan := strings.TrimSpace(c.PostForm("jabatan"))
	if namaLengkap == "" {
		sess.FlashError = "Nama lengkap wajib diisi."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/profile")
		return
	}

	var newPwHash *string
	newPassword := c.PostForm("new_password")
	confirmPassword := c.PostForm("confirm_password")
	if newPassword != "" || confirmPassword != "" {
		currentPassword := c.PostForm("current_password")
		if currentPassword == "" || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(currentPassword)) != nil {
			sess.FlashError = "Password saat ini tidak sesuai."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/profile")
			return
		}
		if len(newPassword) < 8 {
			sess.FlashError = "Password baru minimal 8 karakter."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/profile")
			return
		}
		if newPassword != confirmPassword {
			sess.FlashError = "Konfirmasi password baru tidak cocok."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/profile")
			return
		}
		hashBytes, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			sess.FlashError = "Gagal memproses password baru."
			_, _ = h.sessMgr.Save(c, sid, sess)
			c.Redirect(http.StatusFound, "/profile")
			return
		}
		hs := string(hashBytes)
		newPwHash = &hs
	}

	var fotoVal *string
	updateFoto := false
	fileHeader, fileErr := c.FormFile("foto")
	if fileErr == nil && fileHeader != nil {
		f, err := fileHeader.Open()
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(f, storage.MaxUserPhotoBytes+1))
			_ = f.Close()
			info, err := storage.InspectImageBytes(raw, storage.MaxUserPhotoBytes, 0)
			if err != nil {
				sess.FlashError = err.Error()
				_, _ = h.sessMgr.Save(c, sid, sess)
				c.Redirect(http.StatusFound, "/profile")
				return
			}
			randBuf := make([]byte, 10)
			_, _ = rand.Read(randBuf)
			newName := fmt.Sprintf("%d_%s.%s", time.Now().Unix(), hex.EncodeToString(randBuf), info.Ext)
			if h.storage != nil {
				if err := h.storage.SavePublicImage(c.Request.Context(), "user", newName, raw, info.MIME); err != nil {
					sess.FlashError = "Gagal mengunggah foto profil."
					_, _ = h.sessMgr.Save(c, sid, sess)
					c.Redirect(http.StatusFound, "/profile")
					return
				}
				if user.Foto != nil && *user.Foto != "" {
					h.storage.DeleteStoredImage(c.Request.Context(), "user", *user.Foto)
				}
			}
			fotoVal = &newName
			updateFoto = true
		}
	} else if c.PostForm("hapus_foto") != "" && user.Foto != nil && *user.Foto != "" {
		if h.storage != nil {
			h.storage.DeleteStoredImage(c.Request.Context(), "user", *user.Foto)
		}
		fotoVal = nil
		updateFoto = true
	}

	if err := h.users.UpdateProfile(c.Request.Context(), user.ID, namaLengkap, jabatan, newPwHash, fotoVal, updateFoto); err != nil {
		sess.FlashError = "Gagal memperbarui profil."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/profile")
		return
	}

	sess.NamaLengkap = namaLengkap
	sess.Jabatan = jabatan
	if updateFoto {
		if fotoVal == nil {
			sess.Foto = ""
		} else {
			sess.Foto = *fotoVal
		}
	}
	sess.FlashMessage = "Profil berhasil diperbarui."

	if newPwHash != nil {
		_ = h.sessions.DeleteOtherDevicesForUser(c.Request.Context(), user.ID, sess.DeviceUID)
		_, _ = h.sessMgr.Regenerate(c, sid, sess)
	} else {
		_, _ = h.sessMgr.Save(c, sid, sess)
	}

	c.Redirect(http.StatusFound, "/profile")
}

func (h *ProfileHandler) Devices(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	user, _ := h.users.FindByEmail(c.Request.Context(), sess.Email)
	var userID int64
	if user != nil {
		userID = user.ID
	}

	rows, _ := h.sessions.ListForUser(c.Request.Context(), userID)
	for i := range rows {
		rows[i].IsCurrent = rows[i].SessionID == sess.DeviceUID
	}

	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":          "admin/devices",
		"title":         "Kelola Perangkat",
		"maxDevices":    domain.MaxDevices,
		"sesiPerangkat": rows,
	})
}

func (h *ProfileHandler) RevokeDevice(c *gin.Context) {
	_, sess := middleware.GetWebSession(c)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Perangkat tidak ditemukan atau tidak bisa di-logout."})
		return
	}

	user, _ := h.users.FindByEmail(c.Request.Context(), sess.Email)
	var userID int64
	if user != nil {
		userID = user.ID
	}

	ok, _ := h.sessions.DeleteForUser(c.Request.Context(), id, userID, sess.DeviceUID)
	if ok {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Perangkat berhasil di-logout."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": false, "message": "Perangkat tidak ditemukan atau tidak bisa di-logout."})
}

func (h *ProfileHandler) ResetAuthenticator(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	if h.authSvc == nil {
		sess.FlashError = "Layanan Authenticator tidak tersedia."
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/profile")
		return
	}
	msg, err := h.authSvc.ResetAuthenticatorForLoggedInUser(c.Request.Context(), sess.UserID, c.PostForm("current_password"))
	if err != nil {
		sess.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, sess)
		c.Redirect(http.StatusFound, "/profile")
		return
	}
	clean := &domain.WebSessionData{
		FlashSuccess: "Authenticator berhasil direset. Silakan login kembali untuk scan QR di Google/Microsoft Authenticator baru.",
	}
	_, _ = h.sessMgr.Regenerate(c, sid, clean)
	c.Redirect(http.StatusFound, "/login")
}
