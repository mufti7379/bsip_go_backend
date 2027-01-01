package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bsip-backend/internal/domain"
)

type PenyetoranCorrectionDetail struct {
	Induk  *domain.PenimbanganHeader      `json:"induk"`
	Detail []domain.PenimbanganDetailItem `json:"detail"`
}

type LapakOption struct {
	ID        int64  `json:"id"`
	NamaLapak string `json:"nama_lapak"`
}

type PenyetoranCorrectionRepository interface {
	GetDetailPenyetoran(ctx context.Context, id int64) (*PenyetoranCorrectionDetail, error)
	FindHeaderByID(ctx context.Context, id int64) (*domain.PenimbanganHeader, error)
	ListLapakSekecamatanBSU(ctx context.Context, idBSU int64) ([]LapakOption, error)
	UpdateHeader(ctx context.Context, id int64, tgl string, idLapak *int64) error
	UpdateDetailAndRecalcTx(ctx context.Context, detailID int64, berat, harga float64) (found bool, err error)
	ProdukExists(ctx context.Context, idProduk int64) (bool, error)
	DetailProdukExists(ctx context.Context, idPenimbangan, idProduk int64) (bool, error)
	AddDetailAndRecalcTx(ctx context.Context, idPenimbangan, idProduk int64, berat, harga float64) error
	DeleteDetailAndRecalcTx(ctx context.Context, detailID int64) (found bool, err error)
	DeletePenyetoranTx(ctx context.Context, id int64) (found bool, buktiFoto string, err error)
}

type MySQLPenyetoranCorrectionRepo struct {
	db *sql.DB
}

func NewMySQLPenyetoranCorrectionRepo(db *sql.DB) *MySQLPenyetoranCorrectionRepo {
	return &MySQLPenyetoranCorrectionRepo{db: db}
}

func (r *MySQLPenyetoranCorrectionRepo) GetDetailPenyetoran(ctx context.Context, id int64) (*PenyetoranCorrectionDetail, error) {
	var h domain.PenimbanganHeader
	var idLap sql.NullInt64
	var lapak, bukti sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.id_user, t.id_lapak, COALESCE(b.nama_bsu,''), COALESCE(b.nama_pic,''), COALESCE(b.alamat,''),
		       COALESCE(kl.nama_kecamatan,''), COALESCE(kl.nama_kelurahan,''),
		       DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d'), COALESCE(t.total_berat_all,0), COALESCE(t.total_tabungan_all,0),
		       COALESCE(b.jumlah_nasabah,0), t.nasabah_setor, lp.nama_lapak, t.bukti_foto
		FROM t_penimbangan t
		LEFT JOIN m_bsu b ON b.id = t.id_user
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		LEFT JOIN m_lapak lp ON lp.id = t.id_lapak
		WHERE t.id = ? LIMIT 1`, id).Scan(
		&h.ID, &h.IDUser, &idLap, &h.NamaBSU, &h.Koordinator, &h.Alamat,
		&h.NamaKecamatan, &h.NamaKelurahan,
		&h.TglPenimbangan, &h.TotalBeratAll, &h.TotalTabunganAll,
		&h.JumlahNasabah, &h.NasabahSetor, &lapak, &bukti,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &PenyetoranCorrectionDetail{Induk: nil, Detail: []domain.PenimbanganDetailItem{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if idLap.Valid {
		v := idLap.Int64
		h.IDLapak = &v
	}
	if lapak.Valid {
		s := lapak.String
		h.NamaLapak = &s
	}
	if bukti.Valid {
		s := bukti.String
		h.BuktiFoto = &s
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT d.id, d.id_penimbangan, d.id_produk,
		       COALESCE(p.nama_sampah,''), COALESCE(p.jenis_sampah,''), COALESCE(p.tipe_sampah,''),
		       COALESCE(d.berat,0), COALESCE(d.harga_saat_ini,0), COALESCE(d.subtotal_harga,0)
		FROM t_penimbangan_detail d
		LEFT JOIN m_produk p ON p.id = d.id_produk
		WHERE d.id_penimbangan = ?
		ORDER BY d.id ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	details := make([]domain.PenimbanganDetailItem, 0)
	for rows.Next() {
		var d domain.PenimbanganDetailItem
		if err := rows.Scan(
			&d.ID, &d.IDPenimbangan, &d.IDProduk,
			&d.NamaSampah, &d.JenisSampah, &d.TipeSampah,
			&d.Berat, &d.HargaSaatIni, &d.SubtotalHarga,
		); err != nil {
			return nil, err
		}
		details = append(details, d)
	}
	return &PenyetoranCorrectionDetail{Induk: &h, Detail: details}, rows.Err()
}

func (r *MySQLPenyetoranCorrectionRepo) FindHeaderByID(ctx context.Context, id int64) (*domain.PenimbanganHeader, error) {
	var h domain.PenimbanganHeader
	var idLap sql.NullInt64
	var bukti sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT id, id_user, id_lapak, DATE_FORMAT(tgl_penimbangan, '%Y-%m-%d'),
		       COALESCE(total_berat_all,0), COALESCE(total_tabungan_all,0), nasabah_setor, bukti_foto
		FROM t_penimbangan WHERE id = ? LIMIT 1`, id).Scan(
		&h.ID, &h.IDUser, &idLap, &h.TglPenimbangan, &h.TotalBeratAll, &h.TotalTabunganAll, &h.NasabahSetor, &bukti,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if idLap.Valid {
		v := idLap.Int64
		h.IDLapak = &v
	}
	if bukti.Valid {
		s := bukti.String
		h.BuktiFoto = &s
	}
	return &h, nil
}

