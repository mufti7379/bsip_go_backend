package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	svc *service.MobileAuthService
}

func NewAuthHandler(svc *service.MobileAuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

type mobileLoginRequest struct {
	EmailBSU string `json:"email_bsu"`
	Password string `json:"password"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req mobileLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Email BSU dan Password wajib diisi.",
		})
		return
	}

	res, msg, err := h.svc.Login(c.Request.Context(), req.EmailBSU, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrMobileBadRequest):
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": msg})
		case errors.Is(err, service.ErrMobileLocked):
			c.JSON(http.StatusTooManyRequests, gin.H{"status": "error", "message": msg})
		case errors.Is(err, service.ErrMobileUnauthorized):
			c.JSON(http.StatusUnauthorized, gin.H{
				"status":   401,
				"error":    401,
				"messages": gin.H{"error": msg},
				"message":  msg,
			})
		case errors.Is(err, service.ErrMobileInactive):
			c.JSON(http.StatusForbidden, gin.H{"message": msg})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": msg})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Login Berhasil",
		"token":   res.Token,
		"user":    res.User,
	})
}

func (h *AuthHandler) Profile(c *gin.Context) {
	bsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid"})
		return
	}

	profile, err := h.svc.GetProfile(c.Request.Context(), bsuID)
	if err != nil {
		if errors.Is(err, service.ErrMobileNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": "User tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Terjadi kesalahan internal."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"user":   profile,
	})
}

// flexStringSlice accepts either a JSON array of strings or a comma-separated string.
type flexStringSlice []string

func (f *flexStringSlice) UnmarshalJSON(b []byte) error {
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		*f = arr
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		if strings.TrimSpace(s) == "" {
			*f = nil
			return nil
		}
		parts := strings.Split(s, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		*f = out
		return nil
	}
	*f = nil
	return nil
}

type updateProfileRequest struct {
	NamaPIC   string          `json:"nama_pic"`
	Email     string          `json:"email"`
	Alamat    string          `json:"alamat"`
	Nasabah   *int            `json:"nasabah"`
	Latitude  *float64        `json:"latitude"`
	Longitude *float64        `json:"longitude"`
	HariBuka  flexStringSlice `json:"hari_buka"`
	JamBuka   string          `json:"jam_buka"`
	JamTutup  string          `json:"jam_tutup"`
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	bsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid"})
		return
	}

	var req updateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		failMobileValidation(c, "Format JSON profil tidak valid.")
		return
	}

	profile, msg, err := h.svc.UpdateProfile(c.Request.Context(), bsuID, service.UpdateMobileProfileInput{
		NamaPIC:   req.NamaPIC,
		Email:     req.Email,
		Alamat:    req.Alamat,
		Nasabah:   req.Nasabah,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		HariBuka:  req.HariBuka,
		JamBuka:   req.JamBuka,
		JamTutup:  req.JamTutup,
	})
	if err != nil {
		if errors.Is(err, service.ErrMobileBadRequest) {
			failMobileValidation(c, msg)
			return
		}
		if errors.Is(err, service.ErrMobileNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": msg})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"user":   profile,
	})
}

type changePasswordRequest struct {
	PasswordLama string `json:"password_lama"`
	PasswordBaru string `json:"password_baru"`
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	bsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid"})
		return
	}

	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		failMobileValidation(c, "Password lama dan password baru wajib diisi.")
		return
	}

	msg, err := h.svc.ChangePassword(c.Request.Context(), bsuID, req.PasswordLama, req.PasswordBaru)
	if err != nil {
		if errors.Is(err, service.ErrMobileBadRequest) {
			failMobileValidation(c, msg)
			return
		}
		if errors.Is(err, service.ErrMobileNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"status": 404, "message": msg})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Password berhasil diubah.",
	})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	bsuID, ok := middleware.GetAuthBSUID(c)
	if ok {
		_ = h.svc.Logout(c.Request.Context(), bsuID)
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Logout berhasil.",
	})
}

func failMobileValidation(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{
		"status":   400,
		"error":    400,
		"messages": gin.H{"error": msg},
		"message":  msg,
	})
}
