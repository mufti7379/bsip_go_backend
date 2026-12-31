package api

import (
	"net/http"

	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
)

type BSUHandler struct {
	svc *service.MasterService
}

func NewBSUHandler(svc *service.MasterService) *BSUHandler {
	return &BSUHandler{svc: svc}
}

func (h *BSUHandler) Index(c *gin.Context) {
	items, err := h.svc.ListMobileBSU(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": 500, "message": "Gagal memuat data BSU."})
		return
	}
	c.JSON(http.StatusOK, items)
}
