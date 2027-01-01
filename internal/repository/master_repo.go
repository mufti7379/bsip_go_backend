package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"bsip-backend/internal/domain"
)

type MasterRepository interface {
	// BSU
	ListBSUWithPenimbangan(ctx context.Context) ([]domain.BSUDetail, error)
	ListAllBSU(ctx context.Context) ([]domain.BSU, error)
	GetBSUDetail(ctx context.Context, id int64) (*domain.BSUDetail, error)
	ExistsBSUNameOtherThan(ctx context.Context, nama string, excludeID int64) (bool, error)
	EnsureRW(ctx context.Context, idKorlap int64, namaRW string) (int64, error)
	CreateBSU(ctx context.Context, b *domain.BSU) (int64, error)
	UpdateBSU(ctx context.Context, b *domain.BSU, updatePassword bool) error
	SetBSUActive(ctx context.Context, id int64, active int, clearSession bool) error
	ActivateBSUByToken(ctx context.Context, token string) (bool, error)
	DeleteBSU(ctx context.Context, id int64) error
	InsertMapLocationBSU(ctx context.Context, namaBSU, namaPIC, alamat, lat, lng string) (int64, error)
	UpdateMapLocationBSU(ctx context.Context, id int64, namaBSU, namaPIC, alamat, lat, lng string) error
	ListBSUOnlineStatuses(ctx context.Context) ([]domain.BSUOnlineStatus, error)
	ListBSUMapLocations(ctx context.Context) ([]domain.BSUDetail, error)

	// Wilayah & Korlap
	ListKorwil(ctx context.Context) ([]domain.Korwil, error)
	FindKorwilByID(ctx context.Context, id int64) (*domain.Korwil, error)
	ListKelurahanByKecamatan(ctx context.Context, kecamatan string) ([]string, error)
	ListKorlapByWilayah(ctx context.Context, kecamatan, kelurahan string) ([]domain.Korlap, error)
	ListKorlap(ctx context.Context) ([]domain.Korlap, error)
	GetKorlap(ctx context.Context, id int64) (*domain.Korlap, error)
	SaveKorlap(ctx context.Context, k *domain.Korlap) error
	DeleteKorlap(ctx context.Context, id int64) error

	// Pengurus
	ListPengurus(ctx context.Context) ([]domain.Pengurus, error)
	GetPengurus(ctx context.Context, id int64) (*domain.Pengurus, error)
	SavePengurus(ctx context.Context, p *domain.Pengurus) error
	DeletePengurus(ctx context.Context, id int64) error

	// Lapak
	ListLapak(ctx context.Context) ([]domain.Lapak, error)
	ListLapakByBSU(ctx context.Context, bsuID int64) (bsuFound bool, lapaks []domain.Lapak, err error)
	GetLapak(ctx context.Context, id int64) (*domain.Lapak, error)
	SaveLapak(ctx context.Context, l *domain.Lapak) error
	DeleteLapak(ctx context.Context, id int64) error

	// Banner
	ListBanners(ctx context.Context, onlyActive bool) ([]domain.Banner, error)
	GetBanner(ctx context.Context, id int64) (*domain.Banner, error)
	SaveBanner(ctx context.Context, b *domain.Banner) (int64, error)
	SetBannerActive(ctx context.Context, id int64, active int) error
	DeleteBanner(ctx context.Context, id int64) error

	// Agenda (Mobile Read)
	ListUpcomingAgenda(ctx context.Context, fromDate time.Time) ([]domain.Agenda, error)
}

type WilayahBSUOption struct {
	ID      int64  `json:"id"`
	NamaBSU string `json:"nama_bsu"`
}

type WilayahLapakOption struct {
	ID        int64  `json:"id"`
	NamaLapak string `json:"nama_lapak"`
	Domisili  string `json:"domisili"`
}

type WilayahFilterOptions struct {
	Kecamatan []string             `json:"kecamatan"`
	Kelurahan []string             `json:"kelurahan"`
	RW        []string             `json:"rw"`
	BSU       []WilayahBSUOption   `json:"bsu"`
	Lapak     []WilayahLapakOption `json:"lapak"`
}

// WilayahFilterQuerier queries cascading dropdown options directly from MySQL.
type WilayahFilterQuerier interface {
	QueryWilayahFilterOptions(ctx context.Context, kecamatan, kelurahan, rw string) (*WilayahFilterOptions, error)
}

type MySQLMasterRepo struct {
	db *sql.DB
}

