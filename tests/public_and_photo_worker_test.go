package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/worker"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
)

type stubPublicStatsRepo struct {
	statsCalls int
	mapCalls   int
}

func (s *stubPublicStatsRepo) ComputePublicStats(context.Context) (*repository.PublicStatsResponse, error) {
	s.statsCalls++
	return &repository.PublicStatsResponse{
		Ringkasan:      repository.PublicStatsRingkasan{BankSampahTerdaftar: 100, BankSampahAktif: 85},
		TotalReduksiKg: 12345.5,
	}, nil
}
func (s *stubPublicStatsRepo) ListPublicMapPoints(context.Context) ([]repository.PublicBSUMapPoint, error) {
	s.mapCalls++
	kec := "Bekasi Barat"
	return []repository.PublicBSUMapPoint{{NamaBSU: "BSU Patriot", Latitude: -6.23, Longitude: 106.98, NamaKecamatan: &kec}}, nil
}

type memPhotoQueueRepo struct {
	jobs       map[int64]*domain.PhotoCompressJob
	finalBukti map[int64]string
}

func (r *memPhotoQueueRepo) RecoverStaleProcessing(context.Context, time.Duration) (int64, error) {
	return 0, nil
}
func (r *memPhotoQueueRepo) FetchPending(_ context.Context, limit int) ([]domain.PhotoCompressJob, error) {
	var out []domain.PhotoCompressJob
	for _, j := range r.jobs {
		if j.Status == "pending" && len(out) < limit {
			out = append(out, *j)
		}
	}
	return out, nil
}
func (r *memPhotoQueueRepo) ClaimJob(_ context.Context, id int64) (bool, error) {
	j, ok := r.jobs[id]
	if !ok || j.Status != "pending" {
		return false, nil
	}
	j.Status = "processing"
	return true, nil
}
func (r *memPhotoQueueRepo) CompleteJob(_ context.Context, jobID, idPenimbangan int64, finalFilename string) error {
	r.jobs[jobID].Status = "done"
	r.finalBukti[idPenimbangan] = finalFilename
	return nil
}
func (r *memPhotoQueueRepo) RecordFailure(_ context.Context, jobID int64, attempts int, permanent bool, errMsg string) error {
	j := r.jobs[jobID]
	j.Attempts = attempts
	j.ErrorMessage = errMsg
	if permanent {
		j.Status = "failed"
	} else {
		j.Status = "pending"
	}
	return nil
}

