package tests

import (
	"context"
	"regexp"
	"testing"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMySQLReposWithSqlmock(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()

	// 1. Verify BSUAuthRepository queries m_bsu and t_penimbangan.id_user (NOT id_bsu!)
	bsuRepo := repository.NewMySQLBSUAuthRepo(db)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT SUM(total_berat_all) FROM t_penimbangan WHERE id_user = ?")).
		WithArgs(int64(101)).
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(123.45))

	sum, err := bsuRepo.SumPenimbanganByBSU(ctx, 101)
	if err != nil || sum != 123.45 {
		t.Fatalf("expected 123.45, got %v err=%v", sum, err)
	}

	// 2. Verify RBACRepository normalizes slash in HasSubmenuAccess
	rbacRepo := repository.NewMySQLRBACRepo(db)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM user_sub_menu usm JOIN user_access_submenu uas`).
		WithArgs(domain.RoleAdmin, "/manage/bsu", "manage/bsu").
		WillReturnRows(sqlmock.NewRows([]string{"cnt"}).AddRow(1))

	allowed, err := rbacRepo.HasSubmenuAccess(ctx, domain.RoleAdmin, "/manage/bsu/")
	if err != nil || !allowed {
		t.Fatalf("expected allowed=true, got %v err=%v", allowed, err)
	}

	// 3. Verify LoginSessionRepository Register runs in a transaction and evicts excess > MAX_DEVICES
	sessRepo := repository.NewMySQLLoginSessionRepo(db)
	mock.ExpectBegin()
	mock.ExpectExec(`DELETE FROM login_sessions WHERE user_id = \? AND last_activity < \?`).
		WithArgs(int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO login_sessions`).
		WithArgs(sqlmock.AnyArg(), int64(5), "Chrome di Windows", "127.0.0.1", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(4, 1))
	mock.ExpectQuery(`SELECT id, session_id FROM login_sessions WHERE user_id = \? ORDER BY last_activity ASC`).
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "session_id"}).
			AddRow(1, "old1").
			AddRow(2, "old2").
			AddRow(3, "old3").
			AddRow(4, "newest"))
	mock.ExpectExec(`DELETE FROM login_sessions WHERE id IN \(\?\)`).
		WithArgs(int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	uid, err := sessRepo.Register(ctx, 5, "Chrome di Windows", "127.0.0.1")
	if err != nil || len(uid) != 32 {
		t.Fatalf("expected 32-hex device_uid, got %q err=%v", uid, err)
	}

	// 4. Verify IsRevoked updates last_activity when older than TouchInterval
	mock.ExpectQuery(`SELECT last_activity FROM login_sessions WHERE session_id = \? LIMIT 1`).
		WithArgs(uid).
		WillReturnRows(sqlmock.NewRows([]string{"last_activity"}).AddRow(time.Now().Add(-2 * time.Minute)))
	mock.ExpectExec(`UPDATE login_sessions SET last_activity = \? WHERE session_id = \?`).
		WithArgs(sqlmock.AnyArg(), uid).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if sessRepo.IsRevoked(ctx, uid) {
		t.Fatal("expected session not revoked")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
