package api

import (
	"net/http"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
)

type HeartbeatHandler struct {
	svc *service.MobileAuthService
}

func NewHeartbeatHandler(svc *service.MobileAuthService) *HeartbeatHandler {
	return &HeartbeatHandler{svc: svc}
}

func (h *HeartbeatHandler) Ping(c *gin.Context) {
	bsuID, ok := middleware.GetAuthBSUID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"status": 401, "message": "Token tidak valid."})
		return
	}

	serverTime, totalKg, err := h.svc.Heartbeat(c.Request.Context(), bsuID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal memproses ping."})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":        "success",
		"message":       "Ping diterima.",
		"server_time":   serverTime.Format("2006-01-02 15:04:05"),
		"t_penimbangan": totalKg,
	})
}
