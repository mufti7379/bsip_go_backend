package tests

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/totp"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// ---------- In-Memory Test Repositories for Deterministic W1-T2 Tests ----------

type memUserRepo struct {
	mu    sync.Mutex
	next  int64
	users map[int64]*domain.User
}

func newMemUserRepo(seed ...*domain.User) *memUserRepo {
	r := &memUserRepo{next: 10, users: make(map[int64]*domain.User)}
	for _, u := range seed {
		cp := *u
		r.users[u.ID] = &cp
	}
	return r
}

func (r *memUserRepo) FindByEmail(_ context.Context, email string) (*domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if strings.EqualFold(u.Email, email) {
			cp := *u
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memUserRepo) FindByID(_ context.Context, id int64) (*domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}
func (r *memUserRepo) ListAll(_ context.Context) ([]domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.User
	for _, u := range r.users {
		out = append(out, *u)
	}
	return out, nil
}
func (r *memUserRepo) Create(_ context.Context, u *domain.User) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	cp := *u
	cp.ID = r.next
	r.users[cp.ID] = &cp
	return cp.ID, nil
}
func (r *memUserRepo) Update(_ context.Context, u *domain.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.users[u.ID]
	if !ok {
		return nil
	}
	cur.Email = u.Email
	cur.NamaLengkap = u.NamaLengkap
	cur.Jabatan = u.Jabatan
	cur.RoleID = u.RoleID
	cur.IsActive = u.IsActive
	if u.Password != "" {
		cur.Password = u.Password
	}
	return nil
}
func (r *memUserRepo) UpdateProfile(_ context.Context, id int64, nama, jabatan string, pwHash *string, foto *string, updateFoto bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.users[id]; ok {
		cur.NamaLengkap = nama
		cur.Jabatan = jabatan
		if pwHash != nil {
			cur.Password = *pwHash
		}
		if updateFoto {
			cur.Foto = foto
		}
	}
	return nil
}
func (r *memUserRepo) UpdatePasswordByEmail(_ context.Context, email, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if strings.EqualFold(u.Email, email) {
			u.Password = hash
		}
	}
	return nil
}
func (r *memUserRepo) Delete(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.users, id)
	return nil
}

type memLoginSessRepo struct {
	mu   sync.Mutex
	next int64
	rows map[int64]*domain.LoginSession
}

func newMemLoginSessRepo() *memLoginSessRepo {
	return &memLoginSessRepo{rows: make(map[int64]*domain.LoginSession)}
}

func (r *memLoginSessRepo) Register(_ context.Context, userID int64, label, ip string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	uid := hex.EncodeToString(b)
	r.next++
	now := time.Now().Add(time.Duration(r.next) * time.Millisecond)
	r.rows[r.next] = &domain.LoginSession{
		ID: r.next, SessionID: uid, UserID: userID, DeviceLabel: label, IPAddress: ip, CreatedAt: now, LastActivity: now,
	}

	var userRows []*domain.LoginSession
	for _, s := range r.rows {
		if s.UserID == userID {
			userRows = append(userRows, s)
		}
	}
	sort.Slice(userRows, func(i, j int) bool { return userRows[i].LastActivity.Before(userRows[j].LastActivity) })
	for len(userRows) > domain.MaxDevices {
		oldest := userRows[0]
		delete(r.rows, oldest.ID)
		userRows = userRows[1:]
	}
	return uid, nil
}
func (r *memLoginSessRepo) ListForUser(_ context.Context, userID int64) ([]domain.LoginSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.LoginSession
	for _, s := range r.rows {
		if s.UserID == userID {
			out = append(out, *s)
		}
	}
	return out, nil
}
func (r *memLoginSessRepo) IsRevoked(_ context.Context, uid string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.rows {
		if s.SessionID == uid {
			return false
		}
	}
	return true
}
func (r *memLoginSessRepo) DeleteForUser(_ context.Context, id, userID int64, currentUID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.rows[id]
	if !ok || s.UserID != userID || s.SessionID == currentUID {
		return false, nil
	}
	delete(r.rows, id)
	return true, nil
}
func (r *memLoginSessRepo) DeleteByDeviceUID(_ context.Context, uid string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.rows {
		if s.SessionID == uid {
			delete(r.rows, id)
		}
	}
	return nil
}
func (r *memLoginSessRepo) DeleteAllForUser(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.rows {
		if s.UserID == userID {
			delete(r.rows, id)
		}
	}
	return nil
}
func (r *memLoginSessRepo) DeleteOtherDevicesForUser(_ context.Context, userID int64, currentUID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.rows {
		if s.UserID == userID && s.SessionID != currentUID {
			delete(r.rows, id)
		}
	}
	return nil
}

