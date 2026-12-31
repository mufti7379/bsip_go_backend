package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"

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
func (r *memMasterRepo) SetBSUActive(context.Context, int64, int, bool) error { return nil }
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
