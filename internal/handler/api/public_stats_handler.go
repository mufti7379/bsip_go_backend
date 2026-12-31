package api

import (
	"encoding/json"
	"net/http"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"

	"github.com/gin-gonic/gin"
)

const publicCacheTTL = 10 * time.Minute

type PublicStatsHandler struct {
	statsRepo  repository.PublicStatsRepository
	masterRepo repository.MasterRepository
	cache      cache.Store
	storage    storage.Service
}

func NewPublicStatsHandler(
	statsRepo repository.PublicStatsRepository,
	masterRepo repository.MasterRepository,
	cacheStore cache.Store,
	store storage.Service,
) *PublicStatsHandler {
	return &PublicStatsHandler{
		statsRepo:  statsRepo,
		masterRepo: masterRepo,
		cache:      cacheStore,
		storage:    store,
	}
}

func (h *PublicStatsHandler) Stats(c *gin.Context) {
	ctx := c.Request.Context()
	if h.cache != nil {
		if raw, ok, err := h.cache.Get(ctx, "public_stats_landing"); err == nil && ok && raw != "" {
			c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(raw))
			return
		}
	}

	data, err := h.statsRepo.ComputePublicStats(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Gagal memuat statistik publik."})
		return
	}

	if b, err := json.Marshal(data); err == nil {
		if h.cache != nil {
			_ = h.cache.Set(ctx, "public_stats_landing", string(b), publicCacheTTL)
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", b)
		return
	}
	c.JSON(http.StatusOK, data)
}

func (h *PublicStatsHandler) BSUMap(c *gin.Context) {
	ctx := c.Request.Context()
	if h.cache != nil {
		if raw, ok, err := h.cache.Get(ctx, "public_bsu_map"); err == nil && ok && raw != "" {
			c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(raw))
			return
		}
	}

	points, err := h.statsRepo.ListPublicMapPoints(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Gagal memuat peta BSU."})
		return
	}
	if points == nil {
		points = []repository.PublicBSUMapPoint{}
	}

	if b, err := json.Marshal(points); err == nil {
		if h.cache != nil {
			_ = h.cache.Set(ctx, "public_bsu_map", string(b), publicCacheTTL)
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", b)
		return
	}
	c.JSON(http.StatusOK, points)
}

func (h *PublicStatsHandler) Banner(c *gin.Context) {
	rows, err := h.masterRepo.ListBanners(c.Request.Context(), true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Gagal memuat banner."})
		return
	}
	if rows == nil {
		rows = []domain.Banner{}
	}
	if h.storage != nil {
		for i := range rows {
			rows[i].GambarURL = h.storage.ResolveImageURL(c.Request.Context(), "banner", rows[i].Gambar)
		}
	}
	c.JSON(http.StatusOK, rows)
}