func NewMySQLMasterRepo(db *sql.DB) *MySQLMasterRepo {
	return &MySQLMasterRepo{db: db}
}

func (r *MySQLMasterRepo) QueryWilayahFilterOptions(ctx context.Context, kecamatan, kelurahan, rw string) (*WilayahFilterOptions, error) {
	kecamatan = strings.TrimSpace(kecamatan)
	kelurahan = strings.TrimSpace(kelurahan)
	rw = strings.TrimSpace(rw)

	res := &WilayahFilterOptions{
		Kecamatan: make([]string, 0),
		Kelurahan: make([]string, 0),
		RW:        make([]string, 0),
		BSU:       make([]WilayahBSUOption, 0),
		Lapak:     make([]WilayahLapakOption, 0),
	}

	// 1. Kecamatan (m_korwil + m_korlap)
	kRows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT nama_kecamatan FROM (
			SELECT nama_kecamatan FROM m_korwil WHERE nama_kecamatan IS NOT NULL AND nama_kecamatan <> ''
			UNION
			SELECT nama_kecamatan FROM m_korlap WHERE nama_kecamatan IS NOT NULL AND nama_kecamatan <> ''
		) t ORDER BY nama_kecamatan ASC`)
	if err != nil {
		return nil, err
	}
	for kRows.Next() {
		var s string
		if err := kRows.Scan(&s); err == nil {
			res.Kecamatan = append(res.Kecamatan, s)
		}
	}
	kRows.Close()

	// 2. Kelurahan (filtered by kecamatan if provided)
	kelQ := `SELECT DISTINCT nama_kelurahan FROM m_korlap WHERE nama_kelurahan IS NOT NULL AND nama_kelurahan <> ''`
	var kelArgs []any
	if kecamatan != "" {
		kelQ += ` AND nama_kecamatan = ?`
		kelArgs = append(kelArgs, kecamatan)
	}
	kelQ += ` ORDER BY nama_kelurahan ASC`
	lRows, err := r.db.QueryContext(ctx, kelQ, kelArgs...)
	if err != nil {
		return nil, err
	}
	for lRows.Next() {
		var s string
		if err := lRows.Scan(&s); err == nil {
			res.Kelurahan = append(res.Kelurahan, s)
		}
	}
	lRows.Close()

	// 3. RW (filtered by kecamatan & kelurahan)
	rwQ := `SELECT DISTINCT rw.nama_rw FROM m_rw rw LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap WHERE rw.nama_rw IS NOT NULL AND rw.nama_rw <> ''`
	var rwArgs []any
	if kecamatan != "" {
		rwQ += ` AND kl.nama_kecamatan = ?`
		rwArgs = append(rwArgs, kecamatan)
	}
	if kelurahan != "" {
		rwQ += ` AND kl.nama_kelurahan = ?`
		rwArgs = append(rwArgs, kelurahan)
	}
	rwQ += ` ORDER BY rw.nama_rw ASC`
	rRows, err := r.db.QueryContext(ctx, rwQ, rwArgs...)
	if err != nil {
		return nil, err
	}
	for rRows.Next() {
		var s string
		if err := rRows.Scan(&s); err == nil {
			res.RW = append(res.RW, s)
		}
	}
	rRows.Close()

	// 4. BSU (filtered by kecamatan, kelurahan, rw)
	bsuQ := `SELECT b.id, b.nama_bsu FROM m_bsu b LEFT JOIN m_rw rw ON rw.id = b.id_rw LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap WHERE 1=1`
	var bsuArgs []any
	if kecamatan != "" {
		bsuQ += ` AND kl.nama_kecamatan = ?`
		bsuArgs = append(bsuArgs, kecamatan)
	}
	if kelurahan != "" {
		bsuQ += ` AND kl.nama_kelurahan = ?`
		bsuArgs = append(bsuArgs, kelurahan)
	}
	if rw != "" {
		bsuQ += ` AND rw.nama_rw = ?`
		bsuArgs = append(bsuArgs, rw)
	}
	bsuQ += ` ORDER BY b.nama_bsu ASC`
	bRows, err := r.db.QueryContext(ctx, bsuQ, bsuArgs...)
	if err != nil {
		return nil, err
	}
	for bRows.Next() {
		var o WilayahBSUOption
		if err := bRows.Scan(&o.ID, &o.NamaBSU); err == nil {
			res.BSU = append(res.BSU, o)
		}
	}
	bRows.Close()

	// 5. Lapak (filtered by kecamatan if provided)
	lapQ := `SELECT l.id, l.nama_lapak, COALESCE(kw.nama_kecamatan, '') FROM m_lapak l LEFT JOIN m_korwil kw ON kw.id = l.id_korwil WHERE 1=1`
	var lapArgs []any
	if kecamatan != "" {
		lapQ += ` AND kw.nama_kecamatan = ?`
		lapArgs = append(lapArgs, kecamatan)
	}
	lapQ += ` ORDER BY l.nama_lapak ASC`
	lpRows, err := r.db.QueryContext(ctx, lapQ, lapArgs...)
	if err != nil {
		return nil, err
	}
	for lpRows.Next() {
		var o WilayahLapakOption
		if err := lpRows.Scan(&o.ID, &o.NamaLapak, &o.Domisili); err == nil {
			res.Lapak = append(res.Lapak, o)
		}
	}
	lpRows.Close()

	return res, nil
}

func (r *MySQLMasterRepo) ListBSUWithPenimbangan(ctx context.Context) ([]domain.BSUDetail, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT b.id, b.id_user, b.id_rw, b.email_bsu, b.nama_bsu, COALESCE(b.sk,''), COALESCE(b.nama_pic,''),
		       COALESCE(b.alamat,''), b.latitude, b.longitude, b.jumlah_nasabah, b.hari_buka, b.hari_tutup,
		       b.jam_buka, b.jam_tutup, b.is_active, b.last_ping,
		       COALESCE(rw.nama_rw,''), kl.id, COALESCE(kl.nama_kecamatan,''), COALESCE(kl.nama_kelurahan,''),
		       COALESCE((SELECT SUM(total_berat_all) FROM t_penimbangan WHERE t_penimbangan.id_user = b.id), 0)
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		ORDER BY b.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.BSUDetail
	for rows.Next() {
		var d domain.BSUDetail
		var idRW, idKorlap sql.NullInt64
		var ping sql.NullTime
		var jb, jt sql.NullString
		if err := rows.Scan(
			&d.ID, &d.IDUser, &idRW, &d.EmailBSU, &d.NamaBSU, &d.SK, &d.NamaPIC,
			&d.Alamat, &d.Latitude, &d.Longitude, &d.JumlahNasabah, &d.HariBuka, &d.HariTutup,
			&jb, &jt, &d.IsActive, &ping,
			&d.NamaRW, &idKorlap, &d.NamaKecamatan, &d.NamaKelurahan, &d.TotalPenimbangan,
		); err != nil {
			return nil, err
		}
		if idRW.Valid {
			v := idRW.Int64
			d.IDRW = &v
		}
		if idKorlap.Valid {
			v := idKorlap.Int64
			d.IDKorlap = &v
		}
		if ping.Valid {
			t := ping.Time
			d.LastPing = &t
		}
		d.JamBuka = jb.String
		d.JamTutup = jt.String
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) ListAllBSU(ctx context.Context) ([]domain.BSU, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, id_user, id_rw, email_bsu, nama_bsu, COALESCE(sk,''), COALESCE(nama_pic,''),
		       COALESCE(alamat,''), latitude, longitude, jumlah_nasabah, hari_buka, hari_tutup,
		       jam_buka, jam_tutup, is_active, last_ping
		FROM m_bsu ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.BSU
	for rows.Next() {
		var b domain.BSU
		var idRW sql.NullInt64
		var ping sql.NullTime
		var jb, jt sql.NullString
		if err := rows.Scan(
			&b.ID, &b.IDUser, &idRW, &b.EmailBSU, &b.NamaBSU, &b.SK, &b.NamaPIC,
			&b.Alamat, &b.Latitude, &b.Longitude, &b.JumlahNasabah, &b.HariBuka, &b.HariTutup,
			&jb, &jt, &b.IsActive, &ping,
		); err != nil {
			return nil, err
		}
		if idRW.Valid {
			v := idRW.Int64
			b.IDRW = &v
		}
		if ping.Valid {
			t := ping.Time
			b.LastPing = &t
		}
		b.JamBuka = jb.String
		b.JamTutup = jt.String
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) GetBSUDetail(ctx context.Context, id int64) (*domain.BSUDetail, error) {
	var d domain.BSUDetail
	var idRW, idKorlap sql.NullInt64
	var ping sql.NullTime
	var jb, jt sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT b.id, b.id_user, b.id_rw, b.email_bsu, b.nama_bsu, COALESCE(b.sk,''), COALESCE(b.nama_pic,''),
		       COALESCE(b.alamat,''), b.latitude, b.longitude, b.jumlah_nasabah, b.hari_buka, b.hari_tutup,
		       b.jam_buka, b.jam_tutup, b.is_active, b.last_ping,
		       COALESCE(rw.nama_rw,''), kl.id, COALESCE(kl.nama_kecamatan,''), COALESCE(kl.nama_kelurahan,'')
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		WHERE b.id = ? LIMIT 1`, id).Scan(
		&d.ID, &d.IDUser, &idRW, &d.EmailBSU, &d.NamaBSU, &d.SK, &d.NamaPIC,
		&d.Alamat, &d.Latitude, &d.Longitude, &d.JumlahNasabah, &d.HariBuka, &d.HariTutup,
		&jb, &jt, &d.IsActive, &ping,
		&d.NamaRW, &idKorlap, &d.NamaKecamatan, &d.NamaKelurahan,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if idRW.Valid {
		v := idRW.Int64
		d.IDRW = &v
	}
	if idKorlap.Valid {
		v := idKorlap.Int64
		d.IDKorlap = &v
	}
	if ping.Valid {
		t := ping.Time
		d.LastPing = &t
	}
	d.JamBuka = jb.String
	d.JamTutup = jt.String
	return &d, nil
}

