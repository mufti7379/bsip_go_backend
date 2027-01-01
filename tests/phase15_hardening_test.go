package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"
	"bsip-backend/internal/worker"

	"encoding/json"
	"fmt"
	"net/url"

	"github.com/gin-gonic/gin"
)

func TestPhase15MetricsTrustedProxyAndFullSSRViews(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := &config.Config{
		Env:                "production",
		BaseURL:            "https://akun.bsi-patriot.id",
		JWTSecret:          "phase15-secret",
		CORSAllowedOrigins: []string{"https://bsi-patriot.id"},
		TrustedProxies:     []string{"127.0.0.1/32"},
		MetricsToken:       "prom-scrape-secret",
		PublicAssetsDir:    "../public/assets",
		PublicUploadsDir:   filepath.Join(tmpDir, "uploads"),
		WritableDir:        filepath.Join(tmpDir, "writable"),
		Location:           config.LoadLocationWIB(),
	}

	cacheStore := cache.NewMemoryStore()
	store, err := storage.NewHybridStorage(cfg)
	if err != nil {
		t.Fatalf("storage init: %v", err)
	}
	sessMgr := session.NewManager(cacheStore, false)
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init: %v", err)
	}
	metricsReg := middleware.NewMetricsRegistry()

	userRepo := newMemUserRepo(&domain.User{
		ID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, IsActive: 1,
	})
	sessRepo := newMemLoginSessRepo()
	uid, _ := sessRepo.Register(context.Background(), 1, "Chrome", "127.0.0.1")
	rbacRepo := &memRBACRepo{subMenuCount: 1}
	bsuAuthRepo := newMemBSUAuthRepo()
	masterRepo := newMemMasterRepo()
	hargaRepo := newMemHargaRepo()
	lapRepo := &memLaporanRepo{}
	dRepo := &stubDashboardRepo{}
	rRepo := &stubReportRepo{}
	qRepo := newMemPDFQueueRepo()

	engine := router.New(router.Dependencies{
		Cfg:                     cfg,
		SessMgr:                 sessMgr,
		LoginSessions:           sessRepo,
		RBACRepo:                rbacRepo,
		BSUAuthRepo:             bsuAuthRepo,
		WebRenderer:             tpl,
		Metrics:                 metricsReg,
		Health:                  apiHandler.NewHealthHandler(stubDBPinger{}, cacheStore),
		PublicStats:             apiHandler.NewPublicStatsHandler(&stubPublicStatsRepo{}, masterRepo, cacheStore, store),
		MobileAuth:              apiHandler.NewAuthHandler(service.NewMobileAuthService(cfg, bsuAuthRepo, cacheStore)),
		Heartbeat:               apiHandler.NewHeartbeatHandler(service.NewMobileAuthService(cfg, bsuAuthRepo, cacheStore)),
		MobileBSU:               apiHandler.NewBSUHandler(service.NewMasterService(cfg, masterRepo, mailer.NewMemoryMailer())),
		MobileLapak:             apiHandler.NewLapakHandler(masterRepo),
		MobileAgenda:            apiHandler.NewAgendaHandler(masterRepo),
		MobileHarga:             apiHandler.NewHargaHandler(service.NewHargaService(hargaRepo)),
		MobileLaporan:           apiHandler.NewLaporanHandler(service.NewLaporanService(lapRepo, hargaRepo, store)),
		WebAuth:                 webHandler.NewAuthHandler(service.NewWebAuthService(cfg, userRepo, sessRepo, newMemOTPRepo(), newMemResetRepo(), cacheStore, mailer.NewMemoryMailer()), sessMgr, userRepo, sessRepo),
		WebProfile:              webHandler.NewProfileHandler(userRepo, rbacRepo, sessRepo, sessMgr, store),
		WebSystem:               webHandler.NewSystemHandler(service.NewRBACService(rbacRepo, userRepo, sessRepo), rbacRepo, userRepo, sessMgr),
		WebBSU:                  webHandler.NewBSUHandler(service.NewMasterService(cfg, masterRepo, mailer.NewMemoryMailer()), masterRepo, sessMgr),
		WebBanner:               webHandler.NewBannerHandler(masterRepo, sessMgr, store),
		WebMasterPengguna:       webHandler.NewMasterPenggunaHandler(service.NewMasterService(cfg, masterRepo, mailer.NewMemoryMailer()), service.NewRBACService(rbacRepo, userRepo, sessRepo), masterRepo, sessMgr),
		WebPeta:                 webHandler.NewPetaHandler(masterRepo, sessMgr),
		WebDashboard:            webHandler.NewDashboardHandler(service.NewDashboardService(dRepo, cacheStore), rbacRepo, tpl),
		WebKalender:             webHandler.NewKalenderHandler(dRepo),
		WebReports:              webHandler.NewReportHandler(rRepo),
		WebPDFExport:            webHandler.NewPDFExportHandler(service.NewPDFExportService(rRepo, qRepo), store),
		WebPenyetoranCorrection: webHandler.NewPenyetoranCorrectionHandler(service.NewPenyetoranCorrectionService(&memCorrectionRepo{}, store)),
		WebImport:               webHandler.NewImportHandler(service.NewImportService(masterRepo, lapRepo, hargaRepo, userRepo, rbacRepo, &memImportInserter{}, cacheStore), masterRepo, lapRepo, rbacRepo, sessMgr),
	})

	// 1. Auth HTML pages (unauthenticated)
	for _, tc := range []struct {
		path   string
		status int
		marker string
	}{
		{"/login", http.StatusOK, "etos_csrf_token"},
		{"/forgot_password", http.StatusOK, "Reset Password"},
		{"/forbidden", http.StatusForbidden, "403"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != tc.status || !strings.Contains(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), tc.marker) {
			t.Fatalf("SSR check failed on %s: code=%d ct=%q body=%q", tc.path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}

	// Seed Super Admin session
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, DeviceUID: uid,
	})
	cookies := wInit.Result().Cookies()

	// 2. All authenticated Web Admin SSR HTML views
	adminPaths := []string{
		"/dashboard",
		"/dashboard/kalender",
		"/dashboard/peta",
		"/profile",
		"/profile/devices",
		"/manage/bsu",
		"/manage/banner",
		"/manage/pengguna/koorlap",
		"/manage/pengguna/pengurus",
		"/manage/pengguna/lapak",
		"/dashboard/laporan/totalpenyetoran",
		"/dashboard/laporan/jenis_sampah",
		"/dashboard/laporan/rekap_lapak",
		"/dashboard/laporan/rekap_bsu",
		"/dashboard/laporan/rekap_bsu_bulanan",
		"/dashboard/laporan/rekap_item_sampah_bsu",
		"/dashboard/laporan/rekap_rw",
		"/dashboard/laporan/rekap_kecamatan",
		"/system/role",
		"/system/menu",
		"/system/submenu",
		"/system/users",
	}
	for _, p := range adminPaths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		for _, ck := range cookies {
			req.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), "BSIP ETOS") {
			t.Fatalf("SSR admin view failed on %s: code=%d ct=%q", p, w.Code, w.Header().Get("Content-Type"))
		}
	}

	// 3. Content negotiation check: AJAX request on /manage/bsu still returns JSON
	ajaxReq := httptest.NewRequest(http.MethodGet, "/manage/bsu", nil)
	ajaxReq.Header.Set("Accept", "text/html")
	ajaxReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range cookies {
		ajaxReq.AddCookie(ck)
	}
	ajaxW := httptest.NewRecorder()
	engine.ServeHTTP(ajaxW, ajaxReq)
	if ajaxW.Code != http.StatusOK || !strings.Contains(ajaxW.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected AJAX content negotiation JSON on /manage/bsu, got code=%d ct=%q", ajaxW.Code, ajaxW.Header().Get("Content-Type"))
	}

	// 4. Prometheus /metrics endpoint guard & exposition format
	mNoTok := httptest.NewRecorder()
	engine.ServeHTTP(mNoTok, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if mNoTok.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /metrics without token, got %d", mNoTok.Code)
	}
	mReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer prom-scrape-secret")
	mW := httptest.NewRecorder()
	engine.ServeHTTP(mW, mReq)
	body := mW.Body.String()
	if mW.Code != http.StatusOK ||
		!strings.Contains(body, "bsip_process_uptime_seconds") ||
		!strings.Contains(body, `bsip_http_requests_total{tier="web",route="GET /dashboard",status="200"} 1`) ||
		!strings.Contains(body, "bsip_http_request_duration_seconds_sum") {
		t.Fatalf("unexpected /metrics output (%d):\n%s", mW.Code, body)
	}

	// 5. Verify CI4 theme static assets are served cleanly via /assets/*
	for _, assetPath := range []string{
		"/assets/css/dashboard-modern.css",
		"/assets/css/auth-modern.css",
		"/assets/css/laporan-modern.css",
		"/assets/images/resik.png",
	} {
		aw := httptest.NewRecorder()
		engine.ServeHTTP(aw, httptest.NewRequest(http.MethodGet, assetPath, nil))
		if aw.Code != http.StatusOK || aw.Body.Len() == 0 {
			t.Fatalf("expected static CI4 theme asset %s -> 200 non-empty, got %d (%d bytes)", assetPath, aw.Code, aw.Body.Len())
		}
	}

	// 6. Verify MySQL-backed cascading wilayah filter API endpoint + baseline security headers
	wilReq := httptest.NewRequest(http.MethodGet, "/dashboard/api/wilayah", nil)
	wilReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	wilReq.Header.Set("X-Forwarded-Proto", "https")
	for _, ck := range cookies {
		wilReq.AddCookie(ck)
	}
	wilW := httptest.NewRecorder()
	engine.ServeHTTP(wilW, wilReq)
	wilBody := wilW.Body.String()
	if wilW.Code != http.StatusOK || !strings.Contains(wilW.Header().Get("Content-Type"), "application/json") ||
		!strings.Contains(wilBody, `"kecamatan"`) || !strings.Contains(wilBody, `"kelurahan"`) ||
		!strings.Contains(wilBody, `"rw"`) || !strings.Contains(wilBody, `"bsu"`) || !strings.Contains(wilBody, `"lapak"`) {
		t.Fatalf("unexpected /dashboard/api/wilayah response (%d): %s", wilW.Code, wilBody)
	}
	if wilW.Header().Get("X-Content-Type-Options") != "nosniff" ||
		wilW.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
		wilW.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" ||
		!strings.Contains(wilW.Header().Get("Strict-Transport-Security"), "max-age=31536000") {
		t.Fatalf("missing expected security headers: %+v", wilW.Header())
	}
}

