package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/db"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"
)

type mysqlPenyetoranImporter struct{ db *sql.DB }

func (m mysqlPenyetoranImporter) InsertEvent(ctx context.Context, ev repository.ImportPenyetoranEvent) (int, error) {
	return repository.InsertImportedPenyetoranEvent(ctx, m.db, ev)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg := config.Load()

	sqlDB, err := db.OpenMySQL(cfg)
	if err != nil {
		slog.Error("failed initializing mysql", "error", err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	if err := db.EnsureAuthSchema(context.Background(), sqlDB); err != nil {
		slog.Warn("ensure auth totp schema skipped/failed (verify user_totp & totp_resets tables exist)", "error", err)
	}
	if err := db.EnsureAuditSchema(context.Background(), sqlDB); err != nil {
		slog.Warn("ensure audit_logs schema skipped/failed (verify audit_logs table exists)", "error", err)
	}

	cacheStore := cache.NewFromConfig(cfg)
	hybridStore, err := storage.NewHybridStorage(cfg)
	if err != nil {
		slog.Error("failed initializing storage", "error", err)
		os.Exit(1)
	}
	mailSvc := mailer.NewFromConfig(cfg)
	sessMgr := session.NewManager(cacheStore, cfg.CookieSec)
	tplRenderer, err := webtpl.NewRenderer()
	if err != nil {
		slog.Error("failed initializing web templates", "error", err)
		os.Exit(1)
	}

	// Repositories
	userRepo := repository.NewMySQLUserRepo(sqlDB)
	loginSessRepo := repository.NewMySQLLoginSessionRepo(sqlDB)
	otpRepo := repository.NewMySQLLoginOTPRepo(sqlDB)
	resetRepo := repository.NewMySQLPasswordResetRepo(sqlDB)
	totpRepo := repository.NewMySQLTOTPRepo(sqlDB)
	totpResetRepo := repository.NewMySQLTOTPResetRepo(sqlDB)
	rbacRepo := repository.NewMySQLRBACRepo(sqlDB)
	bsuAuthRepo := repository.NewMySQLBSUAuthRepo(sqlDB)
	masterRepo := repository.NewMySQLMasterRepo(sqlDB)
	hargaRepo := repository.NewMySQLHargaRepo(sqlDB)
	laporanRepo := repository.NewMySQLLaporanRepo(sqlDB)
	publicStatsRepo := repository.NewMySQLPublicStatsRepo(sqlDB)
	correctionRepo := repository.NewMySQLPenyetoranCorrectionRepo(sqlDB)
	dashboardRepo := repository.NewMySQLDashboardRepo(sqlDB)
	reportRepo := repository.NewMySQLReportRepo(sqlDB)
	pdfQueueRepo := repository.NewMySQLPDFQueueRepo(sqlDB)
	auditLogRepo := repository.NewMySQLAuditLogRepo(sqlDB)

	// Services
	webAuthSvc := service.NewWebAuthService(cfg, userRepo, loginSessRepo, otpRepo, resetRepo, cacheStore, mailSvc).
		WithTOTP(totpRepo, totpResetRepo)
	rbacSvc := service.NewRBACService(rbacRepo, userRepo, loginSessRepo)
	mobileAuthSvc := service.NewMobileAuthService(cfg, bsuAuthRepo, cacheStore)
	masterSvc := service.NewMasterService(cfg, masterRepo, mailSvc)
	hargaSvc := service.NewHargaService(hargaRepo)
	laporanSvc := service.NewLaporanService(laporanRepo, hargaRepo, hybridStore)
	correctionSvc := service.NewPenyetoranCorrectionService(correctionRepo, hybridStore)
	importSvc := service.NewImportService(masterRepo, laporanRepo, hargaRepo, userRepo, rbacRepo, mysqlPenyetoranImporter{db: sqlDB}, cacheStore)
	dashboardSvc := service.NewDashboardService(dashboardRepo, cacheStore)
	pdfExportSvc := service.NewPDFExportService(reportRepo, pdfQueueRepo)

	engine := router.New(router.Dependencies{
		Cfg:                     cfg,
		Cache:                   cacheStore,
		SessMgr:                 sessMgr,
		LoginSessions:           loginSessRepo,
		RBACRepo:                rbacRepo,
		BSUAuthRepo:             bsuAuthRepo,
		Health:                  apiHandler.NewHealthHandler(sqlDB, cacheStore),
		PublicStats:             apiHandler.NewPublicStatsHandler(publicStatsRepo, masterRepo, cacheStore, hybridStore),
		MobileAuth:              apiHandler.NewAuthHandler(mobileAuthSvc),
		Heartbeat:               apiHandler.NewHeartbeatHandler(mobileAuthSvc),
		MobileBSU:               apiHandler.NewBSUHandler(masterSvc),
		MobileLapak:             apiHandler.NewLapakHandler(masterRepo),
		MobileAgenda:            apiHandler.NewAgendaHandler(masterRepo),
		MobileHarga:             apiHandler.NewHargaHandler(hargaSvc),
		MobileLaporan:           apiHandler.NewLaporanHandler(laporanSvc),
		WebRenderer:             tplRenderer,
		Storage:                 hybridStore,
		MasterRepo:              masterRepo,
		AuditLogRepo:            auditLogRepo,
		WebAuth:                 webHandler.NewAuthHandler(webAuthSvc, sessMgr, userRepo, loginSessRepo),
		WebProfile:              webHandler.NewProfileHandler(userRepo, rbacRepo, loginSessRepo, sessMgr, hybridStore).WithWebAuthService(webAuthSvc),
		WebSystem:               webHandler.NewSystemHandler(rbacSvc, rbacRepo, userRepo, sessMgr),
		WebAuditLog:             webHandler.NewAuditLogHandler(auditLogRepo),
		WebBSU:                  webHandler.NewBSUHandler(masterSvc, masterRepo, sessMgr),
		WebBanner:               webHandler.NewBannerHandler(masterRepo, sessMgr, hybridStore),
		WebMasterPengguna:       webHandler.NewMasterPenggunaHandler(masterSvc, rbacSvc, masterRepo, sessMgr).WithDashboardService(dashboardSvc),
		WebPeta:                 webHandler.NewPetaHandler(masterRepo, sessMgr),
		WebDashboard:            webHandler.NewDashboardHandler(dashboardSvc, rbacRepo, tplRenderer),
		WebKalender:             webHandler.NewKalenderHandler(dashboardRepo),
		WebReports:              webHandler.NewReportHandler(reportRepo),
		WebPDFExport:            webHandler.NewPDFExportHandler(pdfExportSvc, hybridStore),
		WebPenyetoranCorrection: webHandler.NewPenyetoranCorrectionHandler(correctionSvc),
		WebImport:               webHandler.NewImportHandler(importSvc, masterRepo, laporanRepo, rbacRepo, sessMgr),
	})

	engine.MaxMultipartMemory = 16 << 20 // 16 MB in-memory multipart cap
	addr := ":" + cfg.Port
	srv := &http.Server{
		Addr:              addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MB
	}
	slog.Info("starting BSIP Go-Gin full backend server", "addr", addr, "env", cfg.Env)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}