type memOTPRepo struct {
	mu   sync.Mutex
	next int64
	rows map[int64]*domain.LoginOTP
}

type memTOTPRepo struct {
	mu   sync.Mutex
	rows map[int64]*domain.UserTOTP
}

func newMemTOTPRepo() *memTOTPRepo { return &memTOTPRepo{rows: make(map[int64]*domain.UserTOTP)} }

func (r *memTOTPRepo) FindByUserID(_ context.Context, userID int64) (*domain.UserTOTP, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[userID]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}
func (r *memTOTPRepo) Upsert(_ context.Context, rec *domain.UserTOTP) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *rec
	r.rows[rec.UserID] = &cp
	return nil
}
func (r *memTOTPRepo) Enable(_ context.Context, userID int64, verifiedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rec, ok := r.rows[userID]; ok {
		rec.Enabled = true
		t := verifiedAt
		rec.VerifiedAt = &t
		rec.UpdatedAt = verifiedAt
	}
	return nil
}
func (r *memTOTPRepo) DeleteByUserID(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, userID)
	return nil
}

type memTOTPResetRepo struct {
	mu   sync.Mutex
	next int64
	rows map[int64]*domain.TOTPReset
}

func newMemTOTPResetRepo() *memTOTPResetRepo {
	return &memTOTPResetRepo{rows: make(map[int64]*domain.TOTPReset)}
}

func (r *memTOTPResetRepo) ReplaceForUser(_ context.Context, rec *domain.TOTPReset) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, row := range r.rows {
		if row.UserID == rec.UserID {
			delete(r.rows, id)
		}
	}
	r.next++
	cp := *rec
	cp.ID = r.next
	r.rows[cp.ID] = &cp
	return nil
}
func (r *memTOTPResetRepo) FindValidByTokenHash(_ context.Context, tokenHash string, now time.Time) (*domain.TOTPReset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.rows {
		if row.TokenHash == tokenHash && !row.ExpiredAt.Before(now) {
			cp := *row
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memTOTPResetRepo) DeleteByID(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, id)
	return nil
}
func (r *memTOTPResetRepo) DeleteByUserID(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, row := range r.rows {
		if row.UserID == userID {
			delete(r.rows, id)
		}
	}
	return nil
}

func newMemOTPRepo() *memOTPRepo { return &memOTPRepo{rows: make(map[int64]*domain.LoginOTP)} }

func (r *memOTPRepo) ReplaceForUser(_ context.Context, otp *domain.LoginOTP) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, o := range r.rows {
		if o.UserID == otp.UserID {
			delete(r.rows, id)
		}
	}
	r.next++
	cp := *otp
	cp.ID = r.next
	r.rows[cp.ID] = &cp
	return nil
}
func (r *memOTPRepo) FindActiveLatest(_ context.Context, userID int64, now time.Time) (*domain.LoginOTP, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var best *domain.LoginOTP
	for _, o := range r.rows {
		if o.UserID == userID && !o.ExpiredAt.Before(now) {
			if best == nil || o.ID > best.ID {
				cp := *o
				best = &cp
			}
		}
	}
	return best, nil
}
func (r *memOTPRepo) IncrementAttempts(_ context.Context, id int64, attempts int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o, ok := r.rows[id]; ok {
		o.Attempts = attempts
	}
	return nil
}
func (r *memOTPRepo) DeleteByID(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, id)
	return nil
}
func (r *memOTPRepo) DeleteByUserID(_ context.Context, userID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, o := range r.rows {
		if o.UserID == userID {
			delete(r.rows, id)
		}
	}
	return nil
}

type memResetRepo struct {
	mu   sync.Mutex
	next int64
	rows map[int64]*domain.PasswordReset
}

