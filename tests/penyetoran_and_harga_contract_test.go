package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/storage"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
)

type memHargaRepo struct {
	prices map[int64]map[string]int
}

func newMemHargaRepo() *memHargaRepo { return &memHargaRepo{prices: make(map[int64]map[string]int)} }

func (r *memHargaRepo) GetLatestPrices(_ context.Context, bsuID int64, _ string) (map[string]int, error) {
	if m, ok := r.prices[bsuID]; ok {
		return m, nil
	}
	return map[string]int{}, nil
}
func (r *memHargaRepo) GetEffectivePricesWithFallback(ctx context.Context, bsuID int64, tgl string) (map[string]int, error) {
	return r.GetLatestPrices(ctx, bsuID, tgl)
}
func (r *memHargaRepo) UpsertTodayPrices(_ context.Context, bsuID int64, _ string, prices map[string]int) error {
	if r.prices[bsuID] == nil {
		r.prices[bsuID] = make(map[string]int)
	}
	for k, v := range prices {
		r.prices[bsuID][k] = v
	}
	return nil
}

type memLaporanRepo struct {
	bsus       map[int64]domain.BSUWilayah
	lapaks     map[int64]domain.LapakWilayah
	produks    []domain.Produk
	headers    map[int64]domain.PenimbanganHeader
	details    map[int64][]domain.PenimbanganDetailItem
	photoJobs  []domain.PhotoCompressJob
	nextID     int64
}

func (r *memLaporanRepo) FindBSUWithWilayah(_ context.Context, id int64) (*domain.BSUWilayah, error) {
	if b, ok := r.bsus[id]; ok {
		return &b, nil
	}
	return nil, nil
}
func (r *memLaporanRepo) FindLapakWithWilayah(_ context.Context, id int64) (*domain.LapakWilayah, error) {
	if l, ok := r.lapaks[id]; ok {
		return &l, nil
	}
	return nil, nil
}
func (r *memLaporanRepo) BSUExists(_ context.Context, id int64) (bool, error) {
	_, ok := r.bsus[id]
	return ok, nil
}
func (r *memLaporanRepo) ListAllProduk(context.Context) ([]domain.Produk, error) { return r.produks, nil }
func (r *memLaporanRepo) CreateLaporanTx(_ context.Context, in repository.CreateLaporanTxInput) (int64, error) {
	r.nextID++
	id := r.nextID
	var totalB, totalN float64
	lapName := r.lapaks[in.IDLapak].NamaLapak
	lapID := in.IDLapak
	prodByID := make(map[int64]domain.Produk)
	for _, p := range r.produks {
		prodByID[p.ID] = p
	}
	var savedDetails []domain.PenimbanganDetailItem
	for _, d := range in.Details {
		totalB += d.Berat
		totalN += d.SubtotalHarga
		p := prodByID[d.IDProduk]
		d.IDPenimbangan = id
		d.NamaSampah = p.NamaSampah
		d.JenisSampah = p.JenisSampah
		d.TipeSampah = p.TipeSampah
		savedDetails = append(savedDetails, d)
	}
	nasabah := 50
	if in.UpdateNasabah != nil {
		nasabah = *in.UpdateNasabah
	}
	r.headers[id] = domain.PenimbanganHeader{
		ID: id, IDUser: in.IDUser, IDLapak: &lapID, NamaBSU: r.bsus[in.IDUser].NamaBSU,
		Alamat: "Jl. Patriot 1", NamaKecamatan: r.bsus[in.IDUser].NamaKecamatan, NamaKelurahan: "Jaka Sampurna",
		TglPenimbangan: in.TglPenimbangan, TotalBeratAll: totalB, TotalTabunganAll: totalN,
		JumlahNasabah: nasabah, NasabahSetor: in.NasabahSetor, NamaLapak: &lapName,
	}
	r.details[id] = savedDetails
	if in.RawPhotoName != nil {
		r.photoJobs = append(r.photoJobs, domain.PhotoCompressJob{ID: int64(len(r.photoJobs) + 1), IDPenimbangan: id, RawFilename: *in.RawPhotoName, Status: "pending"})
	}
	return id, nil
}
func (r *memLaporanRepo) ListLaporanByBSU(_ context.Context, bsuID int64) ([]domain.PenimbanganHeader, error) {
	var out []domain.PenimbanganHeader
	for _, h := range r.headers {
		if h.IDUser == bsuID {
			out = append(out, h)
		}
	}
	return out, nil
}
func (r *memLaporanRepo) FindLaporanForBSU(_ context.Context, id, bsuID int64) (*domain.PenimbanganHeader, error) {
	if h, ok := r.headers[id]; ok && h.IDUser == bsuID {
		return &h, nil
	}
	return nil, nil
}
func (r *memLaporanRepo) ListDetailsByPenimbangan(_ context.Context, id int64) ([]domain.PenimbanganDetailItem, error) {
	return r.details[id], nil
}

func TestHargaAndLaporanFlutterContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BaseURL:          "http://localhost:8080",
		JWTSecret:        "w2-laporan-secret",
		PublicUploadsDir: tmpDir + "/uploads",
		WritableDir:      tmpDir + "/writable",
	}
	store, _ := storage.NewHybridStorage(cfg)
	tok := makeTestJWT(cfg.JWTSecret, 10)
	bsuAuth := newMemBSUAuthRepo(&domain.BSU{ID: 10, IsActive: 1, Token: &tok})
	hargaRepo := newMemHargaRepo()
	lapRepo := &memLaporanRepo{
		bsus: map[int64]domain.BSUWilayah{
			10: {ID: 10, NamaBSU: "BSU Patriot 10", NamaKecamatan: "Bekasi Barat"},
		},
		lapaks: map[int64]domain.LapakWilayah{
			20: {ID: 20, NamaLapak: "Lapak Barat", Domisili: "Bekasi Barat"},
			21: {ID: 21, NamaLapak: "Lapak Timur", Domisili: "Bekasi Timur"},
		},
		produks: []domain.Produk{
			{ID: 1, JenisSampah: "Organik", TipeSampah: "Organik", NamaSampah: "Sisa Makanan"},
			{ID: 2, JenisSampah: "Anorganik", TipeSampah: "PLASTIK", NamaSampah: "Botol Bersih"},
			{ID: 3, JenisSampah: "Anorganik", TipeSampah: "KERTAS", NamaSampah: "Kardus"},
		},
		headers: make(map[int64]domain.PenimbanganHeader),
		details: make(map[int64][]domain.PenimbanganDetailItem),
	}

	r := router.New(router.Dependencies{
		Cfg:           cfg,
		BSUAuthRepo:   bsuAuth,
		MobileHarga:   apiHandler.NewHargaHandler(service.NewHargaService(hargaRepo)),
		MobileLaporan: apiHandler.NewLaporanHandler(service.NewLaporanService(lapRepo, hargaRepo, store)),
	})

	// 1. GET /api/harga when empty MUST return "{}" (JSON Object, NOT "[]")
	reqEmpty := httptest.NewRequest(http.MethodGet, "/api/harga?id_bsu=10", nil)
	reqEmpty.Header.Set("Authorization", "Bearer "+tok)
	wEmpty := httptest.NewRecorder()
	r.ServeHTTP(wEmpty, reqEmpty)
	if wEmpty.Code != http.StatusOK || strings.TrimSpace(wEmpty.Body.String()) != "{}" {
		t.Fatalf("expected 200 '{}', got %d %q", wEmpty.Code, wEmpty.Body.String())
	}

	// 2. POST /api/harga MUST return HTTP 201 (Flutter checks statusCode == 201)
	hargaBody, _ := json.Marshal(map[string]any{
		"id_bsu": 10,
		"harga":  map[string]int{"Sisa Makanan": 500, "Botol Bersih": 3000},
	})
	reqH := httptest.NewRequest(http.MethodPost, "/api/harga", bytes.NewReader(hargaBody))
	reqH.Header.Set("Content-Type", "application/json")
	reqH.Header.Set("Authorization", "Bearer "+tok)
	wH := httptest.NewRecorder()
	r.ServeHTTP(wH, reqH)
	if wH.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for POST /api/harga, got %d body=%s", wH.Code, wH.Body.String())
	}

	// Helper for multipart POST /api/laporan
	postLaporan := func(payload map[string]any, withJPEG bool) *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		jBytes, _ := json.Marshal(payload)
		_ = mw.WriteField("data_laporan", string(jBytes))
		if withJPEG {
			img := image.NewRGBA(image.Rect(0, 0, 120, 90))
			var jpg bytes.Buffer
			_ = jpeg.Encode(&jpg, img, nil)
			part, _ := mw.CreateFormFile("bukti_foto", "bukti.jpg")
			_, _ = part.Write(jpg.Bytes())
		}
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/laporan", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 3. Different kecamatan lapak (#21 Bekasi Timur vs BSU Bekasi Barat) -> 422!
	wDiff := postLaporan(map[string]any{
		"id_user": 10, "id_lapak": 21, "tanggal": "2026-07-05",
		"organik": map[string]any{"Sisa Makanan": map[string]any{"berat": 10.0}},
	}, false)
	if wDiff.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for cross-kecamatan lapak, got %d body=%s", wDiff.Code, wDiff.Body.String())
	}

	// 4. Valid submission with JPEG photo -> 201 + server recalc + photo_compress_jobs enqueued!
	wOk := postLaporan(map[string]any{
		"id_user": 10, "id_lapak": 20, "tanggal": "2026-07-05",
		"nasabah": 60, "nasabah_setor": 15,
		"organik":   map[string]any{"Sisa Makanan": map[string]any{"berat": 10.0}},
		"anorganik": map[string]any{"Plastik": map[string]any{"Botol Bersih": 5.5}},
	}, true)
	if wOk.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for POST /api/laporan, got %d body=%s", wOk.Code, wOk.Body.String())
	}
	if len(lapRepo.photoJobs) != 1 || lapRepo.headers[1].TotalBeratAll != 15.5 || lapRepo.headers[1].TotalTabunganAll != (10.0*500+5.5*3000) {
		t.Fatalf("unexpected saved laporan or photo job: header=%+v jobs=%+v", lapRepo.headers[1], lapRepo.photoJobs)
	}

	// 5. GET /api/laporan?id_user=10 formats tanggal as j-n-Y ("5-7-2026")
	reqList := httptest.NewRequest(http.MethodGet, "/api/laporan?id_user=10", nil)
	reqList.Header.Set("Authorization", "Bearer "+tok)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 list laporan, got %d", wList.Code)
	}
	var listResp []domain.MobileLaporanListItem
	_ = json.Unmarshal(wList.Body.Bytes(), &listResp)
	if len(listResp) != 1 || listResp[0].Tanggal != "5-7-2026" {
		t.Fatalf("expected tanggal '5-7-2026', got %+v", listResp)
	}

	// 6. GET /api/laporan/1 includes ALL master products (including 0-weight Kardus)
	reqShow := httptest.NewRequest(http.MethodGet, "/api/laporan/1", nil)
	reqShow.Header.Set("Authorization", "Bearer "+tok)
	wShow := httptest.NewRecorder()
	r.ServeHTTP(wShow, reqShow)
	if wShow.Code != http.StatusOK {
		t.Fatalf("expected 200 show laporan, got %d", wShow.Code)
	}
	var det domain.MobileLaporanDetail
	_ = json.Unmarshal(wShow.Body.Bytes(), &det)
	if _, hasKardus := det.Anorganik["Kertas"]["Kardus"]; !hasKardus {
		t.Fatalf("expected 0-weight master item Kardus in breakdown, got %+v", det.Anorganik)
	}
	if det.TotalNilai != 21500 {
		t.Fatalf("expected total_nilai=21500, got %v", det.TotalNilai)
	}

	// 7. GET /api/laporan/1/pdf returns valid PDF bytes starting with %PDF-
	reqPdf := httptest.NewRequest(http.MethodGet, "/api/laporan/1/pdf", nil)
	reqPdf.Header.Set("Authorization", "Bearer "+tok)
	wPdf := httptest.NewRecorder()
	r.ServeHTTP(wPdf, reqPdf)
	if wPdf.Code != http.StatusOK || !strings.HasPrefix(wPdf.Body.String(), "%PDF-") {
		t.Fatalf("expected valid PDF binary, got code=%d ct=%s prefix=%q",
			wPdf.Code, wPdf.Header().Get("Content-Type"), wPdf.Body.String()[:min(10, wPdf.Body.Len())])
	}
}

