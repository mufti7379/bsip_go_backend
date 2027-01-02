package router

import (
	"net/http"
	"strings"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/session"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type Dependencies struct {
	Cfg           *config.Config
	Cache         cache.Store
	SessMgr       *session.Manager
	LoginSessions repository.LoginSessionRepository
	RBACRepo      repository.RBACRepository
	BSUAuthRepo   repository.BSUAuthRepository

	// API handlers
	Health        *apiHandler.HealthHandler
	PublicStats   *apiHandler.PublicStatsHandler
	MobileAuth    *apiHandler.AuthHandler
	Heartbeat     *apiHandler.HeartbeatHandler
	MobileBSU     *apiHandler.BSUHandler
	MobileLapak   *apiHandler.LapakHandler
	MobileAgenda  *apiHandler.AgendaHandler
	MobileHarga   *apiHandler.HargaHandler
	MobileLaporan *apiHandler.LaporanHandler

	// Web handlers
	WebRenderer             *webtpl.Renderer
	Storage                 storage.Service
	MasterRepo              repository.MasterRepository
	AuditLogRepo            repository.AuditLogRepository
	Metrics                 *middleware.MetricsRegistry
	WebAuth                 *webHandler.AuthHandler
	WebProfile              *webHandler.ProfileHandler
	WebSystem               *webHandler.SystemHandler
	WebAuditLog             *webHandler.AuditLogHandler
	WebBSU                  *webHandler.BSUHandler
	WebBanner               *webHandler.BannerHandler
	WebMasterPengguna       *webHandler.MasterPenggunaHandler
	WebPeta                 *webHandler.PetaHandler
	WebDashboard            *webHandler.DashboardHandler
	WebKalender             *webHandler.KalenderHandler
	WebReports              *webHandler.ReportHandler
	WebPDFExport            *webHandler.PDFExportHandler
	WebPenyetoranCorrection *webHandler.PenyetoranCorrectionHandler
	WebImport               *webHandler.ImportHandler
}

