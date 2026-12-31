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
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/worker"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// threadSafePhotoQueueRepo simulates MySQL atomic UPDATE ... WHERE id=? AND status='pending'
// under concurrent multi-replica workers.
type threadSafePhotoQueueRepo struct {
	mu         sync.Mutex
	jobs       map[int64]*domain.PhotoCompressJob
	finalBukti map[int64]string
	claimCount atomic.Int32
}

func (r *threadSafePhotoQueueRepo) RecoverStaleProcessing(context.Context, time.Duration) (int64, error) {
	return 0, nil
}
func (r *threadSafePhotoQueueRepo) FetchPending(_ context.Context, limit int) ([]domain.PhotoCompressJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.PhotoCompressJob
	for _, j := range r.jobs {
		if j.Status == "pending" && len(out) < limit {
			out = append(out, *j)
		}
	}
	return out, nil
}
func (r *threadSafePhotoQueueRepo) ClaimJob(_ context.Context, id int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok || j.Status != "pending" {
		return false, nil
	}
	j.Status = "processing"
	r.claimCount.Add(1)
	return true, nil
}
func (r *threadSafePhotoQueueRepo) CompleteJob(_ context.Context, jobID, idPenimbangan int64, finalFilename string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs[jobID].Status = "done"
	r.finalBukti[idPenimbangan] = finalFilename
	return nil
}
func (r *threadSafePhotoQueueRepo) RecordFailure(_ context.Context, jobID int64, attempts int, permanent bool, errMsg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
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

// TestVerifyPricingAndRecalcAccuracy validates REQ-05 & REQ-06 calculation accuracy:
// server-side pricing overrides client-supplied totals, and correction add/update/delete
// keeps header totals strictly synchronized with detail rows.
func TestVerifyPricingAndRecalcAccuracy(t *testing.T) {
	ctx := context.Background()
	hargaRepo := newMemHargaRepo()
	hargaRepo.prices[20] = map[string]int{
		"Botol PET": 3500,
		"Kardus":    1800,
	}
	lapRepo := &memLaporanRepo{
		bsus: map[int64]domain.BSUWilayah{
			20: {ID: 20, NamaBSU: "BSU Akurasi", NamaKecamatan: "Bekasi Selatan"},
		},
		lapaks: map[int64]domain.LapakWilayah{
			5: {ID: 5, NamaLapak: "Lapak Selatan", Domisili: "Bekasi Selatan"},
		},
		produks: []domain.Produk{
			{ID: 1, JenisSampah: "Anorganik", TipeSampah: "Plastik", NamaSampah: "Botol PET"},
			{ID: 2, JenisSampah: "Anorganik", TipeSampah: "Kertas", NamaSampah: "Kardus"},
		},
		headers: make(map[int64]domain.PenimbanganHeader),
		details: make(map[int64][]domain.PenimbanganDetailItem),
	}

	tmpDir := t.TempDir()
	store, err := storage.NewHybridStorage(&config.Config{
		PublicUploadsDir: filepath.Join(tmpDir, "uploads"),
		WritableDir:      filepath.Join(tmpDir, "writable"),
	})
	if err != nil {
		t.Fatalf("storage init: %v", err)
	}

	lapSvc := service.NewLaporanService(lapRepo, hargaRepo, store)
	// Client tries to spoof inflated total (999999); server MUST recalculate strictly from m_harga.
	rawPayload := `{
		"id_user": 20,
		"id_lapak": 5,
		"tanggal": "2026-07-20",
		"total": 999999,
		"nasabah": 15,
		"nasabah_setor": 7,
		"organik": {},
		"anorganik": {
			"Plastik": {"Botol PET": 2.5},
			"Kertas": {"Kardus": 4.0}
		}
	}`
	id, msg, err := lapSvc.Create(ctx, 20, rawPayload, nil)
	if err != nil {
		t.Fatalf("Create laporan failed: %v (%s)", err, msg)
	}
	saved := lapRepo.headers[id]
	if saved.TotalBeratAll != 6.5 || saved.TotalTabunganAll != 15950 {
		t.Fatalf("expected server-recalculated (6.5 kg, Rp 15950), got (%v, %v)", saved.TotalBeratAll, saved.TotalTabunganAll)
	}

	// Verify correction add/update/delete transactional recalculation consistency
	lapakID := int64(5)
	corrRepo := &memCorrectionRepo{
		headers: map[int64]*domain.PenimbanganHeader{
			id: {ID: id, IDUser: 20, IDLapak: &lapakID, TglPenimbangan: "2026-07-20", TotalBeratAll: 6.5, TotalTabunganAll: 15950},
		},
		details: map[int64]*domain.PenimbanganDetailItem{
			1: {ID: 1, IDPenimbangan: id, IDProduk: 1, Berat: 2.5, HargaSaatIni: 3500, SubtotalHarga: 8750},
			2: {ID: 2, IDPenimbangan: id, IDProduk: 2, Berat: 4.0, HargaSaatIni: 1800, SubtotalHarga: 7200},
		},
		lapaks:  map[int64][]repository.LapakOption{20: {{ID: 5, NamaLapak: "Lapak Selatan"}}},
		produks: map[int64]bool{1: true, 2: true, 3: true},
		nextID:  3,
	}
	corrSvc := service.NewPenyetoranCorrectionService(corrRepo, store)

	// Duplicate product guard (product 1 already exists in this event)
	if _, err := corrSvc.AddDetail(ctx, id, 1, 1.0, 3500); err == nil {
		t.Fatalf("expected duplicate product guard to reject adding product 1 twice")
	}
	// Add product 3: 3.0 kg * 2000 = 6000 -> total 9.5 kg, Rp 21950
	if _, err := corrSvc.AddDetail(ctx, id, 3, 3.0, 2000); err != nil {
		t.Fatalf("AddDetail product 3 failed: %v", err)
	}
	newDetID := corrRepo.nextID
	if corrRepo.headers[id].TotalBeratAll != 9.5 || corrRepo.headers[id].TotalTabunganAll != 21950 {
		t.Fatalf("expected (9.5, 21950) after add, got (%v, %v)", corrRepo.headers[id].TotalBeratAll, corrRepo.headers[id].TotalTabunganAll)
	}
	// Delete product 3 -> back to (6.5, 15950)
	if _, err := corrSvc.DeleteDetail(ctx, newDetID); err != nil {
		t.Fatalf("DeleteDetail failed: %v", err)
	}
	if corrRepo.headers[id].TotalBeratAll != 6.5 || corrRepo.headers[id].TotalTabunganAll != 15950 {
		t.Fatalf("expected (6.5, 15950) after delete, got (%v, %v)", corrRepo.headers[id].TotalBeratAll, corrRepo.headers[id].TotalTabunganAll)
	}
}

// TestVerifyIdempotencyAndConcurrentWorkerSafety validates REQ-05 & REQ-07:
// 1) 8 concurrent photo workers racing on 1 job -> exactly 1 atomic claim (zero duplicate work).
// 2) Corrupt/missing raw photo retries bounded by PhotoMaxAttempts=3 -> permanent failed state.
// 3) PDF export replay deduplication reuses completed job within 24h; guards 0 & >2000 rows.
func TestVerifyIdempotencyAndConcurrentWorkerSafety(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	store, err := storage.NewHybridStorage(&config.Config{
		PublicUploadsDir: filepath.Join(tmpDir, "uploads"),
		WritableDir:      filepath.Join(tmpDir, "writable"),
	})
	if err != nil {
		t.Fatalf("storage init: %v", err)
	}

	// Upload 1 valid image into pending storage
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for y := 0; y < 900; y += 10 {
		for x := 0; x < 1200; x += 10 {
			img.Set(x, y, color.RGBA{R: 40, G: 160, B: 80, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	_ = jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 90})
	rawName := "2026-07-20_BSU-Race_abc123.jpg"
	if err := store.UploadObject(ctx, "bukti/pending/"+rawName, jpgBuf.Bytes(), "image/jpeg"); err != nil {
		t.Fatalf("UploadObject: %v", err)
	}

	photoRepo := &threadSafePhotoQueueRepo{
		jobs: map[int64]*domain.PhotoCompressJob{
			1: {ID: 1, IDPenimbangan: 77, RawFilename: rawName, Status: "pending"},
		},
		finalBukti: make(map[int64]string),
	}

	// 8 concurrent worker goroutines race to process the single job
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := worker.NewPhotoWorker(photoRepo, store)
			w.ProcessBatch(ctx)
		}()
	}
	wg.Wait()

	if got := photoRepo.claimCount.Load(); got != 1 {
		t.Fatalf("expected atomic ClaimJob to allow exactly 1 worker, got %d claims", got)
	}
	if photoRepo.jobs[1].Status != "done" || photoRepo.finalBukti[77] != rawName {
		t.Fatalf("expected job 1 completed cleanly, got status=%s bukti=%s", photoRepo.jobs[1].Status, photoRepo.finalBukti[77])
	}

	// Bounded retry check: missing raw object fails cleanly after PhotoMaxAttempts (3) with no infinite loop
	photoRepo.jobs[2] = &domain.PhotoCompressJob{
		ID: 2, IDPenimbangan: 88, RawFilename: "nonexistent-raw.jpg", Status: "pending",
	}
	pw := worker.NewPhotoWorker(photoRepo, store)
	for round := 0; round < 5; round++ {
		pw.ProcessBatch(ctx)
	}
	if photoRepo.jobs[2].Status != "failed" || photoRepo.jobs[2].Attempts != worker.PhotoMaxAttempts {
		t.Fatalf("expected bounded failure after %d attempts, got status=%s attempts=%d",
			worker.PhotoMaxAttempts, photoRepo.jobs[2].Status, photoRepo.jobs[2].Attempts)
	}

	// PDF export idempotency + row bounds (>2000 & 0)
	repRepo := &stubReportRepo{rowCount: 2001}
	pdfQ := newMemPDFQueueRepo()
	pdfSvc := service.NewPDFExportService(repRepo, pdfQ)
	flt := repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"}

	if _, _, err := pdfSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "admin@bsip.id", flt); err != service.ErrExportUnprocessable {
		t.Fatalf("expected 422 ErrExportUnprocessable for 2001 rows, got %v", err)
	}
	repRepo.rowCount = 0
	if _, _, err := pdfSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "admin@bsip.id", flt); err != service.ErrExportUnprocessable {
		t.Fatalf("expected 422 ErrExportUnprocessable for 0 rows, got %v", err)
	}
	repRepo.rowCount = 15
	id1, _, err := pdfSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "admin@bsip.id", flt)
	if err != nil {
		t.Fatalf("QueueExport valid failed: %v", err)
	}
	// Mark done, then replay exact same request -> must deduplicate to same id1
	_ = pdfQ.CompleteJob(ctx, id1, "Laporan_Rekap_Kecamatan.pdf")
	id2, _, err := pdfSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "admin@bsip.id", flt)
	if err != nil || id2 != id1 {
		t.Fatalf("expected 24h replay dedup to return existing job id=%d, got id=%d err=%v", id1, id2, err)
	}
}

