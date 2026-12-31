package web

import (
	"errors"
	"net/http"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authSvc  *service.WebAuthService
	sessMgr  *session.Manager
	users    repository.UserRepository
	sessions repository.LoginSessionRepository
}

func NewAuthHandler(
	authSvc *service.WebAuthService,
	sessMgr *session.Manager,
	users repository.UserRepository,
	sessions repository.LoginSessionRepository,
) *AuthHandler {
	return &AuthHandler{
		authSvc:  authSvc,
		sessMgr:  sessMgr,
		users:    users,
		sessions: sessions,
	}
}

func (h *AuthHandler) LoginView(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	if data.Email != "" {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}
	errMsg, sucMsg := data.FlashError, data.FlashSuccess
	if errMsg != "" || sucMsg != "" {
		data.FlashError, data.FlashSuccess = "", ""
		_, _ = h.sessMgr.Save(c, sid, data)
	}
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":    "auth/login",
		"error":   errMsg,
		"success": sucMsg,
	})
}

func (h *AuthHandler) LoginProcess(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	if data.Email != "" {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}

	email := c.PostForm("email")
	password := c.PostForm("password")

	res, msg, err := h.authSvc.StartLogin(c.Request.Context(), email, password)
	if err != nil {
		data.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, data)
		c.Redirect(http.StatusFound, "/login")
		return
	}

	pending := &domain.WebSessionData{
		OTPPendingUserID:  res.User.ID,
		OTPPendingExpires: res.OTPExpires.Unix(),
		OTPLastSent:       res.OTPLastSent.Unix(),
	}
	_, _ = h.sessMgr.Regenerate(c, sid, pending)
	c.Redirect(http.StatusFound, "/login/otp")
}

func (h *AuthHandler) OTPView(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	user := h.pendingOTPUser(c, sid, data)
	if user == nil {
		c.Redirect(http.StatusFound, "/login")
		return
	}

	wait := int(domain.OTPResendCooldown.Seconds()) - int(time.Now().Unix()-data.OTPLastSent)
	if wait < 0 {
		wait = 0
	}

	errMsg, sucMsg := data.FlashError, data.FlashSuccess
	if errMsg != "" || sucMsg != "" {
		data.FlashError, data.FlashSuccess = "", ""
		_, _ = h.sessMgr.Save(c, sid, data)
	}

	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":       "auth/otp",
		"title":      "Verifikasi OTP",
		"email":      service.MaskEmail(user.Email),
		"resendWait": wait,
		"error":      errMsg,
		"success":    sucMsg,
	})
}

func (h *AuthHandler) OTPVerify(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	user := h.pendingOTPUser(c, sid, data)
	if user == nil {
		c.Redirect(http.StatusFound, "/login")
		return
	}

	code := c.PostForm("otp")
	res, msg, err := h.authSvc.VerifyOTP(c.Request.Context(), user.ID, code, c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		if errors.Is(err, service.ErrOTPInvalid) {
			data.FlashError = msg
			_, _ = h.sessMgr.Save(c, sid, data)
			c.Redirect(http.StatusFound, "/login/otp")
			return
		}
		clearOTP := &domain.WebSessionData{FlashError: msg}
		_, _ = h.sessMgr.Save(c, sid, clearOTP)
		c.Redirect(http.StatusFound, "/login")
		return
	}

	foto := ""
	if res.User.Foto != nil {
		foto = *res.User.Foto
	}
	authed := &domain.WebSessionData{
		UserID:      res.User.ID,
		Email:       res.User.Email,
		RoleID:      res.User.RoleID,
		NamaLengkap: res.User.NamaLengkap,
		Jabatan:     res.User.Jabatan,
		Foto:        foto,
		DeviceUID:   res.DeviceUID,
	}
	_, _ = h.sessMgr.Regenerate(c, sid, authed)
	c.Redirect(http.StatusFound, "/dashboard")
}

