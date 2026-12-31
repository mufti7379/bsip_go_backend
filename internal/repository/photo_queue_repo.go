package repository

import (
	"context"
	"database/sql"
	"time"

	"bsip-backend/internal/domain"
)

type PhotoQueueRepository interface {
	RecoverStaleProcessing(ctx context.Context, leaseTimeout time.Duration) (int64, error)
	FetchPending(ctx context.Context, limit int) ([]domain.PhotoCompressJob, error)
	ClaimJob(ctx context.Context, jobID int64) (bool, error)
	CompleteJob(ctx context.Context, jobID, idPenimbangan int64, finalFilename string) error
	RecordFailure(ctx context.Context, jobID int64, attempts int, permanent bool, errMsg string) error
}

type MySQLPhotoQueueRepo struct {
	db *sql.DB
}

func NewMySQLPhotoQueueRepo(db *sql.DB) *MySQLPhotoQueueRepo {
	return &MySQLPhotoQueueRepo{db: db}
}

// RecoverStaleProcessing only resets jobs stuck in 'processing' longer than leaseTimeout
// (multi-replica safe improvement over CI4's blind reset-all-processing on startup).
func (r *MySQLPhotoQueueRepo) RecoverStaleProcessing(ctx context.Context, leaseTimeout time.Duration) (int64, error) {
	cutoff := time.Now().Add(-leaseTimeout)
	res, err := r.db.ExecContext(ctx, `
		UPDATE photo_compress_jobs
		SET status = 'pending', updated_at = ?
		WHERE status = 'processing' AND (updated_at IS NULL OR updated_at < ?)`,
		time.Now(), cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *MySQLPhotoQueueRepo) FetchPending(ctx context.Context, limit int) ([]domain.PhotoCompressJob, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, id_penimbangan, raw_filename, status, attempts
		FROM photo_compress_jobs
		WHERE status = 'pending'
		ORDER BY id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.PhotoCompressJob
	for rows.Next() {
		var j domain.PhotoCompressJob
		if err := rows.Scan(&j.ID, &j.IDPenimbangan, &j.RawFilename, &j.Status, &j.Attempts); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (r *MySQLPhotoQueueRepo) ClaimJob(ctx context.Context, jobID int64) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE photo_compress_jobs
		SET status = 'processing', updated_at = ?
		WHERE id = ? AND status = 'pending'`, time.Now(), jobID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *MySQLPhotoQueueRepo) CompleteJob(ctx context.Context, jobID, idPenimbangan int64, finalFilename string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE t_penimbangan SET bukti_foto = ? WHERE id = ?`, finalFilename, idPenimbangan); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE photo_compress_jobs SET status = 'done', updated_at = ? WHERE id = ?`, time.Now(), jobID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *MySQLPhotoQueueRepo) RecordFailure(ctx context.Context, jobID int64, attempts int, permanent bool, errMsg string) error {
	status := "pending"
	if permanent {
		status = "failed"
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE photo_compress_jobs
		SET status = ?, attempts = ?, error_message = ?, updated_at = ?
		WHERE id = ?`, status, attempts, errMsg, time.Now(), jobID)
	return err
}