func (r *MySQLMasterRepo) ExistsBSUNameOtherThan(ctx context.Context, nama string, excludeID int64) (bool, error) {
	var cnt int
	if excludeID > 0 {
		err := r.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM m_bsu WHERE LOWER(nama_bsu) = ? AND id != ?`,
			strings.ToLower(strings.TrimSpace(nama)), excludeID).Scan(&cnt)
		return cnt > 0, err
	}
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM m_bsu WHERE LOWER(nama_bsu) = ?`,
		strings.ToLower(strings.TrimSpace(nama))).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLMasterRepo) EnsureRW(ctx context.Context, idKorlap int64, namaRW string) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx,
		`SELECT id FROM m_rw WHERE id_korlap = ? AND nama_rw = ? LIMIT 1`,
		idKorlap, namaRW).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO m_rw (id_korlap, nama_rw, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		idKorlap, namaRW, time.Now(), time.Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateBSU supplies strict-MySQL-safe non-null defaults for every NOT NULL column in m_bsu.
func (r *MySQLMasterRepo) CreateBSU(ctx context.Context, b *domain.BSU) (int64, error) {
	jb := defaultTime(b.JamBuka)
	jt := defaultTime(b.JamTutup)
	now := time.Now()
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO m_bsu (
			id_user, id_rw, email_bsu, password, nama_bsu, sk, nama_pic, alamat,
			latitude, longitude, jumlah_nasabah, hari_buka, hari_tutup,
			jam_buka, jam_tutup, is_active, token, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.IDUser, b.IDRW, b.EmailBSU, b.Password, b.NamaBSU, b.SK, b.NamaPIC, b.Alamat,
		b.Latitude, b.Longitude, b.JumlahNasabah, b.HariBuka, b.HariTutup,
		jb, jt, b.IsActive, b.Token, now, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *MySQLMasterRepo) UpdateBSU(ctx context.Context, b *domain.BSU, updatePassword bool) error {
	jb := defaultTime(b.JamBuka)
	jt := defaultTime(b.JamTutup)
	now := time.Now()
	if updatePassword {
		_, err := r.db.ExecContext(ctx, `
			UPDATE m_bsu
			SET nama_bsu=?, sk=?, email_bsu=?, nama_pic=?, alamat=?, jumlah_nasabah=?,
			    hari_buka=?, hari_tutup=?, jam_buka=?, jam_tutup=?, latitude=?, longitude=?,
			    id_rw=?, password=?, updated_at=?
			WHERE id=?`,
			b.NamaBSU, b.SK, b.EmailBSU, b.NamaPIC, b.Alamat, b.JumlahNasabah,
			b.HariBuka, b.HariTutup, jb, jt, b.Latitude, b.Longitude,
			b.IDRW, b.Password, now, b.ID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE m_bsu
		SET nama_bsu=?, sk=?, email_bsu=?, nama_pic=?, alamat=?, jumlah_nasabah=?,
		    hari_buka=?, hari_tutup=?, jam_buka=?, jam_tutup=?, latitude=?, longitude=?,
		    id_rw=?, updated_at=?
		WHERE id=?`,
		b.NamaBSU, b.SK, b.EmailBSU, b.NamaPIC, b.Alamat, b.JumlahNasabah,
		b.HariBuka, b.HariTutup, jb, jt, b.Latitude, b.Longitude,
		b.IDRW, now, b.ID)
	return err
}

// BSUBulkStatusUpdater is an optional interface implemented by MySQLMasterRepo
// to update multiple BSU statuses in a single batched SQL statement.
type BSUBulkStatusUpdater interface {
	SetBSUActiveBulk(ctx context.Context, ids []int64, active int, clearSession bool) (int64, error)
}

func (r *MySQLMasterRepo) SetBSUActive(ctx context.Context, id int64, active int, clearSession bool) error {
	if clearSession {
		_, err := r.db.ExecContext(ctx,
			`UPDATE m_bsu SET is_active=?, token=NULL, last_ping=NULL, updated_at=? WHERE id=?`,
			active, time.Now(), id)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET is_active=?, updated_at=? WHERE id=?`,
		active, time.Now(), id)
	return err
}

func (r *MySQLMasterRepo) SetBSUActiveBulk(ctx context.Context, ids []int64, active int, clearSession bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	now := time.Now()
	const batchSize = 500
	var totalAffected int64

	for start := 0; start < len(ids); start += batchSize {
		end := start + batchSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)+2)
		args = append(args, active, now)
		for _, id := range chunk {
			args = append(args, id)
		}

		query := `UPDATE m_bsu SET is_active=?, updated_at=? WHERE id IN (` + placeholders + `)`
		if clearSession {
			query = `UPDATE m_bsu SET is_active=?, token=NULL, last_ping=NULL, updated_at=? WHERE id IN (` + placeholders + `)`
		}
		res, err := r.db.ExecContext(ctx, query, args...)
		if err != nil {
			return totalAffected, err
		}
		if n, err := res.RowsAffected(); err == nil {
			totalAffected += n
		}
	}
	return totalAffected, nil
}

func (r *MySQLMasterRepo) ActivateBSUByToken(ctx context.Context, token string) (bool, error) {
	if strings.TrimSpace(token) == "" {
		return false, nil
	}
	var id int64
	err := r.db.QueryRowContext(ctx, `SELECT id FROM m_bsu WHERE token = ? LIMIT 1`, token).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = r.db.ExecContext(ctx,
		`UPDATE m_bsu SET is_active=1, token=NULL, updated_at=? WHERE id=?`, time.Now(), id)
	return err == nil, err
}

func (r *MySQLMasterRepo) DeleteBSU(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM m_bsu WHERE id = ?`, id)
	return err
}

// InsertMapLocationBSU fixes the baseline CI4 strict-mode bug by populating all NOT NULL columns safely.
func (r *MySQLMasterRepo) InsertMapLocationBSU(ctx context.Context, namaBSU, namaPIC, alamat, lat, lng string) (int64, error) {
	now := time.Now()
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO m_bsu (
			id_user, email_bsu, password, nama_bsu, nama_pic, alamat,
			latitude, longitude, jumlah_nasabah, hari_buka, hari_tutup,
			jam_buka, jam_tutup, is_active, created_at, updated_at
		) VALUES (0, '', '', ?, ?, ?, ?, ?, 0, '', '', '00:00:00', '00:00:00', 0, ?, ?)`,
		namaBSU, namaPIC, alamat, lat, lng, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *MySQLMasterRepo) UpdateMapLocationBSU(ctx context.Context, id int64, namaBSU, namaPIC, alamat, lat, lng string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET nama_bsu=?, nama_pic=?, alamat=?, latitude=?, longitude=?, updated_at=? WHERE id=?`,
		namaBSU, namaPIC, alamat, lat, lng, time.Now(), id)
	return err
}

func (r *MySQLMasterRepo) ListBSUOnlineStatuses(ctx context.Context) ([]domain.BSUOnlineStatus, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, last_ping FROM m_bsu ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	threshold := time.Now().Add(-5 * time.Minute)
	var out []domain.BSUOnlineStatus
	for rows.Next() {
		var id int64
		var ping sql.NullTime
		if err := rows.Scan(&id, &ping); err != nil {
			return nil, err
		}
		var lp *string
		isOnline := false
		if ping.Valid {
			s := ping.Time.Format("2006-01-02 15:04:05")
			lp = &s
			isOnline = ping.Time.After(threshold)
		}
		out = append(out, domain.BSUOnlineStatus{ID: id, IsOnline: isOnline, LastPing: lp})
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) ListBSUMapLocations(ctx context.Context) ([]domain.BSUDetail, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT b.id, b.nama_bsu, COALESCE(b.nama_pic,''), COALESCE(b.alamat,''), b.latitude, b.longitude, b.last_ping,
		       COALESCE(kl.nama_kecamatan,''), COALESCE(kl.nama_kelurahan,'')
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		ORDER BY kl.nama_kecamatan ASC, b.nama_bsu ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.BSUDetail
	for rows.Next() {
		var d domain.BSUDetail
		var ping sql.NullTime
		if err := rows.Scan(&d.ID, &d.NamaBSU, &d.NamaPIC, &d.Alamat, &d.Latitude, &d.Longitude, &ping, &d.NamaKecamatan, &d.NamaKelurahan); err != nil {
			return nil, err
		}
		if ping.Valid {
			t := ping.Time
			d.LastPing = &t
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---------- Wilayah & Korlap ----------

func (r *MySQLMasterRepo) ListKorwil(ctx context.Context) ([]domain.Korwil, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, nama_kecamatan FROM m_korwil ORDER BY nama_kecamatan ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Korwil
	for rows.Next() {
		var k domain.Korwil
		if err := rows.Scan(&k.ID, &k.NamaKecamatan); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) FindKorwilByID(ctx context.Context, id int64) (*domain.Korwil, error) {
	var k domain.Korwil
	err := r.db.QueryRowContext(ctx, `SELECT id, nama_kecamatan FROM m_korwil WHERE id = ? LIMIT 1`, id).Scan(&k.ID, &k.NamaKecamatan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &k, err
}

func (r *MySQLMasterRepo) ListKelurahanByKecamatan(ctx context.Context, kecamatan string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT DISTINCT nama_kelurahan FROM m_korlap WHERE nama_kecamatan = ? ORDER BY nama_kelurahan ASC`, kecamatan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) ListKorlapByWilayah(ctx context.Context, kecamatan, kelurahan string) ([]domain.Korlap, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, nama_korlap FROM m_korlap WHERE nama_kecamatan = ? AND nama_kelurahan = ? ORDER BY nama_korlap ASC`,
		kecamatan, kelurahan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Korlap
	for rows.Next() {
		var k domain.Korlap
		if err := rows.Scan(&k.ID, &k.NamaKorlap); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) ListKorlap(ctx context.Context) ([]domain.Korlap, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, nama_korlap, nama_kecamatan, nama_kelurahan, id_korwil FROM m_korlap ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Korlap
	for rows.Next() {
		var k domain.Korlap
		var kw sql.NullInt64
		if err := rows.Scan(&k.ID, &k.NamaKorlap, &k.NamaKecamatan, &k.NamaKelurahan, &kw); err != nil {
			return nil, err
		}
		if kw.Valid {
			v := kw.Int64
			k.IDKorwil = &v
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) GetKorlap(ctx context.Context, id int64) (*domain.Korlap, error) {
	var k domain.Korlap
	var kw sql.NullInt64
	err := r.db.QueryRowContext(ctx,
		`SELECT id, nama_korlap, nama_kecamatan, nama_kelurahan, id_korwil FROM m_korlap WHERE id = ? LIMIT 1`, id).
		Scan(&k.ID, &k.NamaKorlap, &k.NamaKecamatan, &k.NamaKelurahan, &kw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if kw.Valid {
		v := kw.Int64
		k.IDKorwil = &v
	}
	return &k, err
}

func (r *MySQLMasterRepo) SaveKorlap(ctx context.Context, k *domain.Korlap) error {
	if k.ID > 0 {
		_, err := r.db.ExecContext(ctx,
			`UPDATE m_korlap SET nama_korlap=?, id_korwil=?, nama_kecamatan=?, nama_kelurahan=? WHERE id=?`,
			k.NamaKorlap, k.IDKorwil, k.NamaKecamatan, k.NamaKelurahan, k.ID)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO m_korlap (nama_korlap, id_korwil, nama_kecamatan, nama_kelurahan) VALUES (?, ?, ?, ?)`,
		k.NamaKorlap, k.IDKorwil, k.NamaKecamatan, k.NamaKelurahan)
	return err
}

