package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"bsip-backend/internal/domain"
)

type AuditLogRepository interface {
	Insert(ctx context.Context, entry *domain.AuditLog) error
	QueryDataTablePage(ctx context.Context, f domain.AuditLogFilter) (total int, filtered int, rows []domain.AuditLog, summary *domain.AuditLogSummary, err error)
}

type MySQLAuditLogRepo struct {
	db *sql.DB
}

func NewMySQLAuditLogRepo(db *sql.DB) *MySQLAuditLogRepo {
	return &MySQLAuditLogRepo{db: db}
}

func (r *MySQLAuditLogRepo) Insert(ctx context.Context, entry *domain.AuditLog) error {
	if entry == nil {
		return nil
	}
	created := entry.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO audit_logs (
			created_at, actor_type, user_id, role_id, user_name, user_email,
			module, action, entity_id, summary, method, path,
			status_code, ip_address, user_agent, payload_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		created,
		truncateAuditStr(entry.ActorType, 16),
		entry.UserID,
		entry.RoleID,
		truncateAuditStr(entry.UserName, 150),
		truncateAuditStr(entry.UserEmail, 191),
		truncateAuditStr(entry.Module, 64),
		truncateAuditStr(entry.Action, 64),
		truncateAuditStr(entry.EntityID, 64),
		truncateAuditStr(entry.Summary, 255),
		truncateAuditStr(entry.Method, 10),
		truncateAuditStr(entry.Path, 255),
		entry.StatusCode,
		truncateAuditStr(entry.IPAddress, 64),
		truncateAuditStr(entry.UserAgent, 255),
		entry.PayloadJSON,
	)
	return err
}

func (r *MySQLAuditLogRepo) QueryDataTablePage(ctx context.Context, f domain.AuditLogFilter) (int, int, []domain.AuditLog, *domain.AuditLogSummary, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`).Scan(&total); err != nil {
		return 0, 0, nil, nil, err
	}

	conds := []string{"1=1"}
	args := make([]any, 0, 12)

	if strings.TrimSpace(f.MinDate) != "" {
		conds = append(conds, "created_at >= ?")
		args = append(args, strings.TrimSpace(f.MinDate)+" 00:00:00")
	}
	if strings.TrimSpace(f.MaxDate) != "" {
		conds = append(conds, "created_at <= ?")
		args = append(args, strings.TrimSpace(f.MaxDate)+" 23:59:59")
	}
	if strings.TrimSpace(f.Module) != "" {
		conds = append(conds, "module = ?")
		args = append(args, strings.TrimSpace(f.Module))
	}
	if strings.TrimSpace(f.Action) != "" {
		conds = append(conds, "action = ?")
		args = append(args, strings.TrimSpace(f.Action))
	}
	if strings.TrimSpace(f.ActorType) != "" {
		conds = append(conds, "actor_type = ?")
		args = append(args, strings.TrimSpace(f.ActorType))
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + s + "%"
		conds = append(conds, "(user_name LIKE ? OR user_email LIKE ? OR module LIKE ? OR action LIKE ? OR summary LIKE ? OR entity_id LIKE ? OR ip_address LIKE ? OR path LIKE ?)")
		for i := 0; i < 8; i++ {
			args = append(args, like)
		}
	}

	whereSQL := " WHERE " + strings.Join(conds, " AND ")

	sum := &domain.AuditLogSummary{}
	todayPrefix := time.Now().Format("2006-01-02") + " 00:00:00"
	sumArgs := append([]any{todayPrefix}, args...)
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0),
		       COUNT(DISTINCT CONCAT(actor_type, ':', user_id, ':', user_email)),
		       COALESCE(SUM(CASE WHEN action IN ('DELETE','DEACTIVATE','BULK_DEACTIVATE','REVOKE','RESET') THEN 1 ELSE 0 END), 0)
		FROM audit_logs`+whereSQL, sumArgs...).Scan(
		&sum.TotalFiltered, &sum.TodayCount, &sum.UniqueActors, &sum.CriticalCount,
	); err != nil {
		return 0, 0, nil, nil, err
	}

	length := f.Length
	if length <= 0 || length > 200 {
		length = 25
	}
	start := f.Start
	if start < 0 {
		start = 0
	}

	pageArgs := append(append([]any{}, args...), length, start)
	qRows, err := r.db.QueryContext(ctx, `
		SELECT id, created_at, actor_type, user_id, role_id, user_name, user_email,
		       module, action, entity_id, summary, method, path,
		       status_code, ip_address, user_agent, COALESCE(payload_json, '')
		FROM audit_logs`+whereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return 0, 0, nil, nil, err
	}
	defer qRows.Close()

	out := make([]domain.AuditLog, 0, length)
	for qRows.Next() {
		var row domain.AuditLog
		if err := qRows.Scan(
			&row.ID, &row.CreatedAt, &row.ActorType, &row.UserID, &row.RoleID,
			&row.UserName, &row.UserEmail, &row.Module, &row.Action, &row.EntityID,
			&row.Summary, &row.Method, &row.Path, &row.StatusCode,
			&row.IPAddress, &row.UserAgent, &row.PayloadJSON,
		); err != nil {
			return 0, 0, nil, nil, err
		}
		row.CreatedDisp = row.CreatedAt.Format("02/01/2006 15:04:05")
		row.RoleLabel = domain.AuditRoleLabel(row.ActorType, row.RoleID)
		out = append(out, row)
	}
	if err := qRows.Err(); err != nil {
		return 0, 0, nil, nil, err
	}

	return total, sum.TotalFiltered, out, sum, nil
}

func truncateAuditStr(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}
