package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bsip-backend/internal/domain"
)

type CreateLaporanTxInput struct {
	IDUser          int64
	IDLapak         int64
	TglPenimbangan  string
	NasabahSetor    int
	UpdateNasabah   *int
	Details         []domain.PenimbanganDetailItem
	RawPhotoName    *string
}

type LaporanRepository interface {
	FindBSUWithWilayah(ctx context.Context, bsuID int64) (*domain.BSUWilayah, error)
	FindLapakWithWilayah(ctx context.Context, lapakID int64) (*domain.LapakWilayah, error)
	BSUExists(ctx context.Context, bsuID int64) (bool, error)
	ListAllProduk(ctx context.Context) ([]domain.Produk, error)
	CreateLaporanTx(ctx context.Context, in CreateLaporanTxInput) (int64, error)
	ListLaporanByBSU(ctx context.Context, bsuID int64) ([]domain.PenimbanganHeader, error)
	FindLaporanForBSU(ctx context.Context, id, bsuID int64) (*domain.PenimbanganHeader, error)
	ListDetailsByPenimbangan(ctx context.Context, idPenimbangan int64) ([]domain.PenimbanganDetailItem, error)
}

type MySQLLaporanRepo struct {
	db *sql.DB
}

func NewMySQLLaporanRepo(db *sql.DB) *MySQLLaporanRepo {
	return &MySQLLaporanRepo{db: db}
}

func (r *MySQLLaporanRepo) FindBSUWithWilayah(ctx context.Context, bsuID int64) (*domain.BSUWilayah, error) {
	var b domain.BSUWilayah
	err := r.db.QueryRowContext(ctx, `
		SELECT b.id, b.nama_bsu, k.nama_kecamatan
		FROM m_bsu b
		INNER JOIN m_rw rw ON rw.id = b.id_rw
		INNER JOIN m_korlap k ON k.id = rw.id_korlap
		WHERE b.id = ? LIMIT 1`, bsuID).Scan(&b.ID, &b.NamaBSU, &b.NamaKecamatan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &b, err
}

func (r *MySQLLaporanRepo) FindLapakWithWilayah(ctx context.Context, lapakID int64) (*domain.LapakWilayah, error) {
	var l domain.LapakWilayah
	var dom sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT l.id, l.nama_lapak, k.nama_kecamatan
		FROM m_lapak l
		LEFT JOIN m_korwil k ON k.id = l.id_korwil
		WHERE l.id = ? LIMIT 1`, lapakID).Scan(&l.ID, &l.NamaLapak, &dom)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	l.Domisili = dom.String
	return &l, err
}

func (r *MySQLLaporanRepo) BSUExists(ctx context.Context, bsuID int64) (bool, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM m_bsu WHERE id = ?`, bsuID).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLLaporanRepo) ListAllProduk(ctx context.Context) ([]domain.Produk, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, jenis_sampah, tipe_sampah, COALESCE(nama_sampah,''), COALESCE(satuan,'kg') FROM m_produk ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Produk
	for rows.Next() {
		var p domain.Produk
		if err := rows.Scan(&p.ID, &p.JenisSampah, &p.TipeSampah, &p.NamaSampah, &p.Satuan); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *MySQLLaporanRepo) CreateLaporanTx(ctx context.Context, in CreateLaporanTxInput) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if in.UpdateNasabah != nil {
		if _, err := tx.ExecContext(ctx,
			`UPDATE m_bsu SET jumlah_nasabah = ? WHERE id = ?`, *in.UpdateNasabah, in.IDUser); err != nil {
			return 0, err
		}
	}

	var totalBerat, totalNilai float64
	for _, d := range in.Details {
		totalBerat += d.Berat
		totalNilai += d.SubtotalHarga
	}

	res, err := tx.ExecContext(ctx, `
		INSERT INTO t_penimbangan (id_user, id_lapak, tgl_penimbangan, total_berat_all, total_tabungan_all, nasabah_setor, bukti_foto)
		VALUES (?, ?, ?, ?, ?, ?, NULL)`,
		in.IDUser, in.IDLapak, in.TglPenimbangan, totalBerat, totalNilai, in.NasabahSetor)
	if err != nil {
		return 0, err
	}
	idPenimbangan, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	for _, d := range in.Details {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO t_penimbangan_detail (id_penimbangan, id_produk, berat, harga_saat_ini, subtotal_harga)
			VALUES (?, ?, ?, ?, ?)`,
			idPenimbangan, d.IDProduk, d.Berat, d.HargaSaatIni, d.SubtotalHarga); err != nil {
			return 0, err
		}
	}

	if in.RawPhotoName != nil && *in.RawPhotoName != "" {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO photo_compress_jobs (id_penimbangan, raw_filename, status, attempts, created_at)
			VALUES (?, ?, 'pending', 0, ?)`,
			idPenimbangan, *in.RawPhotoName, time.Now()); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return idPenimbangan, nil
}

