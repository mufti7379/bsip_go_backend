package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

func TestFullRouterWiringAndSSRDashboardSmoke(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := &config.Config{
		BaseURL:          "http://localhost:8080",
		JWTSecret:        "e2e-secret",
		PublicUploadsDir: tmpDir + "/uploads",
		WritableDir:      tmpDir + "/writable",
	}
	cacheStore := cache.NewMemoryStore()
	store, _ := storage.NewHybridStorage(cfg)
	sessMgr := session.NewManager(cacheStore, false)
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init failed: %v", err)
	}

	userRepo := newMemUserRepo(&domain.User{ID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, IsActive: 1})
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

	// Seed Super Admin session cookie
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, DeviceUID: uid,
	})

	// Browser Accept: text/html receives SSR HTML dashboard
	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	req.Header.Set("Accept", "text/html")
	for _, ck := range wInit.Result().Cookies() {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "BSIP ETOS") || !strings.Contains(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("expected SSR HTML dashboard, got code=%d ct=%s", w.Code, w.Header().Get("Content-Type"))
	}

	// Verify route count covers full backend (should be 90+ registered routes)
	if got := len(engine.Routes()); got < 85 {
		t.Fatalf("expected full backend route table (>=85 routes), got %d", got)
	}
}
