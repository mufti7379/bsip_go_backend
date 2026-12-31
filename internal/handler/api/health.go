package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"bsip-backend/internal/cache"

	"github.com/gin-gonic/gin"
)

// DBPinger is satisfied by *sql.DB and test doubles.
type DBPinger interface {
	PingContext(ctx context.Context) error
}

type HealthHandler struct {
	db    DBPinger
	cache cache.Store
}

func NewHealthHandler(db DBPinger, cacheStore cache.Store) *HealthHandler {
	return &HealthHandler{db: db, cache: cacheStore}
}

// Index handles GET /healthz (lightweight LB probe, no DB/session/cache).
func (h *HealthHandler) Index(c *gin.Context) {
	c.String(http.StatusOK, "OK")
}

type probeResult struct {
	OK bool    `json:"ok"`
	MS float64 `json:"ms"`
}

// Deep handles GET /healthz/deep (Grafana Synthetic Monitoring readiness probe).
// Returns 503 ("down") if DB fails, 200 ("degraded") if cache fails, 200 ("ok") otherwise.
func (h *HealthHandler) Deep(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	dbRes := runProbe(func() error {
		if h.db == nil {
			return fmt.Errorf("db not initialized")
		}
		return h.db.PingContext(ctx)
	})

	cacheRes := runProbe(func() error {
		if h.cache == nil {
			return fmt.Errorf("cache not initialized")
		}
		val := fmt.Sprintf("%d", time.Now().UnixNano())
		if err := h.cache.Set(ctx, "healthz_probe", val, 60*time.Second); err != nil {
			return err
		}
		got, ok, err := h.cache.Get(ctx, "healthz_probe")
		if err != nil {
			return err
		}
		if !ok || got != val {
			return fmt.Errorf("cache probe mismatch")
		}
		return nil
	})

	status := "ok"
	code := http.StatusOK
	if !dbRes.OK {
		status = "down"
		code = http.StatusServiceUnavailable
	} else if !cacheRes.OK {
		status = "degraded"
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(code, gin.H{
		"status": status,
		"checks": gin.H{
			"database": dbRes,
			"cache":    cacheRes,
		},
	})
}

func runProbe(fn func() error) probeResult {
	start := time.Now()
	err := fn()
	ms := float64(time.Since(start).Microseconds()) / 1000.0
	ms = float64(int(ms*10+0.5)) / 10.0
	if err != nil {
		slog.Error("healthz/deep probe failed", "error", err)
		return probeResult{OK: false, MS: ms}
	}
	return probeResult{OK: true, MS: ms}
}