func (r *MySQLLaporanRepo) ListLaporanByBSU(ctx context.Context, bsuID int64) ([]domain.PenimbanganHeader, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, t.id_user, t.id_lapak, b.nama_bsu, COALESCE(b.alamat,''),
		       DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d'), COALESCE(t.total_berat_all,0), COALESCE(t.total_tabungan_all,0),
		       b.jumlah_nasabah, t.nasabah_setor, l.nama_lapak, t.bukti_foto
		FROM t_penimbangan t
		JOIN m_bsu b ON b.id = t.id_user
		LEFT JOIN m_lapak l ON l.id = t.id_lapak
		WHERE t.id_user = ?
		ORDER BY t.tgl_penimbangan DESC, t.id DESC`, bsuID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.PenimbanganHeader, 0)
	for rows.Next() {
		var h domain.PenimbanganHeader
		var idLap sql.NullInt64
		var lapak, bukti sql.NullString
		if err := rows.Scan(
			&h.ID, &h.IDUser, &idLap, &h.NamaBSU, &h.Alamat,
			&h.TglPenimbangan, &h.TotalBeratAll, &h.TotalTabunganAll,
			&h.JumlahNasabah, &h.NasabahSetor, &lapak, &bukti,
		); err != nil {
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
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *MySQLLaporanRepo) FindLaporanForBSU(ctx context.Context, id, bsuID int64) (*domain.PenimbanganHeader, error) {
	var h domain.PenimbanganHeader
	var idLap sql.NullInt64
	var lapak, bukti sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.id_user, t.id_lapak, b.nama_bsu, COALESCE(b.alamat,''),
		       COALESCE(k.nama_kecamatan,''), COALESCE(k.nama_kelurahan,''),
		       DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d'), COALESCE(t.total_berat_all,0), COALESCE(t.total_tabungan_all,0),
		       b.jumlah_nasabah, t.nasabah_setor, l.nama_lapak, t.bukti_foto
		FROM t_penimbangan t
		JOIN m_bsu b ON b.id = t.id_user
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap k ON k.id = rw.id_korlap
		LEFT JOIN m_lapak l ON l.id = t.id_lapak
		WHERE t.id = ? AND t.id_user = ? LIMIT 1`, id, bsuID).Scan(
		&h.ID, &h.IDUser, &idLap, &h.NamaBSU, &h.Alamat,
		&h.NamaKecamatan, &h.NamaKelurahan,
		&h.TglPenimbangan, &h.TotalBeratAll, &h.TotalTabunganAll,
		&h.JumlahNasabah, &h.NasabahSetor, &lapak, &bukti,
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
	if lapak.Valid {
		s := lapak.String
		h.NamaLapak = &s
	}
	if bukti.Valid {
		s := bukti.String
		h.BuktiFoto = &s
	}
	return &h, nil
}

func (r *MySQLLaporanRepo) ListDetailsByPenimbangan(ctx context.Context, idPenimbangan int64) ([]domain.PenimbanganDetailItem, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.id, d.id_penimbangan, d.id_produk,
		       COALESCE(p.nama_sampah,''), COALESCE(p.jenis_sampah,''), COALESCE(p.tipe_sampah,''),
		       COALESCE(d.berat,0), COALESCE(d.harga_saat_ini,0), COALESCE(d.subtotal_harga,0)
		FROM t_penimbangan_detail d
		JOIN m_produk p ON p.id = d.id_produk
		WHERE d.id_penimbangan = ?`, idPenimbangan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.PenimbanganDetailItem
	for rows.Next() {
		var d domain.PenimbanganDetailItem
		if err := rows.Scan(
			&d.ID, &d.IDPenimbangan, &d.IDProduk,
			&d.NamaSampah, &d.JenisSampah, &d.TipeSampah,
			&d.Berat, &d.HargaSaatIni, &d.SubtotalHarga,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