func (h *AuthHandler) OTPResend(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	user := h.pendingOTPUser(c, sid, data)
	if user == nil {
		c.Redirect(http.StatusFound, "/login")
		return
	}

	wait := int(domain.OTPResendCooldown.Seconds()) - int(time.Now().Unix()-data.OTPLastSent)
	if wait > 0 {
		data.FlashError = "Tunggu beberapa detik sebelum mengirim ulang kode."
		_, _ = h.sessMgr.Save(c, sid, data)
		c.Redirect(http.StatusFound, "/login/otp")
		return
	}

	now := time.Now()
	_ = h.authSvc.IssueOTP(c.Request.Context(), user, now)
	data.OTPLastSent = now.Unix()
	data.OTPPendingExpires = now.Add(domain.OTPTTL).Unix()
	data.FlashSuccess = "Kode OTP baru telah dikirim."
	_, _ = h.sessMgr.Save(c, sid, data)
	c.Redirect(http.StatusFound, "/login/otp")
}

func (h *AuthHandler) OTPCancel(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	data.OTPPendingUserID = 0
	data.OTPPendingExpires = 0
	data.OTPLastSent = 0
	_, _ = h.sessMgr.Save(c, sid, data)
	c.Redirect(http.StatusFound, "/login")
}

func (h *AuthHandler) Logout(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	if data.DeviceUID != "" {
		_ = h.sessions.DeleteByDeviceUID(c.Request.Context(), data.DeviceUID)
	}
	h.sessMgr.Destroy(c, sid)
	c.Redirect(http.StatusFound, "/login")
}

func (h *AuthHandler) ForgotPasswordView(c *gin.Context) {
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "auth/forgot_password", "title": "Lupa Password"})
}

func (h *AuthHandler) ProcessForgotPassword(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	h.authSvc.RequestPasswordReset(c.Request.Context(), c.PostForm("email"))
	data.FlashSuccess = "Jika email Anda terdaftar, link reset telah dikirim."
	_, _ = h.sessMgr.Save(c, sid, data)
	c.Redirect(http.StatusFound, "/login")
}

func (h *AuthHandler) ResetPasswordView(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	token := c.Query("token")
	if _, err := h.authSvc.ValidateResetToken(c.Request.Context(), token); err != nil {
		data.FlashError = "Token tidak valid atau kadaluarsa"
		_, _ = h.sessMgr.Save(c, sid, data)
		c.Redirect(http.StatusFound, "/login")
		return
	}
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "auth/reset_password", "token": token})
}

func (h *AuthHandler) ProcessResetPassword(c *gin.Context) {
	sid, data := h.sessMgr.Load(c)
	token := c.PostForm("token")
	password := c.PostForm("password")
	confirm := c.PostForm("confirm")

	msg, err := h.authSvc.ResetPassword(c.Request.Context(), token, password, confirm)
	if err != nil {
		if errors.Is(err, service.ErrInvalidResetToken) {
			c.Redirect(http.StatusFound, "/login")
			return
		}
		data.FlashError = msg
		_, _ = h.sessMgr.Save(c, sid, data)
		c.Redirect(http.StatusFound, "/reset_password?token="+token)
		return
	}

	data.FlashSuccess = "Password berhasil diubah"
	_, _ = h.sessMgr.Save(c, sid, data)
	c.Redirect(http.StatusFound, "/login")
}

func (h *AuthHandler) Forbidden(c *gin.Context) {
	webtpl.Respond(c, http.StatusForbidden, gin.H{"view": "errors/403", "error": "Akses ditolak."})
}

func (h *AuthHandler) pendingOTPUser(c *gin.Context, sid string, data *domain.WebSessionData) *domain.User {
	if data.OTPPendingUserID == 0 || data.OTPPendingExpires == 0 || time.Now().Unix() > data.OTPPendingExpires {
		clean := &domain.WebSessionData{FlashError: "Sesi verifikasi OTP telah berakhir. Silakan login ulang."}
		_, _ = h.sessMgr.Save(c, sid, clean)
		return nil
	}
	user, err := h.users.FindByID(c.Request.Context(), data.OTPPendingUserID)
	if err != nil || user == nil {
		clean := &domain.WebSessionData{FlashError: "Sesi verifikasi OTP telah berakhir. Silakan login ulang."}
		_, _ = h.sessMgr.Save(c, sid, clean)
		return nil
	}
	return user
}