// TestVerifyRateLimitAntiIDORAndRoleMasking validates REQ-01, REQ-02, REQ-03, REQ-04, REQ-07, REQ-08:
// bounded brute-force lockouts (web + mobile), anti-IDOR across mobile endpoints, and Role 3 financial masking.
func TestVerifyRateLimitAntiIDORAndRoleMasking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		Env:                "test",
		BaseURL:            "http://localhost:8080",
		JWTSecret:          "eval-jwt-secret-key",
		CORSAllowedOrigins: []string{"https://bsi-patriot.id"},
		PublicAPIKey:       "eval-pub-key",
		Location:           config.LoadLocationWIB(),
	}
	memCache := cache.NewMemoryStore()
	sessMgr := session.NewManager(memCache, false)

	// Seed Web User (Role 3 for financial masking test + lockout test)
	pwHash, _ := bcrypt.GenerateFromPassword([]byte("SecretPass123!"), bcrypt.MinCost)
	uRepo := newMemUserRepo(&domain.User{
		ID: 30, NamaLengkap: "User BSU Web", Email: "user3@bsip.id", Password: string(pwHash), RoleID: domain.RoleUser, IsActive: 1,
	})
	loginSessRepo := newMemLoginSessRepo()
	otpRepo := newMemOTPRepo()
	resetRepo := newMemResetRepo()
	rbacRepo := &memRBACRepo{}

	// Seed Mobile BSU #10 & #11
	bsuRepo := newMemBSUAuthRepo(
		&domain.BSU{ID: 10, NamaBSU: "BSU Sepuluh", EmailBSU: "bsu10@bsip.id", Password: string(pwHash), IsActive: 1},
		&domain.BSU{ID: 11, NamaBSU: "BSU Sebelas", EmailBSU: "bsu11@bsip.id", Password: string(pwHash), IsActive: 1},
	)

	masterRepo := newMemMasterRepo()
	hargaRepo := newMemHargaRepo()
	lapRepo := &memLaporanRepo{}
	repRepo := &stubReportRepo{
		rowCount: 1,
		rows: []map[string]any{
			{"id": 1, "nama_bsu": "BSU Sepuluh", "total_berat_all": "10,00", "total_tabungan_all": "25.000"},
		},
	}

	tmpDir := t.TempDir()
	store, _ := storage.NewHybridStorage(&config.Config{
		PublicUploadsDir: filepath.Join(tmpDir, "uploads"),
		WritableDir:      filepath.Join(tmpDir, "writable"),
	})

	webAuthSvc := service.NewWebAuthService(cfg, uRepo, loginSessRepo, otpRepo, resetRepo, memCache, mailer.NewMemoryMailer())
	mobileAuthSvc := service.NewMobileAuthService(cfg, bsuRepo, memCache)

	engine := router.New(router.Dependencies{
		Cfg:           cfg,
		SessMgr:       sessMgr,
		LoginSessions: loginSessRepo,
		RBACRepo:      rbacRepo,
		BSUAuthRepo:   bsuRepo,
		Health:        apiHandler.NewHealthHandler(stubDBPinger{}, memCache),
		MobileAuth:    apiHandler.NewAuthHandler(mobileAuthSvc),
		MobileLapak:   apiHandler.NewLapakHandler(masterRepo),
		MobileHarga:   apiHandler.NewHargaHandler(service.NewHargaService(hargaRepo)),
		MobileLaporan: apiHandler.NewLaporanHandler(service.NewLaporanService(lapRepo, hargaRepo, store)),
		WebAuth:       webHandler.NewAuthHandler(webAuthSvc, sessMgr, uRepo, loginSessRepo),
		WebReports:    webHandler.NewReportHandler(repRepo),
	})

	// 1. CSRF check + Web Login Brute-Force Lockout (5 failed attempts -> 6th blocked without sending OTP)
	noCSRF := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=user3@bsip.id&password=Wrong"))
	noCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	noCSRFW := httptest.NewRecorder()
	engine.ServeHTTP(noCSRFW, noCSRF)
	if noCSRFW.Code != http.StatusForbidden {
		t.Fatalf("expected CSRF middleware to reject POST /login without token with 403, got %d", noCSRFW.Code)
	}

	getLoginW := httptest.NewRecorder()
	engine.ServeHTTP(getLoginW, httptest.NewRequest(http.MethodGet, "/login", nil))
	var csrfCookie *http.Cookie
	for _, ck := range getLoginW.Result().Cookies() {
		if ck.Name == "etos_csrf_cookie" {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatalf("expected GET /login to set etos_csrf_cookie")
	}

	for i := 1; i <= 6; i++ {
		form := url.Values{"email": {"user3@bsip.id"}, "password": {"WrongPass"}}
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-TOKEN", csrfCookie.Value)
		req.AddCookie(csrfCookie)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusFound {
			t.Fatalf("attempt %d: expected 302 redirect on failed web login, got %d", i, w.Code)
		}
	}
	// Even with correct password on attempt 7, lockout MUST block OTP generation
	form := url.Values{"email": {"user3@bsip.id"}, "password": {"SecretPass123!"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-TOKEN", csrfCookie.Value)
	req.AddCookie(csrfCookie)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("expected locked-out web login to redirect to /login (not /login/otp), got %q", loc)
	}

	// 2. Mobile Login + Anti-IDOR checks across /api/lapak, /api/harga, /api/laporan
	loginBody, _ := json.Marshal(map[string]string{"email_bsu": "bsu10@bsip.id", "password": "SecretPass123!"})
	lReq := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(loginBody))
	lReq.Header.Set("Content-Type", "application/json")
	lw := httptest.NewRecorder()
	engine.ServeHTTP(lw, lReq)
	if lw.Code != http.StatusOK {
		t.Fatalf("mobile login expected 200, got %d: %s", lw.Code, lw.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(lw.Body.Bytes(), &loginResp)

	for _, idorPath := range []string{"/api/lapak?id_user=11", "/api/harga?id_bsu=11", "/api/laporan?id_user=11"} {
		ir := httptest.NewRequest(http.MethodGet, idorPath, nil)
		ir.Header.Set("Authorization", "Bearer "+loginResp.Token)
		iw := httptest.NewRecorder()
		engine.ServeHTTP(iw, ir)
		if iw.Code != http.StatusForbidden {
			t.Fatalf("anti-IDOR check failed on %s: expected 403, got %d (%s)", idorPath, iw.Code, iw.Body.String())
		}
	}

	// 3. Role 3 financial masking on /dashboard/laporan/totalpenyetoran
	devUID, _ := loginSessRepo.Register(context.Background(), 30, "Chrome", "127.0.0.1")
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 30, Email: "user3@bsip.id", NamaLengkap: "User BSU Web", RoleID: domain.RoleUser, DeviceUID: devUID,
	})
	vr := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/totalpenyetoran", nil)
	for _, ck := range wInit.Result().Cookies() {
		vr.AddCookie(ck)
	}
	vw := httptest.NewRecorder()
	engine.ServeHTTP(vw, vr)
	if vw.Code != http.StatusOK || !strings.Contains(vw.Body.String(), `"can_see_finance":false`) {
		t.Fatalf("expected Role 3 can_see_finance=false on totalpenyetoran, got %d: %s", vw.Code, vw.Body.String())
	}
}
