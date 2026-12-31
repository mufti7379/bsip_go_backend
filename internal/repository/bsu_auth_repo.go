package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bsip-backend/internal/domain"
)

type BSUAuthRepository interface {
	FindByEmail(ctx context.Context, email string) (*domain.BSU, error)
	FindByID(ctx context.Context, id int64) (*domain.BSU, error)
	ExistsEmailOtherThan(ctx context.Context, email string, excludeID int64) (bool, error)
	SumPenimbanganByBSU(ctx context.Context, bsuID int64) (float64, error)
	UpdateLoginSession(ctx context.Context, bsuID int64, token string, ping time.Time) error
	UpdateLastPing(ctx context.Context, bsuID int64, ping time.Time) error
	ClearLoginSession(ctx context.Context, bsuID int64) error
	UpdateProfile(ctx context.Context, bsu *domain.BSU) error
	UpdatePassword(ctx context.Context, bsuID int64, passwordHash string) error
}

type MySQLBSUAuthRepo struct {
	db *sql.DB
}

func NewMySQLBSUAuthRepo(db *sql.DB) *MySQLBSUAuthRepo {
	return &MySQLBSUAuthRepo{db: db}
}

func (r *MySQLBSUAuthRepo) FindByEmail(ctx context.Context, email string) (*domain.BSU, error) {
	return r.scanOne(r.db.QueryRowContext(ctx,
		`SELECT id, id_user, id_rw, email_bsu, password, nama_bsu, COALESCE(sk,''), COALESCE(nama_pic,''), COALESCE(alamat,''),
		        latitude, longitude, jumlah_nasabah, hari_buka, hari_tutup, jam_buka, jam_tutup, is_active, token, last_ping
		 FROM m_bsu WHERE email_bsu = ? LIMIT 1`, email))
}

func (r *MySQLBSUAuthRepo) FindByID(ctx context.Context, id int64) (*domain.BSU, error) {
	return r.scanOne(r.db.QueryRowContext(ctx,
		`SELECT id, id_user, id_rw, email_bsu, password, nama_bsu, COALESCE(sk,''), COALESCE(nama_pic,''), COALESCE(alamat,''),
		        latitude, longitude, jumlah_nasabah, hari_buka, hari_tutup, jam_buka, jam_tutup, is_active, token, last_ping
		 FROM m_bsu WHERE id = ? LIMIT 1`, id))
}

func (r *MySQLBSUAuthRepo) scanOne(row *sql.Row) (*domain.BSU, error) {
	var b domain.BSU
	var idRW sql.NullInt64
	var tok sql.NullString
	var ping sql.NullTime
	var jamBuka, jamTutup sql.NullString

	err := row.Scan(
		&b.ID, &b.IDUser, &idRW, &b.EmailBSU, &b.Password, &b.NamaBSU, &b.SK, &b.NamaPIC, &b.Alamat,
		&b.Latitude, &b.Longitude, &b.JumlahNasabah, &b.HariBuka, &b.HariTutup, &jamBuka, &jamTutup,
		&b.IsActive, &tok, &ping,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if idRW.Valid {
		v := idRW.Int64
		b.IDRW = &v
	}
	if tok.Valid {
		s := tok.String
		b.Token = &s
	}
	if ping.Valid {
		t := ping.Time
		b.LastPing = &t
	}
	if jamBuka.Valid {
		b.JamBuka = jamBuka.String
	}
	if jamTutup.Valid {
		b.JamTutup = jamTutup.String
	}
	return &b, nil
}

func (r *MySQLBSUAuthRepo) ExistsEmailOtherThan(ctx context.Context, email string, excludeID int64) (bool, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM m_bsu WHERE email_bsu = ? AND id != ?`, email, excludeID).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLBSUAuthRepo) SumPenimbanganByBSU(ctx context.Context, bsuID int64) (float64, error) {
	var total sql.NullFloat64
	err := r.db.QueryRowContext(ctx,
		`SELECT SUM(total_berat_all) FROM t_penimbangan WHERE id_user = ?`, bsuID).Scan(&total)
	if err != nil {
		return 0, err
	}
	if !total.Valid {
		return 0, nil
	}
	return total.Float64, nil
}

func (r *MySQLBSUAuthRepo) UpdateLoginSession(ctx context.Context, bsuID int64, token string, ping time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET token = ?, last_ping = ?, updated_at = ? WHERE id = ?`,
		token, ping, ping, bsuID)
	return err
}

func (r *MySQLBSUAuthRepo) UpdateLastPing(ctx context.Context, bsuID int64, ping time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET last_ping = ? WHERE id = ?`, ping, bsuID)
	return err
}

func (r *MySQLBSUAuthRepo) ClearLoginSession(ctx context.Context, bsuID int64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET last_ping = NULL, token = NULL WHERE id = ?`, bsuID)
	return err
}

func (r *MySQLBSUAuthRepo) UpdateProfile(ctx context.Context, b *domain.BSU) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu
		 SET nama_pic = ?, email_bsu = ?, alamat = ?, jumlah_nasabah = ?,
		     latitude = ?, longitude = ?, hari_buka = ?, jam_buka = ?, jam_tutup = ?, updated_at = ?
		 WHERE id = ?`,
		b.NamaPIC, b.EmailBSU, b.Alamat, b.JumlahNasabah,
		b.Latitude, b.Longitude, b.HariBuka, b.JamBuka, b.JamTutup, time.Now(), b.ID)
	return err
}

func (r *MySQLBSUAuthRepo) UpdatePassword(ctx context.Context, bsuID int64, passwordHash string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE m_bsu SET password = ?, updated_at = ? WHERE id = ?`,
		passwordHash, time.Now(), bsuID)
	return err
}