func (r *MySQLMasterRepo) DeleteKorlap(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM m_korlap WHERE id = ?`, id)
	return err
}

// ---------- Pengurus ----------

func (r *MySQLMasterRepo) ListPengurus(ctx context.Context) ([]domain.Pengurus, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, CAST(nip AS CHAR), nama_pengurus, jabatan FROM m_pengurus ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Pengurus
	for rows.Next() {
		var p domain.Pengurus
		if err := rows.Scan(&p.ID, &p.NIP, &p.NamaPengurus, &p.Jabatan); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) GetPengurus(ctx context.Context, id int64) (*domain.Pengurus, error) {
	var p domain.Pengurus
	err := r.db.QueryRowContext(ctx, `SELECT id, CAST(nip AS CHAR), nama_pengurus, jabatan FROM m_pengurus WHERE id = ? LIMIT 1`, id).
		Scan(&p.ID, &p.NIP, &p.NamaPengurus, &p.Jabatan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

func (r *MySQLMasterRepo) SavePengurus(ctx context.Context, p *domain.Pengurus) error {
	if p.ID > 0 {
		_, err := r.db.ExecContext(ctx, `UPDATE m_pengurus SET nip=?, nama_pengurus=?, jabatan=? WHERE id=?`,
			p.NIP, p.NamaPengurus, p.Jabatan, p.ID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO m_pengurus (nip, nama_pengurus, jabatan) VALUES (?, ?, ?)`,
		p.NIP, p.NamaPengurus, p.Jabatan)
	return err
}