func TestMySQLHargaRepoBatchedUpsert(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock init: %v", err)
	}
	defer sqlDB.Close()

	repo := repository.NewMySQLHargaRepo(sqlDB)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, COALESCE\\(nama_sampah, ''\\) FROM m_produk").WillReturnRows(
		sqlmock.NewRows([]string{"id", "nama_sampah"}).
			AddRow(5, "Sisa Makanan").
			AddRow(8, "Botol Bersih").
			AddRow(18, "Injek/Mainan").
			AddRow(21, "HDPE").
			AddRow(23, "Kardus").
			AddRow(99, ""), // empty/coalesced NULL nama_sampah skipped cleanly
	)
	mock.ExpectQuery("SELECT id_produk, DATE_FORMAT\\(berlaku_dari").WillReturnRows(
		sqlmock.NewRows([]string{"id_produk", "tgl"}).
			AddRow(5, "2027-01-01"), // Sisa Makanan already exists today -> UPDATE; rest -> batch INSERT
	)
	mock.ExpectExec("UPDATE m_harga SET harga = CASE id_produk").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO m_harga \\(id_bsu, id_produk, harga, berlaku_dari\\)").WillReturnResult(sqlmock.NewResult(1, 4))
	mock.ExpectCommit()

	err = repo.UpsertTodayPrices(context.Background(), 10, "2027-01-01", map[string]int{
		"Sisa Makanan":         750,
		"Botol Bersih (PET A)": 3200, // Flutter label maps to legacy "Botol Bersih"
		"Injek / Mainan":       1200, // spaced slash matches "Injek/Mainan"
		"Hdpe":                 3500, // lowercase/mixed case matches "HDPE"
		"Kardus":               2000,
		"Unknown Item":         9999, // ignored cleanly when other items matched
	})
	if err != nil {
		t.Fatalf("UpsertTodayPrices batched failed: %v", err)
	}

	// Verify GetLatestPrices scans both int and DECIMAL strings cleanly AND emits Flutter aliases
	mock.ExpectQuery("SELECT COALESCE\\(p\\.nama_sampah, ''\\), h\\.harga").WillReturnRows(
		sqlmock.NewRows([]string{"nama_sampah", "harga"}).
			AddRow("Botol Bersih", "3200.00").
			AddRow("Injek/Mainan", 1200).
			AddRow("HDPE", 3500),
	)
	got, err := repo.GetLatestPrices(context.Background(), 10, "2027-01-01")
	if err != nil {
		t.Fatalf("GetLatestPrices failed: %v", err)
	}
	if got["Botol Bersih"] != 3200 || got["Botol Bersih (PET A)"] != 3200 ||
		got["Injek/Mainan"] != 1200 || got["Injek / Mainan"] != 1200 ||
		got["HDPE"] != 3500 || got["Hdpe"] != 3500 {
		t.Fatalf("expected canonical + Flutter alias prices, got %+v", got)
	}

	// Verify submitting ONLY unmatched product names returns UnmatchedProdukError (no silent 201)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, COALESCE\\(nama_sampah, ''\\) FROM m_produk").WillReturnRows(
		sqlmock.NewRows([]string{"id", "nama_sampah"}).AddRow(5, "Sisa Makanan"),
	)
	mock.ExpectRollback()
	if err := repo.UpsertTodayPrices(context.Background(), 10, "2027-01-01", map[string]int{"Tidak Ada": 500}); err == nil {
		t.Fatalf("expected UnmatchedProdukError when 0 submitted items match m_produk")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}