func TestPublicStatsMapBannerAndPhotoWorker(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BaseURL:             "https://akun.bsi-patriot.id",
		CORSAllowedOrigins:  []string{"https://bsi-patriot.id"},
		PublicAPIAllowedIPs: []string{"10.1.2.3"},
		PublicAPIKey:        "pub-key-xyz",
		PublicUploadsDir:    filepath.Join(tmpDir, "uploads"),
		WritableDir:         filepath.Join(tmpDir, "writable"),
	}
	store, _ := storage.NewHybridStorage(cfg)
	cacheStore := cache.NewMemoryStore()
	statsRepo := &stubPublicStatsRepo{}
	masterRepo := newMemMasterRepo()
	masterRepo.banners = []domain.Banner{{ID: 1, Gambar: "promo1.jpg", Urutan: 1, IsActive: 1}}

	// Put local banner file so ResolveImageURL resolves it to BaseURL/uploads/banner/promo1.jpg
	_ = store.SavePublicImage(context.Background(), "banner", "promo1.jpg", []byte("img"), "image/jpeg")

	r := router.New(router.Dependencies{
		Cfg:         cfg,
		PublicStats: apiHandler.NewPublicStatsHandler(statsRepo, masterRepo, cacheStore, store),
	})

	// 1. /api/public/stats cached across 2 requests (statsCalls stays 1), supports ?refresh=1 & ignores non-JSON cache
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
		req.Header.Set(middleware.PublicAPIKeyHeader, "pub-key-xyz")
		req.Header.Set("Origin", "https://bsi-patriot.id")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 public stats, got %d", w.Code)
		}
		if w.Header().Get("Cache-Control") == "" {
			t.Fatal("expected Cache-Control header on /api/public/stats")
		}
	}
	if statsRepo.statsCalls != 1 {
		t.Fatalf("expected cached stats (1 DB call), got %d", statsRepo.statsCalls)
	}

	// Corrupt/legacy PHP-serialized cache entry must be bypassed and recomputed cleanly
	_ = cacheStore.Set(context.Background(), cache.KeyPublicStatsLanding, `a:1:{s:3:"foo";s:3:"bar";}`, time.Minute)
	reqCorrupt := httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
	reqCorrupt.Header.Set(middleware.PublicAPIKeyHeader, "pub-key-xyz")
	wCorrupt := httptest.NewRecorder()
	r.ServeHTTP(wCorrupt, reqCorrupt)
	if wCorrupt.Code != http.StatusOK || !json.Valid(wCorrupt.Body.Bytes()) || statsRepo.statsCalls != 2 {
		t.Fatalf("expected non-JSON cache bypass & recompute, code=%d calls=%d body=%s", wCorrupt.Code, statsRepo.statsCalls, wCorrupt.Body.String())
	}

	// ?refresh=1 forces immediate recompute
	reqRefresh := httptest.NewRequest(http.MethodGet, "/api/public/stats?refresh=1", nil)
	reqRefresh.Header.Set(middleware.PublicAPIKeyHeader, "pub-key-xyz")
	wRefresh := httptest.NewRecorder()
	r.ServeHTTP(wRefresh, reqRefresh)
	if wRefresh.Code != http.StatusOK || statsRepo.statsCalls != 3 {
		t.Fatalf("expected ?refresh=1 to bypass cache, code=%d calls=%d", wRefresh.Code, statsRepo.statsCalls)
	}

	// Cache invalidation helper clears public stats & map cache immediately
	cache.InvalidatePublicLanding(context.Background(), cacheStore)
	reqAfterInv := httptest.NewRequest(http.MethodGet, "/api/public/stats", nil)
	reqAfterInv.Header.Set(middleware.PublicAPIKeyHeader, "pub-key-xyz")
	wAfterInv := httptest.NewRecorder()
	r.ServeHTTP(wAfterInv, reqAfterInv)
	if wAfterInv.Code != http.StatusOK || statsRepo.statsCalls != 4 {
		t.Fatalf("expected InvalidatePublicLanding to force fresh read, code=%d calls=%d", wAfterInv.Code, statsRepo.statsCalls)
	}

	// 2. /api/banner includes ready-to-use gambar_url
	reqB := httptest.NewRequest(http.MethodGet, "/api/banner", nil)
	reqB.Header.Set("Origin", "https://bsi-patriot.id")
	wB := httptest.NewRecorder()
	r.ServeHTTP(wB, reqB)
	if wB.Code != http.StatusOK {
		t.Fatalf("expected 200 /api/banner, got %d", wB.Code)
	}
	var banners []domain.Banner
	_ = json.Unmarshal(wB.Body.Bytes(), &banners)
	if len(banners) != 1 || banners[0].GambarURL != "https://akun.bsi-patriot.id/uploads/banner/promo1.jpg" {
		t.Fatalf("unexpected banner response: %+v", banners)
	}

	// 3. TestPhotoWorker: resizes 2400x1800 image to <=1600px JPEG <=1MB, updates t_penimbangan, deletes raw pending file
	bigImg := image.NewRGBA(image.Rect(0, 0, 2400, 1800))
	for y := 0; y < 1800; y += 20 {
		for x := 0; x < 2400; x += 20 {
			bigImg.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 255})
		}
	}
	var rawBuf bytes.Buffer
	_ = jpeg.Encode(&rawBuf, bigImg, &jpeg.Options{Quality: 95})

	rawFilename := "2026-07-05_BSU-Patriot_abc123.png"
	if err := store.UploadObject(context.Background(), "bukti/pending/"+rawFilename, rawBuf.Bytes(), "image/jpeg"); err != nil {
		t.Fatal(err)
	}

	qRepo := &memPhotoQueueRepo{
		jobs: map[int64]*domain.PhotoCompressJob{
			1: {ID: 1, IDPenimbangan: 77, RawFilename: rawFilename, Status: "pending"},
		},
		finalBukti: make(map[int64]string),
	}

	pw := worker.NewPhotoWorker(qRepo, store)
	processed := pw.ProcessBatch(context.Background())
	if processed != 1 || qRepo.jobs[1].Status != "done" {
		t.Fatalf("expected 1 completed photo job, got processed=%d status=%s err=%s", processed, qRepo.jobs[1].Status, qRepo.jobs[1].ErrorMessage)
	}
	finalFile := qRepo.finalBukti[77]
	if finalFile != "2026-07-05_BSU-Patriot_abc123.jpg" {
		t.Fatalf("expected .jpg final filename, got %q", finalFile)
	}
	// Verify compressed image dimensions <= 1600 and bytes <= 1MB
	compressedBytes, err := os.ReadFile(filepath.Join(cfg.PublicUploadsDir, "bukti", finalFile))
	if err != nil {
		t.Fatalf("compressed file missing: %v", err)
	}
	if len(compressedBytes) > worker.PhotoMaxBytes {
		t.Fatalf("compressed size %d exceeds %d", len(compressedBytes), worker.PhotoMaxBytes)
	}
	imgCfg, _, err := image.DecodeConfig(bytes.NewReader(compressedBytes))
	if err != nil || imgCfg.Width > worker.PhotoMaxDimension || imgCfg.Height > worker.PhotoMaxDimension {
		t.Fatalf("expected compressed dims <= 1600, got %dx%d err=%v", imgCfg.Width, imgCfg.Height, err)
	}
	// Raw pending file must be deleted after completion
	if _, err := os.Stat(filepath.Join(cfg.WritableDir, "bukti", "pending", rawFilename)); !os.IsNotExist(err) {
		t.Fatal("expected raw pending file to be deleted after compression")
	}
}