func (r *MySQLMasterRepo) DeletePengurus(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM m_pengurus WHERE id = ?`, id)
	return err
}

// ---------- Lapak ----------

func (r *MySQLMasterRepo) ListLapak(ctx context.Context) ([]domain.Lapak, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.nama_lapak, COALESCE(l.alamat_lapak,''), l.id_korwil, l.tipe_lapak, COALESCE(k.nama_kecamatan,'')
		FROM m_lapak l
		LEFT JOIN m_korwil k ON k.id = l.id_korwil
		ORDER BY l.nama_lapak ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Lapak
	for rows.Next() {
		var l domain.Lapak
		var kw sql.NullInt64
		if err := rows.Scan(&l.ID, &l.NamaLapak, &l.AlamatLapak, &kw, &l.TipeLapak, &l.Domisili); err != nil {
			return nil, err
		}
		if kw.Valid {
			v := kw.Int64
			l.IDKorwil = &v
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) ListLapakByBSU(ctx context.Context, bsuID int64) (bool, []domain.Lapak, error) {
	var kec sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT k.nama_kecamatan
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap k ON k.id = rw.id_korlap
		WHERE b.id = ? LIMIT 1`, bsuID).Scan(&kec)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if !kec.Valid || strings.TrimSpace(kec.String) == "" {
		return true, []domain.Lapak{}, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.nama_lapak, COALESCE(l.alamat_lapak,''), l.tipe_lapak
		FROM m_lapak l
		JOIN m_korwil kw ON kw.id = l.id_korwil
		WHERE kw.nama_kecamatan = ?
		ORDER BY l.nama_lapak ASC`, kec.String)
	if err != nil {
		return true, nil, err
	}
	defer rows.Close()

	out := make([]domain.Lapak, 0)
	for rows.Next() {
		var l domain.Lapak
		if err := rows.Scan(&l.ID, &l.NamaLapak, &l.AlamatLapak, &l.TipeLapak); err != nil {
			return true, nil, err
		}
		out = append(out, l)
	}
	return true, out, rows.Err()
}

func (r *MySQLMasterRepo) GetLapak(ctx context.Context, id int64) (*domain.Lapak, error) {
	var l domain.Lapak
	var kw sql.NullInt64
	err := r.db.QueryRowContext(ctx,
		`SELECT id, nama_lapak, COALESCE(alamat_lapak,''), id_korwil, tipe_lapak FROM m_lapak WHERE id = ? LIMIT 1`, id).
		Scan(&l.ID, &l.NamaLapak, &l.AlamatLapak, &kw, &l.TipeLapak)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if kw.Valid {
		v := kw.Int64
		l.IDKorwil = &v
	}
	return &l, err
}

func (r *MySQLMasterRepo) SaveLapak(ctx context.Context, l *domain.Lapak) error {
	now := time.Now()
	if l.ID > 0 {
		_, err := r.db.ExecContext(ctx,
			`UPDATE m_lapak SET nama_lapak=?, alamat_lapak=?, id_korwil=?, tipe_lapak=?, updated_at=? WHERE id=?`,
			l.NamaLapak, l.AlamatLapak, l.IDKorwil, l.TipeLapak, now, l.ID)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO m_lapak (nama_lapak, alamat_lapak, id_korwil, tipe_lapak, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		l.NamaLapak, l.AlamatLapak, l.IDKorwil, l.TipeLapak, now, now)
	return err
}

func (r *MySQLMasterRepo) DeleteLapak(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM m_lapak WHERE id = ?`, id)
	return err
}