func newMemResetRepo() *memResetRepo { return &memResetRepo{rows: make(map[int64]*domain.PasswordReset)} }

func (r *memResetRepo) ReplaceForEmail(_ context.Context, pr *domain.PasswordReset) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, x := range r.rows {
		if x.Email == pr.Email {
			delete(r.rows, id)
		}
	}
	r.next++
	cp := *pr
	cp.ID = r.next
	r.rows[cp.ID] = &cp
	return nil
}
func (r *memResetRepo) FindValidByTokenHash(_ context.Context, hash string, now time.Time) (*domain.PasswordReset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.TokenHash == hash && !x.ExpiredAt.Before(now) {
			cp := *x
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memResetRepo) DeleteByID(_ context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, id)
	return nil
}

type memRBACRepo struct {
	allowedSubmenus map[int]map[string]domain.ActionPermissions
	subMenuCount    int
}

func (r *memRBACRepo) ListRoles(context.Context) ([]domain.Role, error)                { return nil, nil }
func (r *memRBACRepo) FindRoleByID(context.Context, int) (*domain.Role, error)         { return nil, nil }
func (r *memRBACRepo) CreateRole(context.Context, string) (int, error)                 { return 1, nil }
func (r *memRBACRepo) UpdateRole(context.Context, int, string) error                   { return nil }
func (r *memRBACRepo) DeleteRole(context.Context, int) error                           { return nil }
func (r *memRBACRepo) ListMenus(context.Context) ([]domain.Menu, error)                { return nil, nil }
func (r *memRBACRepo) ListSubMenus(context.Context) ([]domain.SubMenu, error)          { return nil, nil }
func (r *memRBACRepo) GetSidebarTree(context.Context, int) ([]domain.SidebarGroup, error) { return nil, nil }
func (r *memRBACRepo) GetFullSidebarTree(context.Context) ([]domain.Menu, error)       { return nil, nil }
func (r *memRBACRepo) ToggleMenuAccess(context.Context, int, int) (bool, error)        { return true, nil }
func (r *memRBACRepo) ToggleSubmenuAccess(context.Context, int, int) (bool, error)     { return true, nil }
func (r *memRBACRepo) CountSubMenus(context.Context) (int, error)                      { return r.subMenuCount, nil }
func (r *memRBACRepo) HasSubmenuAccess(_ context.Context, roleID int, uri string) (bool, error) {
	u := strings.Trim(uri, "/")
	if m, ok := r.allowedSubmenus[roleID]; ok {
		_, ok2 := m[u]
		return ok2, nil
	}
	return false, nil
}
func (r *memRBACRepo) GetActionPermissions(_ context.Context, roleID int, uri string) (domain.ActionPermissions, error) {
	if roleID == domain.RoleSuperAdmin {
		return domain.ActionPermissions{CanCreate: true, CanRead: true, CanUpdate: true, CanDelete: true}, nil
	}
	u := strings.Trim(uri, "/")
	if m, ok := r.allowedSubmenus[roleID]; ok {
		if p, ok2 := m[u]; ok2 {
			return p, nil
		}
	}
	return domain.ActionPermissions{CanRead: true}, nil
}

// ---------- Tests ----------

func TestWebAuthOTPAndDeviceLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pwHash, _ := bcrypt.GenerateFromPassword([]byte("Secret123!"), bcrypt.DefaultCost)
	cfg := &config.Config{BaseURL: "http://localhost:8080", CookieSec: false}
	cacheStore := cache.NewMemoryStore()
	mailMock := mailer.NewMemoryMailer()
	userRepo := newMemUserRepo(&domain.User{
		ID: 1, Email: "admin@bsip.id", Password: string(pwHash), NamaLengkap: "Admin BSIP", RoleID: domain.RoleAdmin, IsActive: 1,
	})
	sessRepo := newMemLoginSessRepo()
	otpRepo := newMemOTPRepo()
	resetRepo := newMemResetRepo()
	rbacRepo := &memRBACRepo{
		subMenuCount: 1,
		allowedSubmenus: map[int]map[string]domain.ActionPermissions{
			domain.RoleAdmin: {"manage/bsu": {CanCreate: true, CanRead: true, CanUpdate: true, CanDelete: true}},
		},
	}
	sessMgr := session.NewManager(cacheStore, false)
	webAuthSvc := service.NewWebAuthService(cfg, userRepo, sessRepo, otpRepo, resetRepo, cacheStore, mailMock)
	rbacSvc := service.NewRBACService(rbacRepo, userRepo, sessRepo)

	r := router.New(router.Dependencies{
		Cfg:           cfg,
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      rbacRepo,
		WebAuth:       webHandler.NewAuthHandler(webAuthSvc, sessMgr, userRepo, sessRepo),
		WebProfile:    webHandler.NewProfileHandler(userRepo, rbacRepo, sessRepo, sessMgr, nil),
		WebSystem:     webHandler.NewSystemHandler(rbacSvc, rbacRepo, userRepo, sessMgr),
	})

	// Helper to perform full 2FA login and return authenticated cookies
	otpRe := regexp.MustCompile(`(\d{6})`)
	loginOnce := func() []*http.Cookie {
		// Step 0: GET /login to acquire CSRF cookie
		w0 := httptest.NewRecorder()
		r.ServeHTTP(w0, httptest.NewRequest(http.MethodGet, "/login", nil))
		var csrfCookie *http.Cookie
		for _, ck := range w0.Result().Cookies() {
			if ck.Name == middleware.CSRFCookieName {
				csrfCookie = ck
			}
		}
		if csrfCookie == nil {
			t.Fatal("missing CSRF cookie on GET /login")
		}

		// Step 1: POST /login
		form := url.Values{"email": {"admin@bsip.id"}, "password": {"Secret123!"}, middleware.CSRFFormField: {csrfCookie.Value}}
		req1 := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req1.AddCookie(csrfCookie)
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusFound || w1.Header().Get("Location") != "/login/otp" {
			t.Fatalf("expected 302 -> /login/otp, got %d -> %s", w1.Code, w1.Header().Get("Location"))
		}

		// Extract 6-digit OTP from dispatched email
		msg, ok := mailMock.Last()
		if !ok {
			t.Fatal("expected OTP email to be dispatched")
		}
		m := otpRe.FindStringSubmatch(msg.Body)
		if len(m) < 2 {
			t.Fatalf("could not find 6-digit OTP in email body: %s", msg.Body)
		}
		otpCode := m[1]

		// Step 2: POST /login/otp
		form2 := url.Values{"otp": {otpCode}, middleware.CSRFFormField: {csrfCookie.Value}}
		req2 := httptest.NewRequest(http.MethodPost, "/login/otp", strings.NewReader(form2.Encode()))
		req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req2.AddCookie(csrfCookie)
		for _, ck := range w1.Result().Cookies() {
			req2.AddCookie(ck)
		}
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusFound || w2.Header().Get("Location") != "/dashboard" {
			t.Fatalf("expected 302 -> /dashboard after OTP, got %d -> %s", w2.Code, w2.Header().Get("Location"))
		}
		return append([]*http.Cookie{csrfCookie}, w2.Result().Cookies()...)
	}

	// Login 4 times -> MAX_DEVICES=3 evicts device 1!
	dev1 := loginOnce()
	_ = loginOnce()
	_ = loginOnce()
	dev4 := loginOnce()

	// Device 4 can access /profile
	req4 := httptest.NewRequest(http.MethodGet, "/profile", nil)
	for _, ck := range dev4 {
		req4.AddCookie(ck)
	}
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, req4)
	if w4.Code != http.StatusOK {
		t.Fatalf("expected device 4 to access /profile (200), got %d", w4.Code)
	}

	// Device 1 was evicted -> forced redirect to /login!
	req1 := httptest.NewRequest(http.MethodGet, "/profile", nil)
	for _, ck := range dev1 {
		req1.AddCookie(ck)
	}
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusFound || w1.Header().Get("Location") != "/login" {
		t.Fatalf("expected evicted device 1 to redirect to /login, got %d -> %s", w1.Code, w1.Header().Get("Location"))
	}
}

