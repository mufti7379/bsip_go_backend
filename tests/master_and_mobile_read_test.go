package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type memMasterRepo struct {
	bsus    map[int64]*domain.BSU
	lapaks  []domain.Lapak
	banners []domain.Banner
	agendas []domain.Agenda
	nextID  int64
}

func newMemMasterRepo() *memMasterRepo {
	return &memMasterRepo{bsus: make(map[int64]*domain.BSU), nextID: 1}
}

func (r *memMasterRepo) ListBSUWithPenimbangan(context.Context) ([]domain.BSUDetail, error) { return nil, nil }
func (r *memMasterRepo) ListAllBSU(context.Context) ([]domain.BSU, error) {
	var out []domain.BSU
	for _, b := range r.bsus {
		out = append(out, *b)
	}
	return out, nil
}
func (r *memMasterRepo) GetBSUDetail(context.Context, int64) (*domain.BSUDetail, error) { return nil, nil }
func (r *memMasterRepo) ExistsBSUNameOtherThan(_ context.Context, nama string, excludeID int64) (bool, error) {
	for _, b := range r.bsus {
		if strings.EqualFold(b.NamaBSU, nama) && b.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}
func (r *memMasterRepo) EnsureRW(context.Context, int64, string) (int64, error) { return 1, nil }
func (r *memMasterRepo) CreateBSU(_ context.Context, b *domain.BSU) (int64, error) {
	r.nextID++
	cp := *b
	cp.ID = r.nextID
	r.bsus[cp.ID] = &cp
	return cp.ID, nil
}
func (r *memMasterRepo) UpdateBSU(context.Context, *domain.BSU, bool) error { return nil }
func (r *memMasterRepo) SetBSUActive(_ context.Context, id int64, active int, clearSession bool) error {
	if b, ok := r.bsus[id]; ok {
		b.IsActive = active
		if clearSession {
			b.Token = nil
		}
	}
	return nil
}
func (r *memMasterRepo) ActivateBSUByToken(_ context.Context, token string) (bool, error) {
	for _, b := range r.bsus {
		if b.Token != nil && *b.Token == token {
			b.IsActive = 1
			b.Token = nil
			return true, nil
		}
	}
	return false, nil
}
func (r *memMasterRepo) DeleteBSU(context.Context, int64) error { return nil }
func (r *memMasterRepo) InsertMapLocationBSU(context.Context, string, string, string, string, string) (int64, error) {
	return 1, nil
}
func (r *memMasterRepo) UpdateMapLocationBSU(context.Context, int64, string, string, string, string, string) error {
	return nil
}
func (r *memMasterRepo) ListBSUOnlineStatuses(context.Context) ([]domain.BSUOnlineStatus, error) {
	return nil, nil
}
func (r *memMasterRepo) ListBSUMapLocations(context.Context) ([]domain.BSUDetail, error) { return nil, nil }
func (r *memMasterRepo) ListKorwil(context.Context) ([]domain.Korwil, error)             { return nil, nil }
func (r *memMasterRepo) FindKorwilByID(context.Context, int64) (*domain.Korwil, error)   { return nil, nil }
func (r *memMasterRepo) ListKelurahanByKecamatan(context.Context, string) ([]string, error) {
	return nil, nil
}
func (r *memMasterRepo) ListKorlapByWilayah(context.Context, string, string) ([]domain.Korlap, error) {
	return nil, nil
}
func (r *memMasterRepo) ListKorlap(context.Context) ([]domain.Korlap, error)         { return nil, nil }
func (r *memMasterRepo) GetKorlap(context.Context, int64) (*domain.Korlap, error)    { return nil, nil }
func (r *memMasterRepo) SaveKorlap(context.Context, *domain.Korlap) error            { return nil }
func (r *memMasterRepo) DeleteKorlap(context.Context, int64) error                   { return nil }
func (r *memMasterRepo) ListPengurus(context.Context) ([]domain.Pengurus, error)     { return nil, nil }
func (r *memMasterRepo) GetPengurus(context.Context, int64) (*domain.Pengurus, error) { return nil, nil }
func (r *memMasterRepo) SavePengurus(context.Context, *domain.Pengurus) error        { return nil }
func (r *memMasterRepo) DeletePengurus(context.Context, int64) error                 { return nil }
func (r *memMasterRepo) ListLapak(context.Context) ([]domain.Lapak, error)           { return r.lapaks, nil }
func (r *memMasterRepo) ListLapakByBSU(_ context.Context, bsuID int64) (bool, []domain.Lapak, error) {
	if _, ok := r.bsus[bsuID]; !ok {
		return false, nil, nil
	}
	return true, r.lapaks, nil
}
func (r *memMasterRepo) GetLapak(context.Context, int64) (*domain.Lapak, error)     { return nil, nil }
func (r *memMasterRepo) SaveLapak(context.Context, *domain.Lapak) error             { return nil }
func (r *memMasterRepo) DeleteLapak(context.Context, int64) error                   { return nil }
func (r *memMasterRepo) ListBanners(context.Context, bool) ([]domain.Banner, error) { return r.banners, nil }
func (r *memMasterRepo) GetBanner(context.Context, int64) (*domain.Banner, error)   { return nil, nil }
func (r *memMasterRepo) SaveBanner(context.Context, *domain.Banner) (int64, error)  { return 1, nil }
func (r *memMasterRepo) SetBannerActive(context.Context, int64, int) error          { return nil }
func (r *memMasterRepo) DeleteBanner(context.Context, int64) error                  { return nil }
func (r *memMasterRepo) ListUpcomingAgenda(context.Context, time.Time) ([]domain.Agenda, error) {
	return r.agendas, nil
}

func makeTestJWT(secret string, bsuID int64) string {
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "etos", "aud": "Mobile-App",
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"data": map[string]any{"id": bsuID},
	})
	s, _ := tok.SignedString([]byte(secret))
	return s
}

func TestMasterBsuActivationAndMobileReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{BaseURL: "http://localhost:8080", JWTSecret: "w2-secret"}
	mailMock := mailer.NewMemoryMailer()
	masterRepo := newMemMasterRepo()
	masterRepo.lapaks = []domain.Lapak{{ID: 10, NamaLapak: "Lapak Patriot", AlamatLapak: "Jl. A", TipeLapak: "BSIP", Domisili: "Bekasi Barat"}}
	masterRepo.agendas = []domain.Agenda{{ID: 1, Title: "Sosialisasi", Category: "bg-primary", StartDate: "2026-12-31 08:00:00", EndDate: "2026-12-31 12:00:00", StartClock: "08:00", EndClock: "12:00", IsAllDay: false}}

	// 1. Create BSU via MasterService -> sends email with /auth/verify/:token & activates cleanly
	masterSvc := service.NewMasterService(cfg, masterRepo, mailMock)
	msg, err := masterSvc.SaveBSU(context.Background(), service.SaveBSUInput{
		NamaBSU: "BSU Mawar", EmailBSU: "mawar@bsu.id", Password: "password123", ConfirmPassword: "password123",
		HariBuka: []string{"Senin", "Kamis"}, JamBuka: "08:00", JamTutup: "16:00", Latitude: "-6.23", Longitude: "106.98",
	})
	if err != nil {
		t.Fatalf("SaveBSU failed: %v (%s)", err, msg)
	}
	// Duplicate name case-insensitive must be rejected
	if _, err := masterSvc.SaveBSU(context.Background(), service.SaveBSUInput{
		NamaBSU: "bsu mawar", EmailBSU: "other@bsu.id", Password: "password123", ConfirmPassword: "password123",
	}); err == nil {
		t.Fatal("expected duplicate BSU name rejection")
	}

	emailMsg, ok := mailMock.Last()
	if !ok {
		t.Fatal("expected activation email")
	}
	re := regexp.MustCompile(`/auth/verify/([a-f0-9]{64})`)
	m := re.FindStringSubmatch(emailMsg.Body)
	if len(m) < 2 {
		t.Fatalf("activation token not found in email: %s", emailMsg.Body)
	}

	// Setup JWT authenticated BSU #2
	tokStr := makeTestJWT(cfg.JWTSecret, 2)
	bsuAuthRepo := newMemBSUAuthRepo(&domain.BSU{ID: 2, IsActive: 1, Token: &tokStr})

	sessMgr := session.NewManager(cache.NewMemoryStore(), false)
	r := router.New(router.Dependencies{
		Cfg:          cfg,
		SessMgr:      sessMgr,
		BSUAuthRepo:  bsuAuthRepo,
		WebBSU:       webHandler.NewBSUHandler(masterSvc, masterRepo, sessMgr),
		MobileBSU:    apiHandler.NewBSUHandler(masterSvc),
		MobileLapak:  apiHandler.NewLapakHandler(masterRepo),
		MobileAgenda: apiHandler.NewAgendaHandler(masterRepo),
	})

	// Hit restored GET /auth/verify/:token route -> activates BSU
	wAct := httptest.NewRecorder()
	r.ServeHTTP(wAct, httptest.NewRequest(http.MethodGet, "/auth/verify/"+m[1], nil))
	if wAct.Code != http.StatusFound || masterRepo.bsus[2].IsActive != 1 {
		t.Fatalf("expected activation redirect & is_active=1, got code=%d active=%d", wAct.Code, masterRepo.bsus[2].IsActive)
	}

	// 2. TestMobileLapakIDOR: requesting id_user=999 while logged in as BSU #2 -> 403!
	reqIDOR := httptest.NewRequest(http.MethodGet, "/api/lapak?id_user=999", nil)
	reqIDOR.Header.Set("Authorization", "Bearer "+tokStr)
	wIDOR := httptest.NewRecorder()
	r.ServeHTTP(wIDOR, reqIDOR)
	if wIDOR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 IDOR block on /api/lapak?id_user=999, got %d", wIDOR.Code)
	}

	// Own id_user=2 succeeds
	reqOwn := httptest.NewRequest(http.MethodGet, "/api/lapak?id_user=2", nil)
	reqOwn.Header.Set("Authorization", "Bearer "+tokStr)
	wOwn := httptest.NewRecorder()
	r.ServeHTTP(wOwn, reqOwn)
	if wOwn.Code != http.StatusOK {
		t.Fatalf("expected 200 on own /api/lapak?id_user=2, got %d", wOwn.Code)
	}

	// 3. TestMobileAgendaNonNull: start_clock & end_clock must be non-null JSON strings
	reqAg := httptest.NewRequest(http.MethodGet, "/api/agenda", nil)
	reqAg.Header.Set("Authorization", "Bearer "+tokStr)
	wAg := httptest.NewRecorder()
	r.ServeHTTP(wAg, reqAg)
	if wAg.Code != http.StatusOK {
		t.Fatalf("expected 200 agenda, got %d", wAg.Code)
	}
	var ags []map[string]any
	_ = json.Unmarshal(wAg.Body.Bytes(), &ags)
	if len(ags) != 1 || ags[0]["start_clock"] != "08:00" || ags[0]["end_clock"] != "12:00" {
		t.Fatalf("unexpected agenda payload: %+v", ags)
	}

	// 4. TestMobileBsu: returns formatted jam_buka, hari, koordinat
	reqBsu := httptest.NewRequest(http.MethodGet, "/api/bsu", nil)
	reqBsu.Header.Set("Authorization", "Bearer "+tokStr)
	wBsu := httptest.NewRecorder()
	r.ServeHTTP(wBsu, reqBsu)
	if wBsu.Code != http.StatusOK {
		t.Fatalf("expected 200 /api/bsu, got %d", wBsu.Code)
	}
	var bsus []domain.MobileBSUItem
	_ = json.Unmarshal(wBsu.Body.Bytes(), &bsus)
	if len(bsus) != 1 || bsus[0].JamBuka != "08:00 - 16:00" || bsus[0].Hari != "Senin, Kamis" {
		t.Fatalf("unexpected /api/bsu response: %+v", bsus)
	}

	// 5. Verify broken legacy /api/penimbangan is removed (404)
	reqLeg := httptest.NewRequest(http.MethodGet, "/api/penimbangan", nil)
	reqLeg.Header.Set("Authorization", "Bearer "+tokStr)
	wLeg := httptest.NewRecorder()
	r.ServeHTTP(wLeg, reqLeg)
	if wLeg.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed /api/penimbangan, got %d", wLeg.Code)
	}
}