// ---------- Banner ----------

func (r *MySQLMasterRepo) ListBanners(ctx context.Context, onlyActive bool) ([]domain.Banner, error) {
	q := `SELECT id, gambar, urutan, is_active, created_at, updated_at FROM m_banner`
	if onlyActive {
		q += ` WHERE is_active = 1`
	}
	q += ` ORDER BY urutan ASC, id ASC`

	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Banner, 0)
	for rows.Next() {
		var b domain.Banner
		var ca, ua sql.NullTime
		if err := rows.Scan(&b.ID, &b.Gambar, &b.Urutan, &b.IsActive, &ca, &ua); err != nil {
			return nil, err
		}
		if ca.Valid {
			t := ca.Time
			b.CreatedAt = &t
		}
		if ua.Valid {
			t := ua.Time
			b.UpdatedAt = &t
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *MySQLMasterRepo) GetBanner(ctx context.Context, id int64) (*domain.Banner, error) {
	var b domain.Banner
	var ca, ua sql.NullTime
	err := r.db.QueryRowContext(ctx,
		`SELECT id, gambar, urutan, is_active, created_at, updated_at FROM m_banner WHERE id = ? LIMIT 1`, id).
		Scan(&b.ID, &b.Gambar, &b.Urutan, &b.IsActive, &ca, &ua)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if ca.Valid {
		t := ca.Time
		b.CreatedAt = &t
	}
	if ua.Valid {
		t := ua.Time
		b.UpdatedAt = &t
	}
	return &b, err
}

func (r *MySQLMasterRepo) SaveBanner(ctx context.Context, b *domain.Banner) (int64, error) {
	now := time.Now()
	if b.ID > 0 {
		if b.Gambar != "" {
			_, err := r.db.ExecContext(ctx,
				`UPDATE m_banner SET gambar=?, urutan=?, updated_at=? WHERE id=?`,
				b.Gambar, b.Urutan, now, b.ID)
			return b.ID, err
		}
		_, err := r.db.ExecContext(ctx,
			`UPDATE m_banner SET urutan=?, updated_at=? WHERE id=?`,
			b.Urutan, now, b.ID)
		return b.ID, err
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO m_banner (gambar, urutan, is_active, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
		b.Gambar, b.Urutan, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *MySQLMasterRepo) SetBannerActive(ctx context.Context, id int64, active int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE m_banner SET is_active=?, updated_at=? WHERE id=?`, active, time.Now(), id)
	return err
}

func (r *MySQLMasterRepo) DeleteBanner(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM m_banner WHERE id = ?`, id)
	return err
}

// ---------- Agenda ----------

func (r *MySQLMasterRepo) ListUpcomingAgenda(ctx context.Context, fromDate time.Time) ([]domain.Agenda, error) {
	startOfDay := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, fromDate.Location())
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, title, category, start_date, end_date, start_clock, end_clock, is_all_day
		FROM t_kalender_kegiatan
		WHERE start_date >= ?
		ORDER BY start_date ASC`, startOfDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Agenda, 0)
	for rows.Next() {
		var a domain.Agenda
		var sd, ed time.Time
		var sc, ec sql.NullString
		var allDay int
		if err := rows.Scan(&a.ID, &a.Title, &a.Category, &sd, &ed, &sc, &ec, &allDay); err != nil {
			return nil, err
		}
		a.StartDate = sd.Format("2006-01-02 15:04:05")
		a.EndDate = ed.Format("2006-01-02 15:04:05")
		a.StartClock = trimClockHHMM(sc.String)
		a.EndClock = trimClockHHMM(ec.String)
		a.IsAllDay = allDay == 1
		out = append(out, a)
	}
	return out, rows.Err()
}

func defaultTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "00:00:00"
	}
	if len(raw) == 5 {
		return raw + ":00"
	}
	return raw
}

func trimClockHHMM(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 5 {
		return raw[:5]
	}
	return raw
}