func TestPublicStatsSeparates2026And2027(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock init: %v", err)
	}
	defer sqlDB.Close()

	repo := repository.NewMySQLPublicStatsRepo(sqlDB)

	expectCommonQueries := func(expectRolling12 bool) {
		mock.ExpectQuery("SELECT").WillReturnRows(
			sqlmock.NewRows([]string{"c1", "c2", "c3", "c4", "c5", "c6", "c7"}).AddRow(10, 8, 4, 12, 12, 27, 500),
		)
		mock.ExpectQuery("SELECT YEAR\\(tgl_penimbangan\\) AS tahun").WillReturnRows(
			sqlmock.NewRows([]string{"tahun", "total_kg"}).
				AddRow(2026, 1500.5).
				AddRow(2027, 320.25),
		)
		mock.ExpectQuery("SELECT YEAR\\(tgl_penimbangan\\), MONTH\\(tgl_penimbangan\\)").WillReturnRows(
			sqlmock.NewRows([]string{"y", "m", "cnt"}).
				AddRow(2026, 7, 12).
				AddRow(2026, 12, 15).
				AddRow(2027, 1, 6),
		)
		mock.ExpectQuery("SELECT\\s+YEAR\\(t\\.tgl_penimbangan\\) AS tahun").WillReturnRows(
			sqlmock.NewRows([]string{"tahun", "kategori", "total_kg"}).
				AddRow(2026, "organik", 500.0).
				AddRow(2026, "daur_ulang", 1000.5).
				AddRow(2027, "organik", 120.25).
				AddRow(2027, "daur_ulang", 200.0),
		)
		if expectRolling12 {
			mock.ExpectQuery("SELECT YEAR\\(tgl_penimbangan\\), MONTH\\(tgl_penimbangan\\)").WillReturnRows(
				sqlmock.NewRows([]string{"y", "m", "cnt"}).
					AddRow(2026, 12, 15).
					AddRow(2027, 1, 6),
			)
		}
	}

	// 1. Default (all years): exposes separated pemilahan_sampah_per_tahun & bsu_aktif_bulanan_per_tahun
	expectCommonQueries(true)
	allStats, err := repo.ComputePublicStatsForYear(context.Background(), 0)
	if err != nil {
		t.Fatalf("ComputePublicStatsForYear(0): %v", err)
	}
	if len(allStats.DaftarTahun) != 2 || allStats.DaftarTahun[0] != 2026 || allStats.DaftarTahun[1] != 2027 {
		t.Fatalf("unexpected daftar_tahun: %+v", allStats.DaftarTahun)
	}
	if len(allStats.PemilahanSampahPerTahun) != 2 ||
		allStats.PemilahanSampahPerTahun[0].Tahun != 2026 || allStats.PemilahanSampahPerTahun[0].TotalKg != 1500.5 ||
		allStats.PemilahanSampahPerTahun[1].Tahun != 2027 || allStats.PemilahanSampahPerTahun[1].TotalKg != 320.25 {
		t.Fatalf("2026 & 2027 pemilahan leaked/merged: %+v", allStats.PemilahanSampahPerTahun)
	}
	if len(allStats.BSUAktifBulananPerTahun) != 2 ||
		allStats.BSUAktifBulananPerTahun[0].Tahun != 2026 || len(allStats.BSUAktifBulananPerTahun[0].Bulanan) != 12 ||
		allStats.BSUAktifBulananPerTahun[0].Bulanan[11].JumlahBSUAktif != 15 {
		t.Fatalf("unexpected 2026 monthly series: %+v", allStats.BSUAktifBulananPerTahun)
	}
	if allStats.BSUAktifBulananPerTahun[1].Tahun != 2027 || len(allStats.BSUAktifBulananPerTahun[1].Bulanan) != 12 ||
		allStats.BSUAktifBulananPerTahun[1].Bulanan[0].JumlahBSUAktif != 6 {
		t.Fatalf("unexpected 2027 monthly series: %+v", allStats.BSUAktifBulananPerTahun)
	}

	// 2. Filtered to ?tahun=2026: zero 2027 data mixed in!
	expectCommonQueries(false)
	s2026, err := repo.ComputePublicStatsForYear(context.Background(), 2026)
	if err != nil {
		t.Fatalf("ComputePublicStatsForYear(2026): %v", err)
	}
	if s2026.Tahun == nil || *s2026.Tahun != 2026 || s2026.TotalReduksiKg != 1500.5 || s2026.PemilahanSampah.TotalKg != 1500.5 {
		t.Fatalf("expected strictly 2026 stats, got %+v", s2026)
	}
	for _, b := range s2026.BSUAktifBulanan {
		if b.Tahun != 2026 {
			t.Fatalf("found non-2026 month in ?tahun=2026 response: %+v", b)
		}
	}

	// 3. Filtered to ?tahun=2027: zero 2026 data mixed in!
	expectCommonQueries(false)
	s2027, err := repo.ComputePublicStatsForYear(context.Background(), 2027)
	if err != nil {
		t.Fatalf("ComputePublicStatsForYear(2027): %v", err)
	}
	if s2027.Tahun == nil || *s2027.Tahun != 2027 || s2027.TotalReduksiKg != 320.25 || s2027.PemilahanSampah.TotalKg != 320.25 {
		t.Fatalf("expected strictly 2027 stats, got %+v", s2027)
	}
	for _, b := range s2027.BSUAktifBulanan {
		if b.Tahun != 2027 {
			t.Fatalf("found non-2027 month in ?tahun=2027 response: %+v", b)
		}
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