func TestMasterBSUBulkActivateDeactivate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	sessRepo := newMemLoginSessRepo()
	uid, _ := sessRepo.Register(context.Background(), 1, "Chrome", "127.0.0.1")
	rbacRepo := &memRBACRepo{subMenuCount: 1}
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init: %v", err)
	}

	tok1, tok2, tok3 := "tok-1", "tok-2", "tok-3"
	masterRepo := newMemMasterRepo()
	masterRepo.bsus[1] = &domain.BSU{ID: 1, NamaBSU: "BSU Satu", IsActive: 1, Token: &tok1}
	masterRepo.bsus[2] = &domain.BSU{ID: 2, NamaBSU: "BSU Dua", IsActive: 1, Token: &tok2}
	masterRepo.bsus[3] = &domain.BSU{ID: 3, NamaBSU: "BSU Tiga", IsActive: 1, Token: &tok3}

	masterSvc := service.NewMasterService(&config.Config{BaseURL: "http://localhost:8080"}, masterRepo, mailer.NewMemoryMailer())
	engine := router.New(router.Dependencies{
		Cfg:           &config.Config{CookieSec: false},
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      rbacRepo,
		WebRenderer:   tpl,
		WebBSU:        webHandler.NewBSUHandler(masterSvc, masterRepo, sessMgr),
	})

	// Seed admin session
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, DeviceUID: uid,
	})
	sessCookies := wInit.Result().Cookies()

	// 1. GET /manage/bsu renders checklist & bulk action controls
	getReq := httptest.NewRequest(http.MethodGet, "/manage/bsu", nil)
	getReq.Header.Set("Accept", "text/html")
	for _, ck := range sessCookies {
		getReq.AddCookie(ck)
	}
	getW := httptest.NewRecorder()
	engine.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("GET /manage/bsu failed: %d", getW.Code)
	}
	body := getW.Body.String()
	for _, want := range []string{"check-all-bsu", "bulk-bsu-toolbar", "/manage/bsu/bulk-status", "btn-bulk-activate", "btn-bulk-deactivate"} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET /manage/bsu HTML missing %q", want)
		}
	}
	var csrfCookie *http.Cookie
	for _, ck := range getW.Result().Cookies() {
		if ck.Name == middleware.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatalf("expected CSRF cookie on GET /manage/bsu")
	}

	// 2. Bulk deactivate BSU #1 and #2 via form POST
	form := url.Values{
		middleware.CSRFFormField: {csrfCookie.Value},
		"action":                 {"deactivate"},
		"ids[]":                  {"1", "2", "1"}, // duplicate ID should be deduplicated
	}
	deactReq := httptest.NewRequest(http.MethodPost, "/manage/bsu/bulk-status", strings.NewReader(form.Encode()))
	deactReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, ck := range sessCookies {
		deactReq.AddCookie(ck)
	}
	deactReq.AddCookie(csrfCookie)
	deactW := httptest.NewRecorder()
	engine.ServeHTTP(deactW, deactReq)
	if deactW.Code != http.StatusFound || deactW.Header().Get("Location") != "/manage/bsu" {
		t.Fatalf("expected 302 redirect to /manage/bsu, got %d loc=%q", deactW.Code, deactW.Header().Get("Location"))
	}
	if masterRepo.bsus[1].IsActive != 0 || masterRepo.bsus[1].Token != nil {
		t.Fatalf("expected BSU #1 deactivated and token cleared, got %+v", masterRepo.bsus[1])
	}
	if masterRepo.bsus[2].IsActive != 0 || masterRepo.bsus[2].Token != nil {
		t.Fatalf("expected BSU #2 deactivated and token cleared, got %+v", masterRepo.bsus[2])
	}
	if masterRepo.bsus[3].IsActive != 1 || masterRepo.bsus[3].Token == nil {
		t.Fatalf("expected BSU #3 untouched, got %+v", masterRepo.bsus[3])
	}

	// 2b. Verify flash notification appears ONCE on the next HTML page render and is consumed thereafter
	firstViewReq := httptest.NewRequest(http.MethodGet, "/manage/bsu", nil)
	firstViewReq.Header.Set("Accept", "text/html")
	for _, ck := range sessCookies {
		firstViewReq.AddCookie(ck)
	}
	firstViewW := httptest.NewRecorder()
	engine.ServeHTTP(firstViewW, firstViewReq)
	if !strings.Contains(firstViewW.Body.String(), "2 BSU berhasil dinonaktifkan.") {
		t.Fatalf("expected flash message on first GET /manage/bsu after bulk deactivate")
	}

	secondViewReq := httptest.NewRequest(http.MethodGet, "/manage/bsu", nil)
	secondViewReq.Header.Set("Accept", "text/html")
	for _, ck := range sessCookies {
		secondViewReq.AddCookie(ck)
	}
	secondViewW := httptest.NewRecorder()
	engine.ServeHTTP(secondViewW, secondViewReq)
	if strings.Contains(secondViewW.Body.String(), "2 BSU berhasil dinonaktifkan.") {
		t.Fatalf("flash message must NOT persist on subsequent page loads")
	}

	// 3. Bulk reactivate BSU #1 and #2 via AJAX comma-separated IDs
	formAct := url.Values{
		middleware.CSRFFormField: {csrfCookie.Value},
		"action":                 {"activate"},
		"ids":                    {"1,2"},
	}
	actReq := httptest.NewRequest(http.MethodPost, "/manage/bsu/bulk-status", strings.NewReader(formAct.Encode()))
	actReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	actReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range sessCookies {
		actReq.AddCookie(ck)
	}
	actReq.AddCookie(csrfCookie)
	actW := httptest.NewRecorder()
	engine.ServeHTTP(actW, actReq)
	if actW.Code != http.StatusOK || !strings.Contains(actW.Body.String(), `"count":2`) {
		t.Fatalf("expected 200 JSON count=2, got %d: %s", actW.Code, actW.Body.String())
	}
	if masterRepo.bsus[1].IsActive != 1 || masterRepo.bsus[2].IsActive != 1 {
		t.Fatalf("expected BSU #1 and #2 reactivated")
	}

	// 4. Empty IDs returns 422 on AJAX
	formEmpty := url.Values{
		middleware.CSRFFormField: {csrfCookie.Value},
		"action":                 {"deactivate"},
	}
	emptyReq := httptest.NewRequest(http.MethodPost, "/manage/bsu/bulk-status", strings.NewReader(formEmpty.Encode()))
	emptyReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	emptyReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range sessCookies {
		emptyReq.AddCookie(ck)
	}
	emptyReq.AddCookie(csrfCookie)
	emptyW := httptest.NewRecorder()
	engine.ServeHTTP(emptyW, emptyReq)
	if emptyW.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for empty ids, got %d", emptyW.Code)
	}

	// 5. Verify MySQLMasterRepo.SetBSUActiveBulk batched SQL query
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	sqlRepo := repository.NewMySQLMasterRepo(db)

	mock.ExpectExec(`UPDATE m_bsu SET is_active=\?, token=NULL, last_ping=NULL, updated_at=\? WHERE id IN \(\?,\?\)`).
		WithArgs(0, sqlmock.AnyArg(), int64(10), int64(20)).
		WillReturnResult(sqlmock.NewResult(0, 2))
	n, err := sqlRepo.SetBSUActiveBulk(context.Background(), []int64{10, 20}, 0, true)
	if err != nil || n != 2 {
		t.Fatalf("SetBSUActiveBulk(deactivate) got n=%d err=%v", n, err)
	}

	mock.ExpectExec(`UPDATE m_bsu SET is_active=\?, updated_at=\? WHERE id IN \(\?,\?\)`).
		WithArgs(1, sqlmock.AnyArg(), int64(10), int64(20)).
		WillReturnResult(sqlmock.NewResult(0, 2))
	n, err = sqlRepo.SetBSUActiveBulk(context.Background(), []int64{10, 20}, 1, false)
	if err != nil || n != 2 {
		t.Fatalf("SetBSUActiveBulk(activate) got n=%d err=%v", n, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
