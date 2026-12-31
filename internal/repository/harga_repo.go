package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type HargaRepository interface {
	GetLatestPrices(ctx context.Context, bsuID int64, asOfDate string) (map[string]int, error)
	GetEffectivePricesWithFallback(ctx context.Context, bsuID int64, tglPenimbangan string) (map[string]int, error)
	UpsertTodayPrices(ctx context.Context, bsuID int64, today string, prices map[string]int) error
}

type MySQLHargaRepo struct {
	db *sql.DB
}

func NewMySQLHargaRepo(db *sql.DB) *MySQLHargaRepo {
	return &MySQLHargaRepo{db: db}
}

func (r *MySQLHargaRepo) GetLatestPrices(ctx context.Context, bsuID int64, asOfDate string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.nama_sampah, h.harga
		FROM m_harga h
		JOIN m_produk p ON p.id = h.id_produk
		INNER JOIN (
			SELECT id_produk, MAX(berlaku_dari) AS max_tgl
			FROM m_harga
			WHERE id_bsu = ? AND berlaku_dari <= ?
			GROUP BY id_produk
		) latest ON h.id_produk = latest.id_produk
		         AND h.berlaku_dari = latest.max_tgl
		         AND h.id_bsu = ?`, bsuID, asOfDate, bsuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]int)
	for rows.Next() {
		var nama string
		var harga int
		if err := rows.Scan(&nama, &harga); err != nil {
			return nil, err
		}
		res[nama] = harga
	}
	return res, rows.Err()
}

// GetEffectivePricesWithFallback mirrors Api\Laporan::create effective-date lookup:
// picks latest price <= tglPenimbangan, falling back to oldest price MIN(berlaku_dari)
// for backdated entries before the BSU's first price entry.
func (r *MySQLHargaRepo) GetEffectivePricesWithFallback(ctx context.Context, bsuID int64, tglPenimbangan string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.nama_sampah, h.harga
		FROM m_harga h
		JOIN m_produk p ON p.id = h.id_produk
		INNER JOIN (
			SELECT id_produk,
			       COALESCE(
			           MAX(CASE WHEN berlaku_dari <= ? THEN berlaku_dari END),
			           MIN(berlaku_dari)
			       ) AS eff_tgl
			FROM m_harga
			WHERE id_bsu = ?
			GROUP BY id_produk
		) latest ON h.id_produk = latest.id_produk
		         AND h.berlaku_dari = latest.eff_tgl
		         AND h.id_bsu = ?`, tglPenimbangan, bsuID, bsuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]int)
	for rows.Next() {
		var nama string
		var harga int
		if err := rows.Scan(&nama, &harga); err != nil {
			return nil, err
		}
		res[nama] = harga
	}
	return res, rows.Err()
}

func (r *MySQLHargaRepo) UpsertTodayPrices(ctx context.Context, bsuID int64, today string, prices map[string]int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now()
	for namaSampah, harga := range prices {
		var produkID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM m_produk WHERE nama_sampah = ? LIMIT 1`, namaSampah).Scan(&produkID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}

		var existingID int64
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM m_harga WHERE id_bsu = ? AND id_produk = ? AND berlaku_dari = ? LIMIT 1`,
			bsuID, produkID, today).Scan(&existingID)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE m_harga SET harga = ? WHERE id = ?`, harga, existingID); err != nil {
				return err
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO m_harga (id_bsu, id_produk, harga, berlaku_dari, created_at) VALUES (?, ?, ?, ?, ?)`,
				bsuID, produkID, harga, today, now); err != nil {
				return err
			}
		} else {
			return err
		}
	}

	return tx.Commit()
}
