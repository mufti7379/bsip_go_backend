package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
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
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")

	tahun := 0
	if rawY := strings.TrimSpace(c.Query("tahun")); rawY != "" {
		if parsed, err := strconv.Atoi(rawY); err == nil && parsed >= 2000 && parsed <= 2100 {
			tahun = parsed
		}
	}
	cacheKey := cache.PublicStatsCacheKey(ctx, h.cache, tahun)

	forceRefresh := c.Query("refresh") == "1"
	if !forceRefresh && h.cache != nil {
		if raw, ok, err := h.cache.Get(ctx, cacheKey); err == nil && ok && raw != "" && json.Valid([]byte(raw)) {
			c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(raw))
			return
		}
	}

	var (
		data *repository.PublicStatsResponse
		err  error
	)
	if q, ok := h.statsRepo.(repository.PublicStatsYearQuerier); ok {
		data, err = q.ComputePublicStatsForYear(ctx, tahun)
	} else {
		data, err = h.statsRepo.ComputePublicStats(ctx)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Gagal memuat statistik publik."})
		return
	}
	if data.DaftarTahun == nil {
		data.DaftarTahun = []int{}
	}
	if data.ReduksiSampahPerTahun == nil {
		data.ReduksiSampahPerTahun = []repository.PublicReduksiTahunan{}
	}
	if data.PemilahanSampah.Kategori == nil {
		data.PemilahanSampah.Kategori = []repository.PublicPemilahanItem{}
	}
	if data.PemilahanSampahPerTahun == nil {
		data.PemilahanSampahPerTahun = map[string]repository.PublicPemilahanSampah{}
	}
	if data.BSUAktifBulanan == nil {
		data.BSUAktifBulanan = []repository.PublicBSUAktifBulanan{}
	}
	if data.BSUAktifBulananPerTahun == nil {
		data.BSUAktifBulananPerTahun = map[string][]repository.PublicBSUAktifBulanan{}
	}

	if b, err := json.Marshal(data); err == nil {
		if h.cache != nil {
			_ = h.cache.Set(ctx, cacheKey, string(b), publicCacheTTL)
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", b)
		return
	}
	c.JSON(http.StatusOK, data)
}

func (h *PublicStatsHandler) BSUMap(c *gin.Context) {
	ctx := c.Request.Context()
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")

	forceRefresh := c.Query("refresh") == "1"
	if !forceRefresh && h.cache != nil {
		if raw, ok, err := h.cache.Get(ctx, cache.KeyPublicBSUMap); err == nil && ok && raw != "" && json.Valid([]byte(raw)) {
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
			_ = h.cache.Set(ctx, cache.KeyPublicBSUMap, string(b), publicCacheTTL)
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