func (r *MySQLPenyetoranCorrectionRepo) ListLapakSekecamatanBSU(ctx context.Context, idBSU int64) ([]LapakOption, error) {
	var idKorwil sql.NullInt64
	err := r.db.QueryRowContext(ctx, `
		SELECT kl.id_korwil
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		WHERE b.id = ? LIMIT 1`, idBSU).Scan(&idKorwil)
	if errors.Is(err, sql.ErrNoRows) || !idKorwil.Valid {
		return []LapakOption{}, nil
	}
	if err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx,
		`SELECT id, nama_lapak FROM m_lapak WHERE id_korwil = ? ORDER BY nama_lapak ASC`, idKorwil.Int64)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]LapakOption, 0)
	for rows.Next() {
		var l LapakOption
		if err := rows.Scan(&l.ID, &l.NamaLapak); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *MySQLPenyetoranCorrectionRepo) UpdateHeader(ctx context.Context, id int64, tgl string, idLapak *int64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE t_penimbangan SET tgl_penimbangan = ?, id_lapak = ? WHERE id = ?`,
		tgl, idLapak, id)
	return err
}

func (r *MySQLPenyetoranCorrectionRepo) UpdateDetailAndRecalcTx(ctx context.Context, detailID int64, berat, harga float64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var idPenimbangan int64
	err = tx.QueryRowContext(ctx, `SELECT id_penimbangan FROM t_penimbangan_detail WHERE id = ? LIMIT 1`, detailID).Scan(&idPenimbangan)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	subtotal := berat * harga
	if _, err := tx.ExecContext(ctx,
		`UPDATE t_penimbangan_detail SET berat = ?, harga_saat_ini = ?, subtotal_harga = ? WHERE id = ?`,
		berat, int(harga), subtotal, detailID); err != nil {
		return true, err
	}

	if err := recalcHeaderTotalsTx(ctx, tx, idPenimbangan); err != nil {
		return true, err
	}
	return true, tx.Commit()
}

func (r *MySQLPenyetoranCorrectionRepo) ProdukExists(ctx context.Context, idProduk int64) (bool, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM m_produk WHERE id = ?`, idProduk).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLPenyetoranCorrectionRepo) DetailProdukExists(ctx context.Context, idPenimbangan, idProduk int64) (bool, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM t_penimbangan_detail WHERE id_penimbangan = ? AND id_produk = ?`,
		idPenimbangan, idProduk).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLPenyetoranCorrectionRepo) AddDetailAndRecalcTx(ctx context.Context, idPenimbangan, idProduk int64, berat, harga float64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	subtotal := berat * harga
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO t_penimbangan_detail (id_penimbangan, id_produk, berat, harga_saat_ini, subtotal_harga) VALUES (?, ?, ?, ?, ?)`,
		idPenimbangan, idProduk, berat, int(harga), subtotal); err != nil {
		return err
	}

	if err := recalcHeaderTotalsTx(ctx, tx, idPenimbangan); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *MySQLPenyetoranCorrectionRepo) DeleteDetailAndRecalcTx(ctx context.Context, detailID int64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var idPenimbangan int64
	err = tx.QueryRowContext(ctx, `SELECT id_penimbangan FROM t_penimbangan_detail WHERE id = ? LIMIT 1`, detailID).Scan(&idPenimbangan)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM t_penimbangan_detail WHERE id = ?`, detailID); err != nil {
		return true, err
	}

	if err := recalcHeaderTotalsTx(ctx, tx, idPenimbangan); err != nil {
		return true, err
	}
	return true, tx.Commit()
}

func (r *MySQLPenyetoranCorrectionRepo) DeletePenyetoranTx(ctx context.Context, id int64) (bool, string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = tx.Rollback() }()

	var bukti sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT bukti_foto FROM t_penimbangan WHERE id = ? LIMIT 1`, id).Scan(&bukti)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM t_penimbangan_detail WHERE id_penimbangan = ?`, id); err != nil {
		return true, "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM t_penimbangan WHERE id = ?`, id); err != nil {
		return true, "", err
	}
	if err := tx.Commit(); err != nil {
		return true, "", err
	}
	return true, bukti.String, nil
}