func TestPasswordResetRevokesAllDevices(t *testing.T) {
	ctx := context.Background()
	pwHash, _ := bcrypt.GenerateFromPassword([]byte("OldPass123!"), bcrypt.DefaultCost)
	cfg := &config.Config{BaseURL: "http://localhost:8080"}
	cacheStore := cache.NewMemoryStore()
	mailMock := mailer.NewMemoryMailer()
	userRepo := newMemUserRepo(&domain.User{ID: 7, Email: "u7@bsip.id", Password: string(pwHash), RoleID: 2, IsActive: 1})
	sessRepo := newMemLoginSessRepo()
	otpRepo := newMemOTPRepo()
	resetRepo := newMemResetRepo()

	uid, _ := sessRepo.Register(ctx, 7, "Chrome di Windows", "127.0.0.1")
	if sessRepo.IsRevoked(ctx, uid) {
		t.Fatal("device should be active before reset")
	}

	svc := service.NewWebAuthService(cfg, userRepo, sessRepo, otpRepo, resetRepo, cacheStore, mailMock)
	svc.RequestPasswordReset(ctx, "u7@bsip.id")

	msg, ok := mailMock.Last()
	if !ok {
		t.Fatal("expected reset email")
	}
	tokRe := regexp.MustCompile(`token=([a-f0-9]{64})`)
	m := tokRe.FindStringSubmatch(msg.Body)
	if len(m) < 2 {
		t.Fatalf("token not found in email: %s", msg.Body)
	}
	if _, err := svc.ResetPassword(ctx, m[1], "NewPass456!", "NewPass456!"); err != nil {
		t.Fatalf("reset password failed: %v", err)
	}
	if !sessRepo.IsRevoked(ctx, uid) {
		t.Fatal("expected all devices to be revoked after password reset")
	}
}

func TestRBACParentMenuAndCheckAction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	sessRepo := newMemLoginSessRepo()
	uidRole2, _ := sessRepo.Register(ctx, 2, "Chrome", "127.0.0.1")

	rbacRepo := &memRBACRepo{
		subMenuCount: 2,
		allowedSubmenus: map[int]map[string]domain.ActionPermissions{
			domain.RoleAdmin: {
				"manage/bsu": {CanCreate: true, CanRead: true, CanUpdate: true, CanDelete: false},
			},
		},
	}

	// Verify normalized CheckAction handles both leading-slash and no-slash URLs
	rbacSvc := service.NewRBACService(rbacRepo, newMemUserRepo(), sessRepo)
	canCreate, _ := rbacSvc.CheckAction(ctx, domain.RoleAdmin, "/manage/bsu", "c")
	canDelete, _ := rbacSvc.CheckAction(ctx, domain.RoleAdmin, "manage/bsu", "d")
	if !canCreate || canDelete {
		t.Fatalf("expected canCreate=true, canDelete=false; got %v, %v", canCreate, canDelete)
	}

	// Verify parameterized sub-route (/manage/bsu/get/:id) passes RBAC via parent menuURL "manage/bsu"
	r := gin.New()
	r.GET("/manage/bsu/get/:id",
		middleware.RequireWebAuth(sessMgr, sessRepo, domain.RoleSuperAdmin, domain.RoleAdmin),
		middleware.RequireRBAC(rbacRepo, "manage/bsu"),
		func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"id": c.Param("id")}) },
	)

	// Seed session cookie for Role 2
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 2, Email: "op@bsip.id", RoleID: domain.RoleAdmin, DeviceUID: uidRole2,
	})

	req := httptest.NewRequest(http.MethodGet, "/manage/bsu/get/42", nil)
	for _, ck := range wInit.Result().Cookies() {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected Role 2 to pass parent-menu RBAC on /manage/bsu/get/42, got %d", w.Code)
	}
}

