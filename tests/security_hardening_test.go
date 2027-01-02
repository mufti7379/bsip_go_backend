package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/pdf"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"

	"github.com/gin-gonic/gin"
)

type stubReportRepoWithJenis struct {
	stubReportRepo
	jenisRows []repository.JenisSampahRow
}

func (s *stubReportRepoWithJenis) ListJenisSampahRekap(context.Context, string, string) ([]repository.JenisSampahRow, error) {
	return s.jenisRows, nil
}

func TestSecurityAuditHardeningFixes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Temp dir for static /uploads no-directory-listing check
	uploadsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(uploadsDir, "hello.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write upload fixture: %v", err)
	}

	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	sessRepo := newMemLoginSessRepo()
	rbacRepo := &memRBACRepo{subMenuCount: 1} // strict RBAC: denies non-SuperAdmin when no grant exists

	lapak := "Lapak Pusat"
	corrRepo := &memCorrectionRepo{
		headers: map[int64]*domain.PenimbanganHeader{
			10: {
				ID: 10, IDUser: 5, NamaBSU: "BSU Mawar",
				TglPenimbangan: "2026-08-01", TotalBeratAll: 20.0, TotalTabunganAll: 100000,
				NasabahSetor: 3, NamaLapak: &lapak,
			},
		},
		details: map[int64]*domain.PenimbanganDetailItem{
			1: {ID: 1, IDPenimbangan: 10, IDProduk: 1, NamaSampah: "Kardus", JenisSampah: "Anorganik", TipeSampah: "Kertas", Berat: 20.0, HargaSaatIni: 5000, SubtotalHarga: 100000},
		},
		lapaks:  map[int64][]repository.LapakOption{},
		produks: map[int64]bool{1: true},
	}
	corrSvc := service.NewPenyetoranCorrectionService(corrRepo, nil)
	repRepo := &stubReportRepoWithJenis{
		jenisRows: []repository.JenisSampahRow{
			{ID: 1, JenisSampah: "Anorganik", TipeSampah: "Plastik", NamaSampah: "PET", TotalBerat: 12.5, TotalNilai: 50000},
		},
	}
	masterRepo := newMemMasterRepo()
	bsuAuthRepo := newMemBSUAuthRepo()
	mobAuthSvc := service.NewMobileAuthService(&config.Config{JWTSecret: "sec-test"}, bsuAuthRepo, cacheStore)

	engine := router.New(router.Dependencies{
		Cfg: &config.Config{
			Env:                "production",
			CookieSec:          false,
			MetricsToken:       "", // empty in prod -> must fail closed (403)
			PublicUploadsDir:   uploadsDir,
			CORSAllowedOrigins: []string{"https://bsi-patriot.id"},
		},
		Cache:                   cacheStore,
		SessMgr:                 sessMgr,
		LoginSessions:           sessRepo,
		RBACRepo:                rbacRepo,
		WebPenyetoranCorrection: webHandler.NewPenyetoranCorrectionHandler(corrSvc),
		WebReports:              webHandler.NewReportHandler(repRepo),
		WebPeta:                 webHandler.NewPetaHandler(masterRepo, sessMgr),
		MobileAuth:              apiHandler.NewAuthHandler(mobAuthSvc),
	})

	mintSession := func(userID int64, roleID int, email string) []*http.Cookie {
		uid, _ := sessRepo.Register(context.Background(), userID, "Chrome", "127.0.0.1")
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		_, _ = sessMgr.Save(c, "", &domain.WebSessionData{
			UserID: userID, RoleID: roleID, Email: email, NamaLengkap: email, DeviceUID: uid,
		})
		return w.Result().Cookies()
	}

	adminCookies := mintSession(2, domain.RoleAdmin, "admin@bsip.id")
	userCookies := mintSession(3, domain.RoleUser, "user@bsip.id")

	// 1. H-01: RoleUser calling detail_penyetoran_ajax/:id must have financial fields zeroed
	reqDetUser := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/detail_penyetoran_ajax/10", nil)
	reqDetUser.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range userCookies {
		reqDetUser.AddCookie(ck)
	}
	wDetUser := httptest.NewRecorder()
	engine.ServeHTTP(wDetUser, reqDetUser)
	if wDetUser.Code != http.StatusOK {
		t.Fatalf("RoleUser detail_penyetoran_ajax status=%d", wDetUser.Code)
	}
	var detResp struct {
		CanSeeFinance bool                           `json:"can_see_finance"`
		Induk         domain.PenimbanganHeader       `json:"induk"`
		Detail        []domain.PenimbanganDetailItem `json:"detail"`
	}
	if err := json.Unmarshal(wDetUser.Body.Bytes(), &detResp); err != nil {
		t.Fatalf("unmarshal detail resp: %v", err)
	}
	if detResp.CanSeeFinance || detResp.Induk.TotalTabunganAll != 0 || detResp.Detail[0].HargaSaatIni != 0 || detResp.Detail[0].SubtotalHarga != 0 {
		t.Fatalf("RoleUser received leaked financial values: %+v", detResp)
	}

	// Admin still receives full financial values
	reqDetAdmin := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/detail_penyetoran_ajax/10", nil)
	reqDetAdmin.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range adminCookies {
		reqDetAdmin.AddCookie(ck)
	}
	wDetAdmin := httptest.NewRecorder()
	engine.ServeHTTP(wDetAdmin, reqDetAdmin)
	var detAdminResp struct {
		CanSeeFinance bool                           `json:"can_see_finance"`
		Induk         domain.PenimbanganHeader       `json:"induk"`
		Detail        []domain.PenimbanganDetailItem `json:"detail"`
	}
	_ = json.Unmarshal(wDetAdmin.Body.Bytes(), &detAdminResp)
	if !detAdminResp.CanSeeFinance || detAdminResp.Induk.TotalTabunganAll != 100000 || detAdminResp.Detail[0].SubtotalHarga != 100000 {
		t.Fatalf("Admin should see financial values, got: %+v", detAdminResp)
	}

	// H-01 PDF: RoleUser non-finance PDFs must not include Rp totals
	builtJS, err := pdf.RenderJenisSampahPDFWithFinance(repRepo.jenisRows, "", "", false)
	if err != nil || !bytes.HasPrefix(builtJS.Bytes, []byte("%PDF-")) {
		t.Fatalf("RenderJenisSampahPDFWithFinance(false) failed: %v", err)
	}
	builtPen, err := pdf.RenderTabularReportPDFWithFinance("penyetoran", repository.ReportFilter{}, []map[string]any{
		{"tgl_display": "01/08/2026", "nama_bsu": "BSU Mawar", "nama_lapak": "Lapak", "nama_kelurahan": "Kel", "koordinator": "PIC", "total_berat_all": "20,00", "total_tabungan_all": "100.000"},
	}, false)
	if err != nil || !bytes.HasPrefix(builtPen.Bytes, []byte("%PDF-")) {
		t.Fatalf("RenderTabularReportPDFWithFinance(false) failed: %v", err)
	}

	// 2. H-02: CSP header present
	csp := wDetAdmin.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "object-src 'none'") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("missing expected Content-Security-Policy header, got %q", csp)
	}

	// 3. M-01: Report *_data enforces RBAC (Role 2 without grant gets 403 on AJAX)
	reqData := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/rekap_bsu_data", nil)
	reqData.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range adminCookies {
		reqData.AddCookie(ck)
	}
	wData := httptest.NewRecorder()
	engine.ServeHTTP(wData, reqData)
	if wData.Code != http.StatusForbidden {
		t.Fatalf("expected 403 RBAC denial on /dashboard/laporan/rekap_bsu_data without grant, got %d", wData.Code)
	}

	// M-01: Role 2 Admin cannot mutate /manage/peta/delete/:id (Super Admin only)
	csrfTok := "0123456789abcdef0123456789abcdef"
	reqPeta := httptest.NewRequest(http.MethodPost, "/manage/peta/delete/1", nil)
	reqPeta.Header.Set("X-Requested-With", "XMLHttpRequest")
	reqPeta.Header.Set(middleware.CSRFHeaderName, csrfTok)
	reqPeta.AddCookie(&http.Cookie{Name: middleware.CSRFCookieName, Value: csrfTok})
	for _, ck := range adminCookies {
		reqPeta.AddCookie(ck)
	}
	wPeta := httptest.NewRecorder()
	engine.ServeHTTP(wPeta, reqPeta)
	if wPeta.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Role 2 on /manage/peta/delete/1, got %d", wPeta.Code)
	}

	// 4. M-03: Directory listing disabled on /uploads/, but valid files still served
	wDir := httptest.NewRecorder()
	engine.ServeHTTP(wDir, httptest.NewRequest(http.MethodGet, "/uploads/", nil))
	if wDir.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for /uploads/ directory listing, got %d", wDir.Code)
	}
	wFile := httptest.NewRecorder()
	engine.ServeHTTP(wFile, httptest.NewRequest(http.MethodGet, "/uploads/hello.txt", nil))
	if wFile.Code != http.StatusOK || wFile.Body.String() != "ok" {
		t.Fatalf("expected 200 for /uploads/hello.txt, got %d body=%q", wFile.Code, wFile.Body.String())
	}

	// 5. M-05: Production MobileCORS blocks loopback Origin
	optLoop := httptest.NewRequest(http.MethodOptions, "/api/login", nil)
	optLoop.Header.Set("Origin", "http://localhost:3000")
	wLoop := httptest.NewRecorder()
	engine.ServeHTTP(wLoop, optLoop)
	if got := wLoop.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("production MobileCORS must not allow localhost origin, got %q", got)
	}
	optProd := httptest.NewRequest(http.MethodOptions, "/api/login", nil)
	optProd.Header.Set("Origin", "https://bsi-patriot.id")
	wProd := httptest.NewRecorder()
	engine.ServeHTTP(wProd, optProd)
	if got := wProd.Header().Get("Access-Control-Allow-Origin"); got != "https://bsi-patriot.id" {
		t.Fatalf("production MobileCORS should allow configured origin, got %q", got)
	}

	// 6. L-01: /metrics fails closed in production when METRICS_TOKEN is empty
	wMet := httptest.NewRecorder()
	engine.ServeHTTP(wMet, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if wMet.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /metrics in prod without METRICS_TOKEN, got %d", wMet.Code)
	}

	// 7. M-04: IPRateLimit triggers 429 + Retry-After once threshold exceeded
	rlEngine := gin.New()
	rlEngine.POST("/rl-test", middleware.IPRateLimit(cacheStore, "unit_rl", 2, time.Minute), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/rl-test", nil)
		req.RemoteAddr = "198.51.100.7:12345"
		w := httptest.NewRecorder()
		rlEngine.ServeHTTP(w, req)
		if i < 2 && w.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, w.Code)
		}
		if i == 2 && (w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "") {
			t.Fatalf("request 3 expected 429 with Retry-After, got %d ra=%q", w.Code, w.Header().Get("Retry-After"))
		}
	}
}