func New(d Dependencies) *gin.Engine {
	r := gin.New()
	if d.Cfg != nil && len(d.Cfg.TrustedProxies) > 0 {
		_ = r.SetTrustedProxies(d.Cfg.TrustedProxies)
	} else {
		_ = r.SetTrustedProxies(nil)
	}

	metricsReg := d.Metrics
	if metricsReg == nil {
		metricsReg = middleware.DefaultMetrics()
	}
	tplRenderer := d.WebRenderer
	if tplRenderer == nil {
		tplRenderer, _ = webtpl.NewRenderer()
	}

	r.Use(gin.Recovery())
	r.Use(middleware.SecurityHeaders(d.Cfg != nil && d.Cfg.CookieSec))
	r.Use(middleware.ObservabilityWithMetrics(metricsReg))
	r.Use(middleware.CSRF(d.Cfg.CookieSec))
	if d.AuditLogRepo != nil {
		r.Use(middleware.AuditLog(d.AuditLogRepo))
	}
	r.Use(webtpl.Attach(tplRenderer, d.RBACRepo, d.Storage, d.MasterRepo))
	if d.Cache != nil {
		r.Use(func(c *gin.Context) {
			c.Next()
			switch c.Request.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				return
			}
			if c.Writer.Status() >= 400 {
				return
			}
			p := c.Request.URL.Path
			if strings.HasPrefix(p, "/manage/") ||
				strings.HasPrefix(p, "/dashboard/laporan/") ||
				p == "/api/laporan" ||
				p == "/api/profile" {
				cache.InvalidatePublicLanding(c.Request.Context(), d.Cache)
			}
		})
	}

	// Static assets (/assets/* from CI4 theme & /uploads/* for local storage fallback)
	// wrapped with noDirListingFS to prevent directory listing exposure.
	if d.Cfg != nil && d.Cfg.PublicAssetsDir != "" {
		r.StaticFS("/assets", noDirListingFS(d.Cfg.PublicAssetsDir))
	}
	if d.Cfg != nil && d.Cfg.PublicUploadsDir != "" {
		r.StaticFS("/uploads", noDirListingFS(d.Cfg.PublicUploadsDir))
	}

	// ========================================================================
	// 1. PUBLIC, METRICS & HEALTH ROUTES
	// ========================================================================
	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/login")
	})
	isProd := d.Cfg != nil && strings.EqualFold(d.Cfg.Env, "production")
	metricsToken := ""
	if d.Cfg != nil {
		metricsToken = d.Cfg.MetricsToken
	}
	r.GET("/metrics", metricsReg.HandlerWithEnv(metricsToken, isProd))
	if d.Health != nil {
		r.GET("/healthz", d.Health.Index)
		r.GET("/healthz/deep", d.Health.Deep)
	}

	rlWebLogin := middleware.IPRateLimit(d.Cache, "web_login", 30, time.Minute)
	rlWebReset := middleware.IPRateLimit(d.Cache, "web_reset", 10, time.Minute)
	rlMobileLogin := middleware.IPRateLimit(d.Cache, "api_login", 30, time.Minute)

	if d.WebAuth != nil {
		r.GET("/login", d.WebAuth.LoginView)
		r.POST("/login", rlWebLogin, d.WebAuth.LoginProcess)
		r.GET("/logout", d.WebAuth.Logout)

		r.GET("/login/otp", d.WebAuth.OTPView)
		r.POST("/login/otp", rlWebLogin, d.WebAuth.OTPVerify)
		r.POST("/login/otp/resend", rlWebReset, d.WebAuth.OTPResend)
		r.GET("/login/otp/cancel", d.WebAuth.OTPCancel)

		r.GET("/forgot_password", d.WebAuth.ForgotPasswordView)
		r.POST("/forgot_password", rlWebReset, d.WebAuth.ProcessForgotPassword)
		r.GET("/reset_password", d.WebAuth.ResetPasswordView)
		r.POST("/reset_password", rlWebReset, d.WebAuth.ProcessResetPassword)

		r.GET("/forgot_authenticator", d.WebAuth.ForgotAuthenticatorView)
		r.POST("/forgot_authenticator", rlWebReset, d.WebAuth.ProcessForgotAuthenticator)
		r.GET("/reset_authenticator", d.WebAuth.ResetAuthenticatorView)
		r.POST("/reset_authenticator", rlWebReset, d.WebAuth.ProcessResetAuthenticator)

		r.GET("/forbidden", d.WebAuth.Forbidden)
		r.GET("/auth/blocked", d.WebAuth.Forbidden)
	}
	if d.WebBSU != nil {
		r.GET("/auth/verify/:token", d.WebBSU.VerifyActivation)
	}

	var corsOrigins []string
	if d.Cfg != nil {
		corsOrigins = d.Cfg.CORSAllowedOrigins
	}
	pubCors := middleware.PublicCORS(corsOrigins)
	mobileCors := middleware.MobileCORSWithEnv(corsOrigins, !isProd)

	// Handle CORS preflight across all /api/* routes (including mobile endpoints
	// such as /api/login and /api/harga for Flutter Web dev/localhost).
	r.OPTIONS("/api/*path", func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/public/") {
			pubCors(c)
			return
		}
		mobileCors(c)
	})

	if d.PublicStats != nil {
		pubIP := middleware.PublicIPAllowlist(d.Cfg.PublicAPIAllowedIPs, d.Cfg.PublicAPIKey)
		r.GET("/api/public/stats", pubCors, pubIP, d.PublicStats.Stats)
		r.GET("/api/public/bsu-map", pubCors, pubIP, d.PublicStats.BSUMap)
		r.GET("/api/banner", mobileCors, d.PublicStats.Banner)
	}

	// ========================================================================
	// 2. WEB AUTH ROLE MIDDLEWARES
	// ========================================================================
	authAll := middleware.RequireWebAuth(d.SessMgr, d.LoginSessions,
		domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleUser, domain.RoleStakeholder)
	authAdmins := middleware.RequireWebAuth(d.SessMgr, d.LoginSessions,
		domain.RoleSuperAdmin, domain.RoleAdmin)
	authRekap := middleware.RequireWebAuth(d.SessMgr, d.LoginSessions,
		domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder)
	authSuper := middleware.RequireWebAuth(d.SessMgr, d.LoginSessions, domain.RoleSuperAdmin)

	// ========================================================================
	// 3. DASHBOARD, KALENDER, PETA & PROFILE
	// ========================================================================
	if d.WebDashboard != nil {
		r.GET("/dashboard", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard"), d.WebDashboard.Index)
		r.GET("/dashboard/", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard"), d.WebDashboard.Index)
	}
	if d.WebBSU != nil {
		r.GET("/dashboard/api/wilayah", authAll, d.WebBSU.WilayahFilterAPI)
	}

	if d.WebKalender != nil {
		r.GET("/dashboard/kalender", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/kalender"), d.WebKalender.Index)
		r.GET("/dashboard/get_events", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/kalender"), d.WebKalender.GetEvents)
		r.POST("/manage/kalender/save_event", authAdmins, d.WebKalender.SaveEvent)
		r.POST("/manage/kalender/delete_event", authAdmins, d.WebKalender.DeleteEvent)
	}

	if d.WebProfile != nil {
		r.GET("/profile", authAll, d.WebProfile.Profile)
		r.POST("/profile", authAll, d.WebProfile.UpdateProfile)
		r.POST("/profile/authenticator/reset", authAll, d.WebProfile.ResetAuthenticator)
		r.GET("/profile/devices", authAll, d.WebProfile.Devices)
		r.POST("/profile/devices/revoke/:id", authAll, d.WebProfile.RevokeDevice)
	}

	if d.WebPeta != nil {
		r.GET("/dashboard/peta", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/peta"), d.WebPeta.Index)
		r.GET("/dashboard/peta/bsu_status", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/peta"), d.WebPeta.StatusBSUJSON)

		petaMut := r.Group("/manage/peta", authSuper, middleware.RequireRBAC(d.RBACRepo, "dashboard/peta"))
		petaMut.POST("/save", d.WebPeta.SaveLocation)
		petaMut.POST("/update/:id", d.WebPeta.UpdateLocation)
		petaMut.POST("/delete/:id", d.WebPeta.DeleteLocation)
	}

	// ========================================================================
	// 4. LAPORAN (8 SSR VIEWS + 7 DATATABLES AJAX + KOREKSI + PDF QUEUE)
	// ========================================================================
	if d.WebReports != nil {
		r.GET("/dashboard/laporan/totalpenyetoran", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/totalpenyetoran"), d.WebReports.TotalPenyetoranView)
		r.POST("/dashboard/laporan/totalpenyetoran", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/totalpenyetoran"), d.WebReports.TotalPenyetoranView)
		r.GET("/dashboard/laporan/totalpenyetoran_data", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/totalpenyetoran"), d.WebReports.TotalPenyetoranData)

		r.GET("/dashboard/laporan/jenis_sampah", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/jenis_sampah"), d.WebReports.JenisSampahView)
		r.GET("/dashboard/laporan/export_pdf_rekap_sampah", authAll, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/jenis_sampah"), d.WebReports.ExportPDFRekapSampah)

		r.GET("/dashboard/laporan/rekap_lapak", authAdmins, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_lapak"), d.WebReports.RekapLapakView)
		r.GET("/dashboard/laporan/rekap_lapak_data", authAdmins, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_lapak"), d.WebReports.RekapLapakData)

		r.GET("/dashboard/laporan/rekap_bsu", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_bsu"), d.WebReports.RekapBSUView)
		r.GET("/dashboard/laporan/rekap_bsu_data", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_bsu"), d.WebReports.RekapBSUData)

		r.GET("/dashboard/laporan/rekap_bsu_bulanan", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_bsu_bulanan"), d.WebReports.RekapBSUBulananView)
		r.GET("/dashboard/laporan/rekap_bsu_bulanan_data", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_bsu_bulanan"), d.WebReports.RekapBSUBulananData)

		r.GET("/dashboard/laporan/rekap_item_sampah_bsu", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_item_sampah_bsu"), d.WebReports.RekapItemSampahView)
		r.GET("/dashboard/laporan/rekap_item_sampah_bsu_data", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_item_sampah_bsu"), d.WebReports.RekapItemSampahData)

		r.GET("/dashboard/laporan/rekap_rw", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_rw"), d.WebReports.RekapRWView)
		r.GET("/dashboard/laporan/rekap_rw_data", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_rw"), d.WebReports.RekapRWData)

		r.GET("/dashboard/laporan/rekap_kecamatan", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_kecamatan"), d.WebReports.RekapKecamatanView)
		r.GET("/dashboard/laporan/rekap_kecamatan_data", authRekap, middleware.RequireRBAC(d.RBACRepo, "dashboard/laporan/rekap_kecamatan"), d.WebReports.RekapKecamatanData)
	}

	if d.WebPenyetoranCorrection != nil {
		r.GET("/dashboard/laporan/detail_penyetoran_ajax/:id", authAll, d.WebPenyetoranCorrection.DetailAjax)
		r.GET("/dashboard/laporan/bukti_penyetoran_pdf/:id", authAll, d.WebPenyetoranCorrection.BuktiPDF)
		r.GET("/dashboard/laporan/lapak_by_bsu/:id", authAdmins, d.WebPenyetoranCorrection.LapakByBSU)
		r.POST("/dashboard/laporan/update_penyetoran/:id", authAdmins, d.WebPenyetoranCorrection.UpdatePenyetoran)
		r.POST("/dashboard/laporan/update_detail_penyetoran/:id", authAdmins, d.WebPenyetoranCorrection.UpdateDetailPenyetoran)
		r.POST("/dashboard/laporan/add_detail_penyetoran/:id", authAdmins, d.WebPenyetoranCorrection.AddDetailPenyetoran)
		r.POST("/dashboard/laporan/delete_detail_penyetoran/:id", authAdmins, d.WebPenyetoranCorrection.DeleteDetailPenyetoran)
		r.POST("/dashboard/laporan/delete_penyetoran/:id", authSuper, middleware.RequireRBAC(d.RBACRepo, ""), d.WebPenyetoranCorrection.DeletePenyetoran)
	}

	if d.WebPDFExport != nil {
		r.POST("/dashboard/laporan/queue_export_pdf/penyetoran", authAll, d.WebPDFExport.QueueExport("penyetoran"))
		r.POST("/dashboard/laporan/queue_export_pdf/jenis_sampah", authAll, d.WebPDFExport.QueueExport("jenis_sampah"))
		r.POST("/dashboard/laporan/queue_export_pdf/rekap_bsu_list", authRekap, d.WebPDFExport.QueueExport("rekap_bsu_list"))
		r.POST("/dashboard/laporan/queue_export_pdf/rekap_bsu", authRekap, d.WebPDFExport.QueueExport("rekap_bsu"))
		r.POST("/dashboard/laporan/queue_export_pdf/rekap_item_sampah", authRekap, d.WebPDFExport.QueueExport("rekap_item_sampah"))
		r.POST("/dashboard/laporan/queue_export_pdf/rekap_rw", authRekap, d.WebPDFExport.QueueExport("rekap_rw"))
		r.POST("/dashboard/laporan/queue_export_pdf/rekap_kecamatan", authRekap, d.WebPDFExport.QueueExport("rekap_kecamatan"))
		r.GET("/dashboard/laporan/export_pdf_status/:id", authAll, d.WebPDFExport.Status)
		r.GET("/dashboard/laporan/download_export_pdf/:id", authAll, d.WebPDFExport.Download)
	}

	// ========================================================================
	// 5. MASTER DATA & EXCEL IMPORT ROUTES
	// ========================================================================
	if d.WebBSU != nil {
		bsuGroup := r.Group("/manage/bsu", authAdmins, middleware.RequireRBAC(d.RBACRepo, "manage/bsu"))
		bsuGroup.GET("", d.WebBSU.Index)
		bsuGroup.GET("/", d.WebBSU.Index)
		bsuGroup.GET("/get/:id", d.WebBSU.Get)
		bsuGroup.GET("/kelurahan", d.WebBSU.GetKelurahan)
		bsuGroup.GET("/korlap", d.WebBSU.GetKorlap)
		bsuGroup.POST("/save", d.WebBSU.Save)
		bsuGroup.POST("/activate/:id", d.WebBSU.Activate)
		bsuGroup.POST("/deactivate/:id", d.WebBSU.Deactivate)
		bsuGroup.POST("/bulk-status", d.WebBSU.BulkStatus)
		bsuGroup.POST("/delete/:id", d.WebBSU.Delete)
	}

	if d.WebBanner != nil {
		bannerGroup := r.Group("/manage/banner", authAdmins, middleware.RequireRBAC(d.RBACRepo, "manage/banner"))
		bannerGroup.GET("", d.WebBanner.Index)
		bannerGroup.GET("/", d.WebBanner.Index)
		bannerGroup.GET("/get/:id", d.WebBanner.Get)
		bannerGroup.POST("/save", d.WebBanner.Save)
		bannerGroup.POST("/activate/:id", d.WebBanner.Activate)
		bannerGroup.POST("/deactivate/:id", d.WebBanner.Deactivate)
		bannerGroup.POST("/delete/:id", d.WebBanner.Delete)
	}

	if d.WebMasterPengguna != nil {
		r.GET("/manage/pengguna/koorlap", authAll, middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/koorlap"), d.WebMasterPengguna.KoorlapList)
		r.GET("/manage/pengguna/pengurus", authAll, middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/pengurus"), d.WebMasterPengguna.PengurusList)
		r.GET("/manage/pengguna/lapak", authAll, middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/lapak"), d.WebMasterPengguna.LapakList)

		pengMut := r.Group("/manage/pengguna", authAdmins)
		pengMut.GET("/koorlap/get/:id", d.WebMasterPengguna.GetKoorlap)
		pengMut.POST("/koorlap/save", d.WebMasterPengguna.SaveKoorlap)
		pengMut.POST("/koorlap/delete/:id", d.WebMasterPengguna.DeleteKoorlap)

		pengMut.GET("/pengurus/get/:id", d.WebMasterPengguna.GetPengurus)
		pengMut.POST("/pengurus/save", d.WebMasterPengguna.SavePengurus)
		pengMut.POST("/pengurus/delete/:id", d.WebMasterPengguna.DeletePengurus)

		pengMut.GET("/lapak/get/:id", d.WebMasterPengguna.GetLapak)
		pengMut.POST("/lapak/save", d.WebMasterPengguna.SaveLapak)
		pengMut.POST("/lapak/delete/:id", d.WebMasterPengguna.DeleteLapak)
	}

	if d.WebImport != nil {
		impPen := r.Group("/manage/import", authAdmins)
		impPen.GET("/template/penyetoran", d.WebImport.TemplatePenyetoran)
		impPen.POST("/penyetoran", d.WebImport.ImportPenyetoran)
		impPen.POST("/preview/penyetoran", d.WebImport.PreviewPenyetoran)
		impPen.POST("/confirm/penyetoran", d.WebImport.ConfirmPenyetoran)

		// Master imports gated by their respective parent menu RBAC (fixes Role 2 baseline bug)
		impPen.GET("/template/bsu", middleware.RequireRBAC(d.RBACRepo, "manage/bsu"), d.WebImport.TemplateBSU)
		impPen.POST("/bsu", middleware.RequireRBAC(d.RBACRepo, "manage/bsu"), d.WebImport.ImportBSU)

		impPen.GET("/template/koorlap", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/koorlap"), d.WebImport.TemplateKoorlap)
		impPen.POST("/koorlap", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/koorlap"), d.WebImport.ImportKoorlap)

		impPen.GET("/template/pengurus", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/pengurus"), d.WebImport.TemplatePengurus)
		impPen.POST("/pengurus", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/pengurus"), d.WebImport.ImportPengurus)

		impPen.GET("/template/lapak", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/lapak"), d.WebImport.TemplateLapak)
		impPen.POST("/lapak", middleware.RequireRBAC(d.RBACRepo, "manage/pengguna/lapak"), d.WebImport.ImportLapak)
	}

	// ========================================================================
	// 6. SUPER ADMIN EXCLUSIVE ROUTES (role_id: 1)
	// ========================================================================
	if d.WebSystem != nil {
		sysGroup := r.Group("/system", authSuper, middleware.RequireRBAC(d.RBACRepo, ""))
		sysGroup.GET("/role", d.WebSystem.Roles)
		sysGroup.POST("/role", d.WebSystem.Roles)
		sysGroup.POST("/role/edit/:id", d.WebSystem.EditRole)
		sysGroup.POST("/role/delete/:id", d.WebSystem.DeleteRole)
		sysGroup.GET("/role/access/:id", d.WebSystem.RoleAccess)
		sysGroup.POST("/role/change-access", d.WebSystem.ChangeAccess)
		sysGroup.POST("/role/change-submenu-access", d.WebSystem.ChangeSubmenuAccess)
		sysGroup.GET("/menu", d.WebSystem.MenuList)
		sysGroup.GET("/submenu", d.WebSystem.SubMenuList)
		sysGroup.GET("/users", d.WebSystem.UserList)
		sysGroup.GET("/users/get/:id", d.WebSystem.GetUser)
		sysGroup.POST("/users/save", d.WebSystem.SaveUser)
		sysGroup.POST("/users/delete/:id", d.WebSystem.DeleteUser)
		if d.WebImport != nil {
			sysGroup.GET("/users/template", d.WebImport.TemplateUser)
			sysGroup.POST("/users/import", d.WebImport.ImportUser)
		}
	}

	if d.WebAuditLog != nil {
		auditGroup := r.Group("/system", authSuper)
		auditGroup.GET("/audit-logs", d.WebAuditLog.Index)
		auditGroup.GET("/audit-logs/data", d.WebAuditLog.Data)
	}

	// ========================================================================
	// 7. MOBILE API ROUTES (JWT HS256)
	// ========================================================================
	if d.MobileAuth != nil {
		r.POST("/api/login", mobileCors, rlMobileLogin, d.MobileAuth.Login)
	}

	if d.BSUAuthRepo != nil {
		apiAuth := r.Group("/api", mobileCors, middleware.JWTAuth(d.Cfg.JWTSecret, d.BSUAuthRepo))
		if d.MobileAuth != nil {
			apiAuth.GET("/profile", d.MobileAuth.Profile)
			apiAuth.POST("/profile", d.MobileAuth.UpdateProfile)
			apiAuth.POST("/profile/password", d.MobileAuth.ChangePassword)
			apiAuth.POST("/logout", d.MobileAuth.Logout)
		}
		if d.Heartbeat != nil {
			apiAuth.POST("/heartbeat", d.Heartbeat.Ping)
		}
		if d.MobileBSU != nil {
			apiAuth.GET("/bsu", d.MobileBSU.Index)
		}
		if d.MobileLapak != nil {
			apiAuth.GET("/lapak", d.MobileLapak.Index)
		}
		if d.MobileAgenda != nil {
			apiAuth.GET("/agenda", d.MobileAgenda.Index)
		}
		if d.MobileHarga != nil {
			apiAuth.GET("/harga", d.MobileHarga.Index)
			apiAuth.POST("/harga", d.MobileHarga.Create)
		}
		if d.MobileLaporan != nil {
			apiAuth.POST("/laporan", d.MobileLaporan.Create)
			apiAuth.GET("/laporan", d.MobileLaporan.Index)
			apiAuth.GET("/laporan/:id", d.MobileLaporan.Show)
			apiAuth.GET("/laporan/:id/pdf", d.MobileLaporan.PDF)
		}
	}

	return r
}
