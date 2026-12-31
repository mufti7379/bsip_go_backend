package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	apiHandler "bsip-backend/internal/handler/api"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/storage"

	"github.com/gin-gonic/gin"
)

type stubDBPinger struct{ err error }

func (s stubDBPinger) PingContext(context.Context) error { return s.err }

type failingCache struct{ cache.Store }

func (f failingCache) Set(context.Context, string, string, time.Duration) error {
	return errors.New("redis down")
}

func TestHealthEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. /healthz and /healthz/deep OK
	r := gin.New()
	h := apiHandler.NewHealthHandler(stubDBPinger{}, cache.NewMemoryStore())
	r.GET("/healthz", h.Index)
	r.GET("/healthz/deep", h.Deep)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK || w.Body.String() != "OK" {
		t.Fatalf("expected 200 OK, got %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz/deep", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["status"] != "ok" {
		t.Fatalf("expected status ok, got %v", body["status"])
	}

	// 2. Cache down => 200 degraded (NOT 503)
	rDeg := gin.New()
	hDeg := apiHandler.NewHealthHandler(stubDBPinger{}, failingCache{cache.NewMemoryStore()})
	rDeg.GET("/healthz/deep", hDeg.Deep)
	w = httptest.NewRecorder()
	rDeg.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz/deep", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 degraded, got %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["status"] != "degraded" {
		t.Fatalf("expected degraded, got %v", body["status"])
	}

	// 3. DB down => 503 down
	rDown := gin.New()
	hDown := apiHandler.NewHealthHandler(stubDBPinger{err: errors.New("db down")}, cache.NewMemoryStore())
	rDown.GET("/healthz/deep", hDown.Deep)
	w = httptest.NewRecorder()
	rDown.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz/deep", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 down, got %d", w.Code)
	}
}

func TestPublicIpAndCors(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.GET("/api/public/stats",
		middleware.PublicCORS([]string{"https://bsi-patriot.id"}),
		middleware.PublicIPAllowlist([]string{"10.0.0.5"}, "secret-key-123"),
		func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) },
	)

	// Blocked IP without key => 403
	req := httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unknown IP, got %d", w.Code)
	}

	// Allowed via X-Public-Api-Key + valid Origin => 200 + ACAO
	req = httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	req.Header.Set(middleware.PublicAPIKeyHeader, "secret-key-123")
	req.Header.Set("Origin", "https://bsi-patriot.id")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid api key, got %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "https://bsi-patriot.id" {
		t.Fatalf("missing CORS header: %q", w.Header().Get("Access-Control-Allow-Origin"))
	}

	// Allowed via allowlisted IP
	req = httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
	req.RemoteAddr = "10.0.0.5:5555"
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowlisted IP, got %d", w.Code)
	}
}

func TestImageValidator(t *testing.T) {
	// Reject non-image disguised payload
	if _, err := storage.InspectImageBytes([]byte("<?php echo 'hack'; ?>"), storage.MaxUserPhotoBytes, 0); err == nil {
		t.Fatal("expected PHP payload to be rejected")
	}

	// Accept valid JPEG
	img := image.NewRGBA(image.Rect(0, 0, 100, 80))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}

	info, err := storage.InspectImageBytes(buf.Bytes(), storage.MaxBuktiFotoBytes, storage.MaxBuktiFotoPixels)
	if err != nil {
		t.Fatalf("expected valid jpeg, got err: %v", err)
	}
	if info.Ext != "jpg" || info.MIME != "image/jpeg" || info.Width != 100 || info.Height != 80 {
		t.Fatalf("unexpected image info: %+v", info)
	}

	// Reject pixel count exceeding cap
	if _, err := storage.InspectImageBytes(buf.Bytes(), storage.MaxBuktiFotoBytes, 5000); err == nil {
		t.Fatal("expected pixel cap rejection for 100x80=8000 > 5000")
	}
}

func TestCacheMemoryTTL(t *testing.T) {
	store := cache.NewMemoryStore()
	ctx := context.Background()
	if err := store.Set(ctx, "k1", "v1", 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	val, ok, err := store.Get(ctx, "k1")
	if err != nil || !ok || val != "v1" {
		t.Fatalf("expected k1=v1, got ok=%v val=%q err=%v", ok, val, err)
	}
	time.Sleep(70 * time.Millisecond)
	if _, ok, _ := store.Get(ctx, "k1"); ok {
		t.Fatal("expected k1 to expire")
	}
}