func TestTOTPAuthenticatorLoginAndLostPhoneSMTPRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	pwHash, _ := bcrypt.GenerateFromPassword([]byte("Secret123!"), bcrypt.DefaultCost)
	cfg := &config.Config{BaseURL: "https://akun.bsi-patriot.id", JWTSecret: "test-jwt-secret-key-at-least-32-chars"}
	cacheStore := cache.NewMemoryStore()
	mailMock := mailer.NewMemoryMailer()
	userRepo := newMemUserRepo(&domain.User{
		ID: 11, Email: "operator@bsip.id", Password: string(pwHash), NamaLengkap: "Operator BSIP", RoleID: domain.RoleAdmin, IsActive: 1,
	})
	sessRepo := newMemLoginSessRepo()
	otpRepo := newMemOTPRepo()
	resetRepo := newMemResetRepo()
	totpRepo := newMemTOTPRepo()
	totpResetRepo := newMemTOTPResetRepo()
	rbacRepo := &memRBACRepo{subMenuCount: 1}
	sessMgr := session.NewManager(cacheStore, false)
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("renderer init: %v", err)
	}

	webAuthSvc := service.NewWebAuthService(cfg, userRepo, sessRepo, otpRepo, resetRepo, cacheStore, mailMock).
		WithTOTP(totpRepo, totpResetRepo)

	r := router.New(router.Dependencies{
		Cfg:           cfg,
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      rbacRepo,
		WebRenderer:   tpl,
		WebAuth:       webHandler.NewAuthHandler(webAuthSvc, sessMgr, userRepo, sessRepo),
		WebProfile:    webHandler.NewProfileHandler(userRepo, rbacRepo, sessRepo, sessMgr, nil).WithWebAuthService(webAuthSvc),
	})

	// Step 0: Acquire CSRF cookie
	w0 := httptest.NewRecorder()
	r.ServeHTTP(w0, httptest.NewRequest(http.MethodGet, "/login", nil))
	var csrfCookie *http.Cookie
	for _, ck := range w0.Result().Cookies() {
		if ck.Name == middleware.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatal("missing CSRF cookie")
	}

	// Step 1: First login with email + password -> redirects to /login/otp WITHOUT sending SMTP email
	form1 := url.Values{"email": {"operator@bsip.id"}, "password": {"Secret123!"}, middleware.CSRFFormField: {csrfCookie.Value}}
	req1 := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form1.Encode()))
	req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req1.AddCookie(csrfCookie)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusFound || w1.Header().Get("Location") != "/login/otp" {
		t.Fatalf("expected 302 -> /login/otp, got %d -> %s", w1.Code, w1.Header().Get("Location"))
	}
	if _, sent := mailMock.Last(); sent {
		t.Fatal("expected ZERO SMTP emails during TOTP login")
	}

	// Step 2: GET /login/otp renders Google/Microsoft Authenticator QR code setup
	reqSetup := httptest.NewRequest(http.MethodGet, "/login/otp", nil)
	reqSetup.Header.Set("Accept", "text/html")
	reqSetup.AddCookie(csrfCookie)
	for _, ck := range w1.Result().Cookies() {
		reqSetup.AddCookie(ck)
	}
	wSetup := httptest.NewRecorder()
	r.ServeHTTP(wSetup, reqSetup)
	bodySetup := wSetup.Body.String()
	if wSetup.Code != http.StatusOK ||
		!strings.Contains(bodySetup, "Google Authenticator") ||
		!strings.Contains(bodySetup, "Microsoft Authenticator") ||
		!strings.Contains(bodySetup, "data:image/png;base64,") {
		t.Fatalf("expected TOTP setup page with QR data URI, got code=%d", wSetup.Code)
	}

	// Decrypt stored secret to compute genuine RFC 6238 6-digit code
	rec, _ := totpRepo.FindByUserID(ctx, 11)
	if rec == nil || rec.Enabled {
		t.Fatalf("expected pending unverified TOTP record, got %+v", rec)
	}
	plainSecret, err := totp.DecryptSecret(rec.Secret, cfg.JWTSecret)
	if err != nil {
		t.Fatalf("decrypt secret: %v", err)
	}
	code, err := totp.CodeAt(plainSecret, time.Now())
	if err != nil {
		t.Fatalf("generate totp code: %v", err)
	}

	// Step 3: POST /login/otp activates TOTP and completes login -> /dashboard
	form2 := url.Values{"otp": {code}, middleware.CSRFFormField: {csrfCookie.Value}}
	req2 := httptest.NewRequest(http.MethodPost, "/login/otp", strings.NewReader(form2.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2.AddCookie(csrfCookie)
	for _, ck := range w1.Result().Cookies() {
		req2.AddCookie(ck)
	}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusFound || w2.Header().Get("Location") != "/dashboard" {
		t.Fatalf("expected 302 -> /dashboard after TOTP activation, got %d -> %s", w2.Code, w2.Header().Get("Location"))
	}
	recAfter, _ := totpRepo.FindByUserID(ctx, 11)
	if recAfter == nil || !recAfter.Enabled {
		t.Fatalf("expected TOTP to be enabled after verification, got %+v", recAfter)
	}
	devsBefore, _ := sessRepo.ListForUser(ctx, 11)
	if len(devsBefore) != 1 {
		t.Fatalf("expected 1 active device session, got %d", len(devsBefore))
	}

	// Step 4: Lost phone / Forgot Authenticator -> sends recovery email via SMTP!
	reqForgot := httptest.NewRequest(http.MethodPost, "/forgot_authenticator",
		strings.NewReader(url.Values{"email": {"operator@bsip.id"}, middleware.CSRFFormField: {csrfCookie.Value}}.Encode()))
	reqForgot.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqForgot.AddCookie(csrfCookie)
	wForgot := httptest.NewRecorder()
	r.ServeHTTP(wForgot, reqForgot)
	if wForgot.Code != http.StatusFound || wForgot.Header().Get("Location") != "/login" {
		t.Fatalf("expected 302 -> /login after forgot_authenticator, got %d -> %s", wForgot.Code, wForgot.Header().Get("Location"))
	}
	msg, ok := mailMock.Last()
	if !ok || !strings.Contains(msg.Body, "/reset_authenticator?token=") {
		t.Fatalf("expected SMTP authenticator recovery email, got ok=%v body=%q", ok, msg.Body)
	}
	tokRe := regexp.MustCompile(`reset_authenticator\?token=([a-f0-9]{64})`)
	m := tokRe.FindStringSubmatch(msg.Body)
	if len(m) < 2 {
		t.Fatalf("could not extract reset_authenticator token from SMTP email: %s", msg.Body)
	}
	recoveryToken := m[1]

	// Step 5: Wrong password on POST /reset_authenticator -> rejected, TOTP stays active
	reqBadReset := httptest.NewRequest(http.MethodPost, "/reset_authenticator",
		strings.NewReader(url.Values{"token": {recoveryToken}, "password": {"WrongPass"}, middleware.CSRFFormField: {csrfCookie.Value}}.Encode()))
	reqBadReset.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBadReset.AddCookie(csrfCookie)
	wBadReset := httptest.NewRecorder()
	r.ServeHTTP(wBadReset, reqBadReset)
	if wBadReset.Code != http.StatusFound || !strings.HasPrefix(wBadReset.Header().Get("Location"), "/reset_authenticator?token=") {
		t.Fatalf("expected redirect back to reset_authenticator on wrong password, got %d -> %s", wBadReset.Code, wBadReset.Header().Get("Location"))
	}

	// Step 6: Correct password on POST /reset_authenticator -> clears TOTP & revokes all devices!
	reqGoodReset := httptest.NewRequest(http.MethodPost, "/reset_authenticator",
		strings.NewReader(url.Values{"token": {recoveryToken}, "password": {"Secret123!"}, middleware.CSRFFormField: {csrfCookie.Value}}.Encode()))
	reqGoodReset.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqGoodReset.AddCookie(csrfCookie)
	wGoodReset := httptest.NewRecorder()
	r.ServeHTTP(wGoodReset, reqGoodReset)
	if wGoodReset.Code != http.StatusFound || wGoodReset.Header().Get("Location") != "/login" {
		t.Fatalf("expected 302 -> /login after valid reset_authenticator, got %d -> %s", wGoodReset.Code, wGoodReset.Header().Get("Location"))
	}
	if recCleared, _ := totpRepo.FindByUserID(ctx, 11); recCleared != nil {
		t.Fatalf("expected TOTP record cleared after reset, got %+v", recCleared)
	}
	if !sessRepo.IsRevoked(ctx, devsBefore[0].SessionID) {
		t.Fatal("expected all active device sessions to be revoked after lost-phone authenticator reset")
	}
}
