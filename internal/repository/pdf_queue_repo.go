package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type PDFExportJob struct {
	ID             int64      `json:"id"`
	ReportType     string     `json:"report_type"`
	Filters        string     `json:"filters"`
	Status         string     `json:"status"`
	ResultFilename *string    `json:"result_filename"`
	Attempts       int        `json:"attempts"`
	ErrorMessage   *string    `json:"error_message"`
	CreatedBy      string     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      *time.Time `json:"updated_at"`
}

type PDFQueueRepository interface {
	FindReusableDoneJob(ctx context.Context, reportType, filtersJSON string, since time.Time) (*PDFExportJob, error)
	CreateJob(ctx context.Context, reportType, filtersJSON, createdBy string) (int64, error)
	FindJobByID(ctx context.Context, id int64) (*PDFExportJob, error)
	RecoverStaleProcessing(ctx context.Context, leaseTimeout time.Duration) (int64, error)
	FetchPending(ctx context.Context, limit int) ([]PDFExportJob, error)
	ClaimJob(ctx context.Context, jobID int64) (bool, error)
	CompleteJob(ctx context.Context, jobID int64, resultFilename string) error
	RecordFailure(ctx context.Context, jobID int64, attempts int, permanent bool, errMsg string) error
	FindExpiredJobs(ctx context.Context, cutoff time.Time) ([]PDFExportJob, error)
	DeleteJobsByIDs(ctx context.Context, ids []int64) error
}

type MySQLPDFQueueRepo struct {
	db *sql.DB
}

func NewMySQLPDFQueueRepo(db *sql.DB) *MySQLPDFQueueRepo {
	return &MySQLPDFQueueRepo{db: db}
}

func (r *MySQLPDFQueueRepo) FindReusableDoneJob(ctx context.Context, reportType, filtersJSON string, since time.Time) (*PDFExportJob, error) {
	return r.scanOne(r.db.QueryRowContext(ctx, `
		SELECT id, report_type, filters, status, result_filename, attempts, error_message, COALESCE(created_by,''), created_at, updated_at
		FROM pdf_export_jobs
		WHERE report_type = ? AND filters = ? AND status = 'done' AND created_at > ?
		ORDER BY id DESC LIMIT 1`, reportType, filtersJSON, since))
}

func (r *MySQLPDFQueueRepo) CreateJob(ctx context.Context, reportType, filtersJSON, createdBy string) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO pdf_export_jobs (report_type, filters, status, attempts, created_by, created_at)
		VALUES (?, ?, 'pending', 0, ?, ?)`,
		reportType, filtersJSON, createdBy, time.Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *MySQLPDFQueueRepo) FindJobByID(ctx context.Context, id int64) (*PDFExportJob, error) {
	return r.scanOne(r.db.QueryRowContext(ctx, `
		SELECT id, report_type, filters, status, result_filename, attempts, error_message, COALESCE(created_by,''), created_at, updated_at
		FROM pdf_export_jobs WHERE id = ? LIMIT 1`, id))
}

func (r *MySQLPDFQueueRepo) scanOne(row *sql.Row) (*PDFExportJob, error) {
	var j PDFExportJob
	var resFile, errMsg sql.NullString
	var ua sql.NullTime
	err := row.Scan(&j.ID, &j.ReportType, &j.Filters, &j.Status, &resFile, &j.Attempts, &errMsg, &j.CreatedBy, &j.CreatedAt, &ua)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if resFile.Valid {
		s := resFile.String
		j.ResultFilename = &s
	}
	if errMsg.Valid {
		s := errMsg.String
		j.ErrorMessage = &s
	}
	if ua.Valid {
		t := ua.Time
		j.UpdatedAt = &t
	}
	return &j, nil
}

func (r *MySQLPDFQueueRepo) RecoverStaleProcessing(ctx context.Context, leaseTimeout time.Duration) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE pdf_export_jobs
		SET status = 'pending', updated_at = ?
		WHERE status = 'processing' AND (updated_at IS NULL OR updated_at < ?)`,
		time.Now(), time.Now().Add(-leaseTimeout))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *MySQLPDFQueueRepo) FetchPending(ctx context.Context, limit int) ([]PDFExportJob, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, report_type, filters, status, result_filename, attempts, error_message, COALESCE(created_by,''), created_at, updated_at
		FROM pdf_export_jobs WHERE status = 'pending' ORDER BY id ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPDFJobs(rows)
}

func (r *MySQLPDFQueueRepo) ClaimJob(ctx context.Context, jobID int64) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE pdf_export_jobs SET status = 'processing', updated_at = ?
		WHERE id = ? AND status = 'pending'`, time.Now(), jobID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *MySQLPDFQueueRepo) CompleteJob(ctx context.Context, jobID int64, resultFilename string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE pdf_export_jobs SET status = 'done', result_filename = ?, updated_at = ? WHERE id = ?`,
		resultFilename, time.Now(), jobID)
	return err
}

func (r *MySQLPDFQueueRepo) RecordFailure(ctx context.Context, jobID int64, attempts int, permanent bool, errMsg string) error {
	status := "pending"
	if permanent {
		status = "failed"
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE pdf_export_jobs SET status = ?, attempts = ?, error_message = ?, updated_at = ? WHERE id = ?`,
		status, attempts, errMsg, time.Now(), jobID)
	return err
}

func (r *MySQLPDFQueueRepo) FindExpiredJobs(ctx context.Context, cutoff time.Time) ([]PDFExportJob, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, report_type, filters, status, result_filename, attempts, error_message, COALESCE(created_by,''), created_at, updated_at
		FROM pdf_export_jobs WHERE created_at < ?`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPDFJobs(rows)
}

func (r *MySQLPDFQueueRepo) DeleteJobsByIDs(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM pdf_export_jobs WHERE id IN ("+strings.Join(ph, ",")+")", args...)
	return err
}

func scanPDFJobs(rows *sql.Rows) ([]PDFExportJob, error) {
	var out []PDFExportJob
	for rows.Next() {
		var j PDFExportJob
		var resFile, errMsg sql.NullString
		var ua sql.NullTime
		if err := rows.Scan(&j.ID, &j.ReportType, &j.Filters, &j.Status, &resFile, &j.Attempts, &errMsg, &j.CreatedBy, &j.CreatedAt, &ua); err != nil {
			return nil, err
		}
		if resFile.Valid {
			s := resFile.String
			j.ResultFilename = &s
		}
		if errMsg.Valid {
			s := errMsg.String
			j.ErrorMessage = &s
		}
		if ua.Valid {
			t := ua.Time
			j.UpdatedAt = &t
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
