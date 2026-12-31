package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	apiHandler "bsip-backend/internal/handler/api"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type memBSUAuthRepo struct {
	mu    sync.Mutex
	bsus  map[int64]*domain.BSU
	sums  map[int64]float64
}

func newMemBSUAuthRepo(seed ...*domain.BSU) *memBSUAuthRepo {
	r := &memBSUAuthRepo{bsus: make(map[int64]*domain.BSU), sums: make(map[int64]float64)}
	for _, b := range seed {
		cp := *b
		r.bsus[b.ID] = &cp
	}
	return r
}

func (r *memBSUAuthRepo) FindByEmail(_ context.Context, email string) (*domain.BSU, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.bsus {
		if b.EmailBSU == email {
			cp := *b
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memBSUAuthRepo) FindByID(_ context.Context, id int64) (*domain.BSU, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.bsus[id]
	if !ok {
		return nil, nil
	}
	cp := *b
	return &cp, nil
}
func (r *memBSUAuthRepo) ExistsEmailOtherThan(_ context.Context, email string, excludeID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.bsus {
		if b.EmailBSU == email && b.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}
func (r *memBSUAuthRepo) SumPenimbanganByBSU(_ context.Context, bsuID int64) (float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sums[bsuID], nil
}
func (r *memBSUAuthRepo) UpdateLoginSession(_ context.Context, bsuID int64, token string, ping time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bsus[bsuID]; ok {
		t := token
		b.Token = &t
		p := ping
		b.LastPing = &p
	}
	return nil
}
func (r *memBSUAuthRepo) UpdateLastPing(_ context.Context, bsuID int64, ping time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bsus[bsuID]; ok {
		p := ping
		b.LastPing = &p
	}
	return nil
}
func (r *memBSUAuthRepo) ClearLoginSession(_ context.Context, bsuID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bsus[bsuID]; ok {
		b.Token = nil
		b.LastPing = nil
	}
	return nil
}
func (r *memBSUAuthRepo) UpdateProfile(_ context.Context, bsu *domain.BSU) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *bsu
	r.bsus[bsu.ID] = &cp
	return nil
}
func (r *memBSUAuthRepo) UpdatePassword(_ context.Context, bsuID int64, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bsus[bsuID]; ok {
		b.Password = hash
	}
	return nil
}

func TestMobileLoginJWTSingleDeviceAndProfile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Generate bcrypt hash and convert prefix $2a$ -> $2y$ to prove PHP bcrypt compatibility.
	rawHash, _ := bcrypt.GenerateFromPassword([]byte("bsupass123"), bcrypt.DefaultCost)
	phpHash := "$2y$" + string(rawHash[4:])

	cfg := &config.Config{JWTSecret: "test-jwt-secret-key", CookieSec: false}
	repo := newMemBSUAuthRepo(
		&domain.BSU{
			ID: 101, EmailBSU: "melati@bsu.id", Password: phpHash, NamaBSU: "BSU Melati", SK: "SK-001",
			NamaPIC: "Ibu Sari", Alamat: "Jl. Melati 1", Latitude: "-6.2349", Longitude: "106.9896",
			JumlahNasabah: 40, HariBuka: "Senin,Rabu", JamBuka: "08:00:00", JamTutup: "15:00:00", IsActive: 1,
		},
		&domain.BSU{
			ID: 102, EmailBSU: "nonaktif@bsu.id", Password: phpHash, NamaBSU: "BSU Nonaktif", IsActive: 0,
		},
	)
	repo.sums[101] = 245.5

	svc := service.NewMobileAuthService(cfg, repo, cache.NewMemoryStore())
	r := router.New(router.Dependencies{
		Cfg:         cfg,
		BSUAuthRepo: repo,
		MobileAuth:  apiHandler.NewAuthHandler(svc),
		Heartbeat:   apiHandler.NewHeartbeatHandler(svc),
	})

	postJSON := func(path string, payload any, token string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. Inactive account returns 403 ONLY after valid password
	w := postJSON("/api/login", map[string]string{"email_bsu": "nonaktif@bsu.id", "password": "wrong"}, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password on inactive account (anti-enumeration), got %d", w.Code)
	}
	w = postJSON("/api/login", map[string]string{"email_bsu": "nonaktif@bsu.id", "password": "bsupass123"}, "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for inactive account with valid password, got %d", w.Code)
	}

	// 2. Login device A with PHP $2y$ hash succeeds
	w1 := postJSON("/api/login", map[string]string{"email_bsu": "melati@bsu.id", "password": "bsupass123"}, "")
	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d body=%s", w1.Code, w1.Body.String())
	}
	var loginA struct {
		Status string                   `json:"status"`
		Token  string                   `json:"token"`
		User   domain.MobileUserPayload `json:"user"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &loginA)
	if loginA.Token == "" || loginA.User.ID != 101 || loginA.User.TPenimbangan != 245.5 {
		t.Fatalf("unexpected login response: %+v", loginA)
	}

	// 3. Login device B (sleep 1s so iat differs -> token differs) invalidates device A
	time.Sleep(1100 * time.Millisecond)
	w2 := postJSON("/api/login", map[string]string{"email_bsu": "melati@bsu.id", "password": "bsupass123"}, "")
	var loginB struct{ Token string `json:"token"` }
	_ = json.Unmarshal(w2.Body.Bytes(), &loginB)

	reqOld := httptest.NewRequest(http.MethodGet, "/api/profile", nil)
	reqOld.Header.Set("Authorization", "Bearer "+loginA.Token)
	wOld := httptest.NewRecorder()
	r.ServeHTTP(wOld, reqOld)
	if wOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected old token to be rejected 401 Logged Out, got %d", wOld.Code)
	}

	// 4. Device B updates profile omitting latitude/longitude -> strict MySQL values preserved!
	wUpd := postJSON("/api/profile", map[string]any{
		"nama_pic":  "Ibu Sari Baru",
		"email":     "melati@bsu.id",
		"alamat":    "Jl. Melati No. 9",
		"nasabah":   55,
		"hari_buka": []string{"Senin", "Jumat", "HariInvalid"},
		"jam_buka":  "09:00",
		"jam_tutup": "16:30",
	}, loginB.Token)
	if wUpd.Code != http.StatusOK {
		t.Fatalf("expected 200 update profile, got %d body=%s", wUpd.Code, wUpd.Body.String())
	}
	var profResp struct {
		Status string                   `json:"status"`
		User   domain.MobileUserPayload `json:"user"`
	}
	_ = json.Unmarshal(wUpd.Body.Bytes(), &profResp)
	if profResp.User.Nama != "Ibu Sari Baru" || *profResp.User.HariBuka != "Senin,Jumat" || profResp.User.Latitude == nil {
		t.Fatalf("unexpected updated profile: %+v", profResp.User)
	}

	// 5. Heartbeat returns server_time & t_penimbangan
	wHb := postJSON("/api/heartbeat", nil, loginB.Token)
	if wHb.Code != http.StatusOK {
		t.Fatalf("expected 200 heartbeat, got %d", wHb.Code)
	}
	var hb map[string]any
	_ = json.Unmarshal(wHb.Body.Bytes(), &hb)
	if hb["t_penimbangan"] != 245.5 {
		t.Fatalf("expected t_penimbangan=245.5, got %v", hb["t_penimbangan"])
	}

	// 6. Logout clears token -> subsequent request gets 401
	wOut := postJSON("/api/logout", nil, loginB.Token)
	if wOut.Code != http.StatusOK {
		t.Fatalf("expected 200 logout, got %d", wOut.Code)
	}
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/profile", nil)
	reqAfter.Header.Set("Authorization", "Bearer "+loginB.Token)
	wAfter := httptest.NewRecorder()
	r.ServeHTTP(wAfter, reqAfter)
	if wAfter.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", wAfter.Code)
	}
}

func TestMobileLoginLockoutCaseInsensitive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{JWTSecret: "secret"}
	repo := newMemBSUAuthRepo()
	svc := service.NewMobileAuthService(cfg, repo, cache.NewMemoryStore())
	r := router.New(router.Dependencies{
		Cfg:         cfg,
		BSUAuthRepo: repo,
		MobileAuth:  apiHandler.NewAuthHandler(svc),
	})

	for i := 0; i < 5; i++ {
		email := "Test@BSU.id"
		if i%2 == 1 {
			email = "test@bsu.id"
		}
		b, _ := json.Marshal(map[string]string{"email_bsu": email, "password": "wrong"})
		req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, w.Code)
		}
	}

	// 6th attempt must be 429 regardless of casing
	b, _ := json.Marshal(map[string]string{"email_bsu": "TEST@BSU.ID", "password": "wrong"})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout on 6th attempt, got %d", w.Code)
	}
}