func TestPhase15DeploymentArtifactsPresent(t *testing.T) {
	checks := map[string]string{
		"../Dockerfile":                              "HEALTHCHECK",
		"../docker-compose.yml":                      "photo-worker",
		"../.env.example":                            "TRUSTED_PROXIES",
		"../deploy/systemd/bsip-server.service":      "ExecStart=/opt/bsip-etos/bin/server",
		"../deploy/systemd/bsip-photo-worker.service": "ExecStart=/opt/bsip-etos/bin/photo-worker",
		"../deploy/systemd/bsip-pdf-worker.service":  "ExecStart=/opt/bsip-etos/bin/pdf-worker",
		"../deploy/nginx/bsip-etos.conf":             "client_max_body_size 25M",
		"../.github/workflows/ci.yml":                "go test -race",
	}
	for rel, needle := range checks {
		raw, err := os.ReadFile(rel)
		if err != nil {
			t.Fatalf("missing deployment artifact %s: %v", rel, err)
		}
		if !strings.Contains(string(raw), needle) {
			t.Fatalf("artifact %s missing expected directive %q", rel, needle)
		}
	}
}

func TestPDFExportWorkerPreviewEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := &config.Config{
		Env:              "development",
		BaseURL:          "http://127.0.0.1:8080",
		PublicAssetsDir:  "../public/assets",
		PublicUploadsDir: filepath.Join(tmpDir, "uploads"),
		WritableDir:      filepath.Join(tmpDir, "writable"),
		Location:         config.LoadLocationWIB(),
	}
	cacheStore := cache.NewMemoryStore()
	store, err := storage.NewHybridStorage(cfg)
	if err != nil {
		t.Fatalf("storage init: %v", err)
	}
	sessMgr := session.NewManager(cacheStore, false)
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init: %v", err)
	}

	sessRepo := newMemLoginSessRepo()
	uid, _ := sessRepo.Register(context.Background(), 1, "Chrome", "127.0.0.1")
	rRepo := &stubReportRepo{
		rowCount: 2,
		rows: []map[string]any{
			{"nama_bsu": "BSU Melati", "nama_lapak": "Lapak A", "tgl_display": "01-07-2026", "nama_kelurahan": "Kayuringin", "koordinator": "Budi", "total_berat_all": "10,00", "total_tabungan_all": "50.000", "nasabah_setor": 5},
		},
	}
	qRepo := newMemPDFQueueRepo()
	pdfSvc := service.NewPDFExportService(rRepo, qRepo)
	pdfWorker := worker.NewPDFWorker(qRepo, rRepo, store)

	engine := router.New(router.Dependencies{
		Cfg:           cfg,
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      &memRBACRepo{subMenuCount: 1},
		WebRenderer:   tpl,
		WebPDFExport:  webHandler.NewPDFExportHandler(pdfSvc, store),
		WebReports:    webHandler.NewReportHandler(rRepo),
	})

	// Seed session + obtain CSRF cookie
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, DeviceUID: uid,
	})
	cookies := wInit.Result().Cookies()

	csrfRec := httptest.NewRecorder()
	engine.ServeHTTP(csrfRec, httptest.NewRequest(http.MethodGet, "/assets/js/pages/pdf-export-preview.js", nil))
	var csrfTok string
	for _, ck := range csrfRec.Result().Cookies() {
		cookies = append(cookies, ck)
		if ck.Name == middleware.CSRFCookieName {
			csrfTok = ck.Value
		}
	}
	if csrfTok == "" {
		t.Fatal("failed to mint CSRF cookie")
	}

	postForm := func(path string, vals url.Values) *httptest.ResponseRecorder {
		vals.Set(middleware.CSRFFormField, csrfTok)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vals.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		for _, ck := range cookies {
			req.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	getAuth := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		for _, ck := range cookies {
			req.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	// 1. Incomplete filters on penyetoran -> 422 JSON error
	w422 := postForm("/dashboard/laporan/queue_export_pdf/penyetoran", url.Values{})
	if w422.Code != http.StatusUnprocessableEntity || !strings.Contains(w422.Body.String(), "Pilih Kecamatan") {
		t.Fatalf("expected 422 incomplete filter error, got %d: %s", w422.Code, w422.Body.String())
	}

	// 2. Valid penyetoran + jenis_sampah -> queued -> processed by PDFWorker -> inline preview + attachment download
	for _, tc := range []struct {
		name string
		path string
		form url.Values
	}{
		{"penyetoran", "/dashboard/laporan/queue_export_pdf/penyetoran", url.Values{"min_date": {"2026-07-01"}, "max_date": {"2026-07-31"}, "kecamatan": {"Bekasi Selatan"}}},
		{"jenis_sampah", "/dashboard/laporan/queue_export_pdf/jenis_sampah", url.Values{"min_date": {"2026-07-01"}, "max_date": {"2026-07-31"}}},
	} {
		wQ := postForm(tc.path, tc.form)
		if wQ.Code != http.StatusOK {
			t.Fatalf("%s queue failed (%d): %s", tc.name, wQ.Code, wQ.Body.String())
		}
		var qResp struct {
			JobID int64 `json:"job_id"`
		}
		if err := json.Unmarshal(wQ.Body.Bytes(), &qResp); err != nil || qResp.JobID <= 0 {
			t.Fatalf("%s invalid queue response: %s", tc.name, wQ.Body.String())
		}

		// Before worker runs -> pending
		wPending := getAuth(fmt.Sprintf("/dashboard/laporan/export_pdf_status/%d", qResp.JobID))
		if !strings.Contains(wPending.Body.String(), `"pending"`) {
			t.Fatalf("%s expected pending status before worker, got: %s", tc.name, wPending.Body.String())
		}

		// Worker picks up and renders PDF
		if n := pdfWorker.ProcessBatch(context.Background()); n != 1 {
			t.Fatalf("%s expected pdfWorker to process 1 job, got %d", tc.name, n)
		}

		// After worker runs -> done
		wDone := getAuth(fmt.Sprintf("/dashboard/laporan/export_pdf_status/%d", qResp.JobID))
		if !strings.Contains(wDone.Body.String(), `"done"`) {
			t.Fatalf("%s expected done status after worker, got: %s", tc.name, wDone.Body.String())
		}

		// Preview mode (default) -> inline application/pdf
		wPrev := getAuth(fmt.Sprintf("/dashboard/laporan/download_export_pdf/%d", qResp.JobID))
		if wPrev.Code != http.StatusOK || wPrev.Header().Get("Content-Type") != "application/pdf" ||
			!strings.HasPrefix(wPrev.Header().Get("Content-Disposition"), "inline;") ||
			!strings.HasPrefix(wPrev.Body.String(), "%PDF-") {
			t.Fatalf("%s preview failed: code=%d ct=%q cd=%q len=%d", tc.name, wPrev.Code, wPrev.Header().Get("Content-Type"), wPrev.Header().Get("Content-Disposition"), wPrev.Body.Len())
		}

		// Download mode (?download=1) -> attachment application/pdf
		wDl := getAuth(fmt.Sprintf("/dashboard/laporan/download_export_pdf/%d?download=1", qResp.JobID))
		if wDl.Code != http.StatusOK || !strings.HasPrefix(wDl.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("%s download mode failed: code=%d cd=%q", tc.name, wDl.Code, wDl.Header().Get("Content-Disposition"))
		}
	}
}