func recalcHeaderTotalsTx(ctx context.Context, tx *sql.Tx, idPenimbangan int64) error {
	var totalBerat, totalNilai float64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(berat), 0), COALESCE(SUM(subtotal_harga), 0)
		FROM t_penimbangan_detail WHERE id_penimbangan = ?`, idPenimbangan).Scan(&totalBerat, &totalNilai); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE t_penimbangan SET total_berat_all = ?, total_tabungan_all = ? WHERE id = ?`,
		totalBerat, totalNilai, idPenimbangan)
	return err
}

// Helper for Import Penyetoran transactional insert.
type ImportPenyetoranEvent struct {
	IDLapak       int64                          `json:"id_lapak"`
	IDBSU         int64                          `json:"id_bsu"`
	NamaLapak     string                         `json:"nama_lapak"`
	NamaBSU       string                         `json:"nama_bsu"`
	Kecamatan     string                         `json:"kecamatan"`
	Tgl           string                         `json:"tgl"`
	Nasabah       int                            `json:"nasabah"`
	TotalBerat    float64                        `json:"total_berat"`
	TotalTabungan float64                        `json:"total_tabungan"`
	Items         []ImportPenyetoranEventItem    `json:"items"`
}

type ImportPenyetoranEventItem struct {
	IDProduk      int64   `json:"id_produk"`
	NamaProduk    string  `json:"nama_produk"`
	Berat         float64 `json:"berat"`
	HargaSaatIni  float64 `json:"harga_saat_ini"`
	SubtotalHarga float64 `json:"subtotal_harga"`
}

func InsertImportedPenyetoranEvent(ctx context.Context, db *sql.DB, ev ImportPenyetoranEvent) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO t_penimbangan (id_user, id_lapak, tgl_penimbangan, total_berat_all, total_tabungan_all, nasabah_setor)
		VALUES (?, ?, ?, ?, ?, ?)`,
		ev.IDBSU, ev.IDLapak, ev.Tgl, ev.TotalBerat, ev.TotalTabungan, ev.Nasabah)
	if err != nil {
		return 0, err
	}
	idPen, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, it := range ev.Items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO t_penimbangan_detail (id_penimbangan, id_produk, berat, harga_saat_ini, subtotal_harga)
			VALUES (?, ?, ?, ?, ?)`,
			idPen, it.IDProduk, it.Berat, int(it.HargaSaatIni), it.SubtotalHarga); err != nil {
			return 0, err
		}
		count++
	}
	_ = time.Now()
	return count, tx.Commit()
}