func TestMobileAPICORSPreflightForLocalhostFlutterWeb(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		BaseURL:            "https://akun.bsi-patriot.id",
		JWTSecret:          "cors-test-secret",
		CORSAllowedOrigins: []string{"https://bsi-patriot.id"},
	}
	tok := makeTestJWT(cfg.JWTSecret, 10)
	bsuAuth := newMemBSUAuthRepo(&domain.BSU{ID: 10, IsActive: 1, Token: &tok})
	hargaRepo := newMemHargaRepo()

	r := router.New(router.Dependencies{
		Cfg:         cfg,
		BSUAuthRepo: bsuAuth,
		MobileHarga: apiHandler.NewHargaHandler(service.NewHargaService(hargaRepo)),
	})

	origin := "http://localhost:50528"

	// 1. Preflight OPTIONS /api/harga and /api/login must return 204 with CORS headers
	for _, p := range []string{"/api/login", "/api/harga", "/api/banner"} {
		req := httptest.NewRequest(http.MethodOptions, p, nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("OPTIONS %s expected 204, got %d", p, w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Fatalf("OPTIONS %s expected ACAO %q, got %q", p, origin, got)
		}
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Fatalf("OPTIONS %s missing Authorization in ACAH: %q", p, w.Header().Get("Access-Control-Allow-Headers"))
		}
	}

	// 2. Actual POST /api/harga from Flutter Web origin returns 201 + ACAO header
	body, _ := json.Marshal(map[string]any{
		"id_bsu": 10,
		"harga":  map[string]int{"Sisa Makanan": 1500},
	})
	reqPost := httptest.NewRequest(http.MethodPost, "/api/harga", bytes.NewReader(body))
	reqPost.Header.Set("Origin", origin)
	reqPost.Header.Set("Content-Type", "application/json")
	reqPost.Header.Set("Authorization", "Bearer "+tok)
	wPost := httptest.NewRecorder()
	r.ServeHTTP(wPost, reqPost)
	if wPost.Code != http.StatusCreated {
		t.Fatalf("POST /api/harga expected 201, got %d body=%s", wPost.Code, wPost.Body.String())
	}
	if got := wPost.Header().Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("POST /api/harga expected ACAO %q, got %q", origin, got)
	}

	// 3. /api/public/* preflight MUST still reject unknown localhost origin (no ACAO)
	reqPub := httptest.NewRequest(http.MethodOptions, "/api/public/stats", nil)
	reqPub.Header.Set("Origin", origin)
	wPub := httptest.NewRecorder()
	r.ServeHTTP(wPub, reqPub)
	if got := wPub.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("OPTIONS /api/public/stats should not allow localhost origin, got %q", got)
	}
}
