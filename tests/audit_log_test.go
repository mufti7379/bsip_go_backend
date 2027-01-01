package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
)

type memAuditLogRepo struct {
	mu   sync.Mutex
	logs []domain.AuditLog
}

func (r *memAuditLogRepo) Insert(_ context.Context, entry *domain.AuditLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *entry
	cp.ID = int64(len(r.logs) + 1)
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now()
	}
	cp.CreatedDisp = cp.CreatedAt.Format("02/01/2006 15:04:05")
	cp.RoleLabel = domain.AuditRoleLabel(cp.ActorType, cp.RoleID)
	r.logs = append(r.logs, cp)
	return nil
}

func (r *memAuditLogRepo) QueryDataTablePage(_ context.Context, f domain.AuditLogFilter) (int, int, []domain.AuditLog, *domain.AuditLogSummary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := len(r.logs)
	filtered := make([]domain.AuditLog, 0, total)
	for i := len(r.logs) - 1; i >= 0; i-- {
		row := r.logs[i]
		if f.Module != "" && row.Module != f.Module {
			continue
		}
		if f.Action != "" && row.Action != f.Action {
			continue
		}
		if f.ActorType != "" && row.ActorType != f.ActorType {
			continue
		}
		if f.Search != "" {
			q := strings.ToLower(f.Search)
			blob := strings.ToLower(row.UserName + " " + row.UserEmail + " " + row.Summary + " " + row.Module + " " + row.Action)
			if !strings.Contains(blob, q) {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	sum := &domain.AuditLogSummary{TotalFiltered: len(filtered)}
	return total, len(filtered), filtered, sum, nil
}

func TestAuditLogSuperAdminOnlyAndAutoCapture(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	sessRepo := newMemLoginSessRepo()
	rbacRepo := &memRBACRepo{subMenuCount: 0} // fail-open for admin routes in test
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init: %v", err)
	}

	auditRepo := &memAuditLogRepo{}
	masterRepo := newMemMasterRepo()
	masterRepo.bsus[1] = &domain.BSU{ID: 1, NamaBSU: "BSU Awal", IsActive: 1}
	masterSvc := service.NewMasterService(&config.Config{BaseURL: "http://localhost:8080"}, masterRepo, mailer.NewMemoryMailer())

	engine := router.New(router.Dependencies{
		Cfg:           &config.Config{CookieSec: false},
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      rbacRepo,
		WebRenderer:   tpl,
		AuditLogRepo:  auditRepo,
		WebBSU:        webHandler.NewBSUHandler(masterSvc, masterRepo, sessMgr),
		WebAuditLog:   webHandler.NewAuditLogHandler(auditRepo),
	})

	mintSession := func(userID int64, roleID int, email, name string) []*http.Cookie {
		uid, _ := sessRepo.Register(context.Background(), userID, "Chrome", "127.0.0.1")
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		_, _ = sessMgr.Save(c, "", &domain.WebSessionData{
			UserID: userID, RoleID: roleID, Email: email, NamaLengkap: name, DeviceUID: uid,
		})
		return w.Result().Cookies()
	}

	saCookies := mintSession(1, domain.RoleSuperAdmin, "superadmin@bsip.id", "Super Admin")
	adminCookies := mintSession(2, domain.RoleAdmin, "admin2@bsip.id", "Admin Dua")
	userCookies := mintSession(3, domain.RoleUser, "user3@bsip.id", "User Tiga")
	stakeCookies := mintSession(4, domain.RoleStakeholder, "stake4@bsip.id", "Stakeholder")

	// 1. Non-SuperAdmin roles (2, 3, 4) MUST be blocked from /system/audit-logs & /system/audit-logs/data
	for _, tc := range []struct {
		label   string
		cookies []*http.Cookie
	}{
		{"Admin(Role 2)", adminCookies},
		{"User(Role 3)", userCookies},
		{"Stakeholder(Role 4)", stakeCookies},
	} {
		reqHTML := httptest.NewRequest(http.MethodGet, "/system/audit-logs", nil)
		reqHTML.Header.Set("Accept", "text/html")
		for _, ck := range tc.cookies {
			reqHTML.AddCookie(ck)
		}
		wHTML := httptest.NewRecorder()
		engine.ServeHTTP(wHTML, reqHTML)
		if wHTML.Code != http.StatusFound || wHTML.Header().Get("Location") != "/forbidden" {
			t.Fatalf("%s expected 302 /forbidden on /system/audit-logs, got %d loc=%q", tc.label, wHTML.Code, wHTML.Header().Get("Location"))
		}

		reqAJAX := httptest.NewRequest(http.MethodGet, "/system/audit-logs/data", nil)
		reqAJAX.Header.Set("X-Requested-With", "XMLHttpRequest")
		for _, ck := range tc.cookies {
			reqAJAX.AddCookie(ck)
		}
		wAJAX := httptest.NewRecorder()
		engine.ServeHTTP(wAJAX, reqAJAX)
		if wAJAX.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403 on /system/audit-logs/data, got %d", tc.label, wAJAX.Code)
		}
	}

	// 2. Admin (Role 2) viewing /manage/bsu must NOT see "system/audit-logs" in sidebar
	getBSU := httptest.NewRequest(http.MethodGet, "/manage/bsu", nil)
	getBSU.Header.Set("Accept", "text/html")
	for _, ck := range adminCookies {
		getBSU.AddCookie(ck)
	}
	wBSU := httptest.NewRecorder()
	engine.ServeHTTP(wBSU, getBSU)
	if wBSU.Code != http.StatusOK {
		t.Fatalf("Admin GET /manage/bsu failed: %d", wBSU.Code)
	}
	if strings.Contains(wBSU.Body.String(), "system/audit-logs") {
		t.Fatalf("Admin (Role 2) sidebar must NOT expose system/audit-logs")
	}

	var csrfCookie *http.Cookie
	for _, ck := range wBSU.Result().Cookies() {
		if ck.Name == middleware.CSRFCookieName {
			csrfCookie = ck
		}
	}

	// 3. Admin (Role 2) creates a BSU (with password!) & bulk-deactivates BSU #1 -> auto-logged with redacted password!
	saveForm := url.Values{
		middleware.CSRFFormField: {csrfCookie.Value},
		"nama_bsu":               {"BSU Audit Baru"},
		"email_bsu":              {"audit-bsu@bsip.id"},
		"nama_pic":               {"Pak Audit"},
		"password":               {"TopSecretPassword123"},
		"confirm_password":       {"TopSecretPassword123"},
	}
	saveReq := httptest.NewRequest(http.MethodPost, "/manage/bsu/save", strings.NewReader(saveForm.Encode()))
	saveReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, ck := range adminCookies {
		saveReq.AddCookie(ck)
	}
	saveReq.AddCookie(csrfCookie)
	saveW := httptest.NewRecorder()
	engine.ServeHTTP(saveW, saveReq)
	if saveW.Code != http.StatusFound {
		t.Fatalf("expected 302 on BSU save, got %d", saveW.Code)
	}

	bulkForm := url.Values{
		middleware.CSRFFormField: {csrfCookie.Value},
		"action":                 {"deactivate"},
		"ids[]":                  {"1"},
	}
	bulkReq := httptest.NewRequest(http.MethodPost, "/manage/bsu/bulk-status", strings.NewReader(bulkForm.Encode()))
	bulkReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, ck := range adminCookies {
		bulkReq.AddCookie(ck)
	}
	bulkReq.AddCookie(csrfCookie)
	bulkW := httptest.NewRecorder()
	engine.ServeHTTP(bulkW, bulkReq)
	if bulkW.Code != http.StatusFound {
		t.Fatalf("expected 302 on BSU bulk-status, got %d", bulkW.Code)
	}

	// 4. Super Admin (Role 1) CAN view /system/audit-logs page + sees sidebar link + sees both tracked changes!
	saPageReq := httptest.NewRequest(http.MethodGet, "/system/audit-logs", nil)
	saPageReq.Header.Set("Accept", "text/html")
	for _, ck := range saCookies {
		saPageReq.AddCookie(ck)
	}
	saPageW := httptest.NewRecorder()
	engine.ServeHTTP(saPageW, saPageReq)
	if saPageW.Code != http.StatusOK {
		t.Fatalf("Super Admin GET /system/audit-logs failed: %d", saPageW.Code)
	}
	if !strings.Contains(saPageW.Body.String(), "Log Perubahan Data") || !strings.Contains(saPageW.Body.String(), "system/audit-logs") {
		t.Fatalf("Super Admin page missing Log Perubahan Data / sidebar link")
	}

	saDataReq := httptest.NewRequest(http.MethodGet, "/system/audit-logs/data?module=Master+BSU", nil)
	saDataReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	for _, ck := range saCookies {
		saDataReq.AddCookie(ck)
	}
	saDataW := httptest.NewRecorder()
	engine.ServeHTTP(saDataW, saDataReq)
	if saDataW.Code != http.StatusOK {
		t.Fatalf("Super Admin GET /system/audit-logs/data failed: %d", saDataW.Code)
	}

	var resp struct {
		RecordsTotal    int               `json:"recordsTotal"`
		RecordsFiltered int               `json:"recordsFiltered"`
		Data            []domain.AuditLog `json:"data"`
	}
	if err := json.Unmarshal(saDataW.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal audit data: %v", err)
	}
	if resp.RecordsFiltered != 2 || len(resp.Data) != 2 {
		t.Fatalf("expected 2 audit logs for Master BSU, got %+v", resp)
	}
	// Latest first: BULK_DEACTIVATE then CREATE
	if resp.Data[0].Action != "BULK_DEACTIVATE" || resp.Data[0].UserEmail != "admin2@bsip.id" || resp.Data[0].RoleID != domain.RoleAdmin {
		t.Fatalf("unexpected first audit entry: %+v", resp.Data[0])
	}
	if resp.Data[1].Action != "CREATE" || resp.Data[1].UserName != "Admin Dua" {
		t.Fatalf("unexpected second audit entry: %+v", resp.Data[1])
	}
	if strings.Contains(resp.Data[1].PayloadJSON, "TopSecretPassword123") || strings.Contains(resp.Data[1].PayloadJSON, "etos_csrf_token") {
		t.Fatalf("sensitive fields leaked into audit payload_json: %s", resp.Data[1].PayloadJSON)
	}
	if !strings.Contains(resp.Data[1].PayloadJSON, "BSU Audit Baru") {
		t.Fatalf("expected nama_bsu in audit payload_json, got: %s", resp.Data[1].PayloadJSON)
	}
}

func TestMySQLAuditLogRepoInsertAndQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	repo := repository.NewMySQLAuditLogRepo(db)

	mock.ExpectExec(`INSERT INTO audit_logs`).
		WithArgs(
			sqlmock.AnyArg(), "web", int64(2), 2, "Admin Dua", "admin2@bsip.id",
			"Master BSU", "UPDATE", "15", "Mengubah data BSU #15", "POST", "/manage/bsu/save",
			302, "127.0.0.1", "Go-Test", `{"nama_bsu":"BSU Baru"}`,
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := repo.Insert(context.Background(), &domain.AuditLog{
		ActorType: "web", UserID: 2, RoleID: 2, UserName: "Admin Dua", UserEmail: "admin2@bsip.id",
		Module: "Master BSU", Action: "UPDATE", EntityID: "15", Summary: "Mengubah data BSU #15",
		Method: "POST", Path: "/manage/bsu/save", StatusCode: 302, IPAddress: "127.0.0.1",
		UserAgent: "Go-Test", PayloadJSON: `{"nama_bsu":"BSU Baru"}`,
	}); err != nil {
		t.Fatalf("Insert failed: %v", err)
	}

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audit_logs`).
		WillReturnRows(sqlmock.NewRows([]string{"cnt"}).AddRow(1))
	mock.ExpectQuery(`SELECT COUNT\(\*\),`).
		WillReturnRows(sqlmock.NewRows([]string{"f", "t", "u", "c"}).AddRow(1, 1, 1, 0))
	now := time.Now()
	mock.ExpectQuery(`SELECT id, created_at, actor_type`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "created_at", "actor_type", "user_id", "role_id", "user_name", "user_email",
			"module", "action", "entity_id", "summary", "method", "path",
			"status_code", "ip_address", "user_agent", "payload_json",
		}).AddRow(
			1, now, "web", 2, 2, "Admin Dua", "admin2@bsip.id",
			"Master BSU", "UPDATE", "15", "Mengubah data BSU #15", "POST", "/manage/bsu/save",
			302, "127.0.0.1", "Go-Test", `{"nama_bsu":"BSU Baru"}`,
		))

	total, filtered, rows, sum, err := repo.QueryDataTablePage(context.Background(), domain.AuditLogFilter{Module: "Master BSU"})
	if err != nil {
		t.Fatalf("QueryDataTablePage failed: %v", err)
	}
	if total != 1 || filtered != 1 || len(rows) != 1 || sum.UniqueActors != 1 || rows[0].RoleLabel != "Admin" {
		t.Fatalf("unexpected query result: total=%d filtered=%d rows=%+v sum=%+v", total, filtered, rows, sum)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
