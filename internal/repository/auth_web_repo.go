package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"bsip-backend/internal/domain"
)

type UserRepository interface {
	FindByEmail(ctx context.Context, email string) (*domain.User, error)
	FindByID(ctx context.Context, id int64) (*domain.User, error)
	ListAll(ctx context.Context) ([]domain.User, error)
	Create(ctx context.Context, u *domain.User) (int64, error)
	Update(ctx context.Context, u *domain.User) error
	UpdateProfile(ctx context.Context, id int64, namaLengkap, jabatan string, passwordHash *string, foto *string, updateFoto bool) error
	UpdatePasswordByEmail(ctx context.Context, email, passwordHash string) error
	Delete(ctx context.Context, id int64) error
}

type LoginSessionRepository interface {
	Register(ctx context.Context, userID int64, deviceLabel, ip string) (string, error)
	ListForUser(ctx context.Context, userID int64) ([]domain.LoginSession, error)
	IsRevoked(ctx context.Context, deviceUID string) bool
	DeleteForUser(ctx context.Context, id, userID int64, currentDeviceUID string) (bool, error)
	DeleteByDeviceUID(ctx context.Context, deviceUID string) error
	DeleteAllForUser(ctx context.Context, userID int64) error
	DeleteOtherDevicesForUser(ctx context.Context, userID int64, currentDeviceUID string) error
}

type LoginOTPRepository interface {
	ReplaceForUser(ctx context.Context, otp *domain.LoginOTP) error
	FindActiveLatest(ctx context.Context, userID int64, now time.Time) (*domain.LoginOTP, error)
	IncrementAttempts(ctx context.Context, id int64, attempts int) error
	DeleteByID(ctx context.Context, id int64) error
	DeleteByUserID(ctx context.Context, userID int64) error
}

type PasswordResetRepository interface {
	ReplaceForEmail(ctx context.Context, pr *domain.PasswordReset) error
	FindValidByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*domain.PasswordReset, error)
	DeleteByID(ctx context.Context, id int64) error
}

type TOTPRepository interface {
	FindByUserID(ctx context.Context, userID int64) (*domain.UserTOTP, error)
	Upsert(ctx context.Context, rec *domain.UserTOTP) error
	Enable(ctx context.Context, userID int64, verifiedAt time.Time) error
	DeleteByUserID(ctx context.Context, userID int64) error
}

type TOTPResetRepository interface {
	ReplaceForUser(ctx context.Context, rec *domain.TOTPReset) error
	FindValidByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*domain.TOTPReset, error)
	DeleteByID(ctx context.Context, id int64) error
	DeleteByUserID(ctx context.Context, userID int64) error
}

// ---------- MySQL Implementations ----------

type MySQLUserRepo struct {
	db *sql.DB
}

func NewMySQLUserRepo(db *sql.DB) *MySQLUserRepo {
	return &MySQLUserRepo{db: db}
}

func (r *MySQLUserRepo) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	return r.scanOne(r.db.QueryRowContext(ctx,
		`SELECT id, email, password, nama_lengkap, jabatan, foto, role_id, is_active, last_login, created_at, updated_at, is_temp_password, temp_password_expired_at
		 FROM user WHERE email = ? LIMIT 1`, email))
}

func (r *MySQLUserRepo) FindByID(ctx context.Context, id int64) (*domain.User, error) {
	return r.scanOne(r.db.QueryRowContext(ctx,
		`SELECT id, email, password, nama_lengkap, jabatan, foto, role_id, is_active, last_login, created_at, updated_at, is_temp_password, temp_password_expired_at
		 FROM user WHERE id = ? LIMIT 1`, id))
}

func (r *MySQLUserRepo) scanOne(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var foto sql.NullString
	var lastLogin, createdAt, updatedAt, tempExp sql.NullTime
	var isTemp sql.NullInt64

	err := row.Scan(
		&u.ID, &u.Email, &u.Password, &u.NamaLengkap, &u.Jabatan, &foto,
		&u.RoleID, &u.IsActive, &lastLogin, &createdAt, &updatedAt, &isTemp, &tempExp,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if foto.Valid {
		s := foto.String
		u.Foto = &s
	}
	if lastLogin.Valid {
		t := lastLogin.Time
		u.LastLogin = &t
	}
	if createdAt.Valid {
		t := createdAt.Time
		u.CreatedAt = &t
	}
	if updatedAt.Valid {
		t := updatedAt.Time
		u.UpdatedAt = &t
	}
	if isTemp.Valid {
		u.IsTempPassword = int(isTemp.Int64)
	}
	if tempExp.Valid {
		t := tempExp.Time
		u.TempPasswordExpiredAt = &t
	}
	return &u, nil
}

func (r *MySQLUserRepo) ListAll(ctx context.Context) ([]domain.User, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, email, nama_lengkap, jabatan, foto, role_id, is_active, last_login, created_at, updated_at, is_temp_password, temp_password_expired_at
		 FROM user ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.User
	for rows.Next() {
		var u domain.User
		var foto sql.NullString
		var lastLogin, createdAt, updatedAt, tempExp sql.NullTime
		var isTemp sql.NullInt64
		if err := rows.Scan(
			&u.ID, &u.Email, &u.NamaLengkap, &u.Jabatan, &foto,
			&u.RoleID, &u.IsActive, &lastLogin, &createdAt, &updatedAt, &isTemp, &tempExp,
		); err != nil {
			return nil, err
		}
		if foto.Valid {
			s := foto.String
			u.Foto = &s
		}
		if lastLogin.Valid {
			t := lastLogin.Time
			u.LastLogin = &t
		}
		if createdAt.Valid {
			t := createdAt.Time
			u.CreatedAt = &t
		}
		if updatedAt.Valid {
			t := updatedAt.Time
			u.UpdatedAt = &t
		}
		if isTemp.Valid {
			u.IsTempPassword = int(isTemp.Int64)
		}
		if tempExp.Valid {
			t := tempExp.Time
			u.TempPasswordExpiredAt = &t
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *MySQLUserRepo) Create(ctx context.Context, u *domain.User) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO user (email, password, nama_lengkap, jabatan, role_id, is_active, is_temp_password, temp_password_expired_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.Email, u.Password, u.NamaLengkap, u.Jabatan, u.RoleID, u.IsActive, u.IsTempPassword, u.TempPasswordExpiredAt, time.Now(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *MySQLUserRepo) Update(ctx context.Context, u *domain.User) error {
	if u.Password != "" {
		_, err := r.db.ExecContext(ctx,
			`UPDATE user SET email=?, nama_lengkap=?, jabatan=?, role_id=?, is_active=?, is_temp_password=?, temp_password_expired_at=?, password=? WHERE id=?`,
			u.Email, u.NamaLengkap, u.Jabatan, u.RoleID, u.IsActive, u.IsTempPassword, u.TempPasswordExpiredAt, u.Password, u.ID,
		)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE user SET email=?, nama_lengkap=?, jabatan=?, role_id=?, is_active=?, is_temp_password=?, temp_password_expired_at=? WHERE id=?`,
		u.Email, u.NamaLengkap, u.Jabatan, u.RoleID, u.IsActive, u.IsTempPassword, u.TempPasswordExpiredAt, u.ID,
	)
	return err
}

func (r *MySQLUserRepo) UpdateProfile(ctx context.Context, id int64, namaLengkap, jabatan string, passwordHash *string, foto *string, updateFoto bool) error {
	sets := []string{"nama_lengkap = ?", "jabatan = ?"}
	args := []any{namaLengkap, jabatan}
	if passwordHash != nil {
		sets = append(sets, "password = ?")
		args = append(args, *passwordHash)
	}
	if updateFoto {
		sets = append(sets, "foto = ?")
		if foto == nil {
			args = append(args, nil)
		} else {
			args = append(args, *foto)
		}
	}
	args = append(args, id)
	_, err := r.db.ExecContext(ctx, "UPDATE user SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	return err
}

func (r *MySQLUserRepo) UpdatePasswordByEmail(ctx context.Context, email, passwordHash string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user SET password = ? WHERE email = ?`, passwordHash, email)
	return err
}

func (r *MySQLUserRepo) Delete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user WHERE id = ?`, id)
	return err
}

// ---------- LoginSessionRepository ----------

type MySQLLoginSessionRepo struct {
	db *sql.DB
}

func NewMySQLLoginSessionRepo(db *sql.DB) *MySQLLoginSessionRepo {
	return &MySQLLoginSessionRepo{db: db}
}

func staleCutoff(now time.Time) time.Time {
	return now.Add(-(domain.SessionTTL + domain.TouchInterval))
}

func (r *MySQLLoginSessionRepo) Register(ctx context.Context, userID int64, deviceLabel, ip string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	deviceUID := hex.EncodeToString(b)
	now := time.Now()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM login_sessions WHERE user_id = ? AND last_activity < ?`,
		userID, staleCutoff(now)); err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO login_sessions (session_id, user_id, device_label, ip_address, last_activity) VALUES (?, ?, ?, ?, ?)`,
		deviceUID, userID, deviceLabel, ip, now); err != nil {
		return "", err
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, session_id FROM login_sessions WHERE user_id = ? ORDER BY last_activity ASC`, userID)
	if err != nil {
		return "", err
	}
	type sessRow struct {
		id  int64
		uid string
	}
	var all []sessRow
	for rows.Next() {
		var sr sessRow
		if err := rows.Scan(&sr.id, &sr.uid); err != nil {
			rows.Close()
			return "", err
		}
		all = append(all, sr)
	}
	rows.Close()

	excess := len(all) - domain.MaxDevices
	if excess > 0 {
		var toRemove []any
		var ph []string
		for _, sr := range all {
			if len(toRemove) >= excess {
				break
			}
			if sr.uid == deviceUID {
				continue
			}
			toRemove = append(toRemove, sr.id)
			ph = append(ph, "?")
		}
		if len(toRemove) > 0 {
			if _, err := tx.ExecContext(ctx,
				fmt.Sprintf(`DELETE FROM login_sessions WHERE id IN (%s)`, strings.Join(ph, ",")),
				toRemove...); err != nil {
				return "", err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}
	return deviceUID, nil
}

func (r *MySQLLoginSessionRepo) ListForUser(ctx context.Context, userID int64) ([]domain.LoginSession, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, session_id, user_id, device_label, ip_address, created_at, last_activity
		 FROM login_sessions WHERE user_id = ? AND last_activity >= ? ORDER BY last_activity DESC`,
		userID, staleCutoff(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.LoginSession
	for rows.Next() {
		var s domain.LoginSession
		if err := rows.Scan(&s.ID, &s.SessionID, &s.UserID, &s.DeviceLabel, &s.IPAddress, &s.CreatedAt, &s.LastActivity); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// IsRevoked mirrors LoginSessionModel::isRevoked: returns true ONLY if the row is confirmed absent.
// Transient DB errors fail open to avoid mass forced logouts. Throttles last_activity updates to 60s.
func (r *MySQLLoginSessionRepo) IsRevoked(ctx context.Context, deviceUID string) bool {
	var lastAct time.Time
	err := r.db.QueryRowContext(ctx,
		`SELECT last_activity FROM login_sessions WHERE session_id = ? LIMIT 1`, deviceUID).Scan(&lastAct)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	if err != nil {
		slog.Error("login_sessions isRevoked check failed", "error", err)
		return false
	}

	now := time.Now()
	if now.Sub(lastAct) > domain.TouchInterval {
		_, _ = r.db.ExecContext(ctx, `UPDATE login_sessions SET last_activity = ? WHERE session_id = ?`, now, deviceUID)
	}
	return false
}

func (r *MySQLLoginSessionRepo) DeleteForUser(ctx context.Context, id, userID int64, currentDeviceUID string) (bool, error) {
	var sessUID string
	err := r.db.QueryRowContext(ctx,
		`SELECT session_id FROM login_sessions WHERE id = ? AND user_id = ? LIMIT 1`, id, userID).Scan(&sessUID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if sessUID == currentDeviceUID {
		return false, nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *MySQLLoginSessionRepo) DeleteByDeviceUID(ctx context.Context, deviceUID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE session_id = ?`, deviceUID)
	return err
}

func (r *MySQLLoginSessionRepo) DeleteAllForUser(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE user_id = ?`, userID)
	return err
}

func (r *MySQLLoginSessionRepo) DeleteOtherDevicesForUser(ctx context.Context, userID int64, currentDeviceUID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE user_id = ? AND session_id != ?`, userID, currentDeviceUID)
	return err
}

// ---------- LoginOTPRepository ----------

type MySQLLoginOTPRepo struct {
	db *sql.DB
}

func NewMySQLLoginOTPRepo(db *sql.DB) *MySQLLoginOTPRepo {
	return &MySQLLoginOTPRepo{db: db}
}

func (r *MySQLLoginOTPRepo) ReplaceForUser(ctx context.Context, otp *domain.LoginOTP) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM login_otps WHERE user_id = ?`, otp.UserID); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO login_otps (user_id, otp_hash, attempts, expired_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		otp.UserID, otp.OTPHash, otp.Attempts, otp.ExpiredAt, otp.CreatedAt)
	return err
}

func (r *MySQLLoginOTPRepo) FindActiveLatest(ctx context.Context, userID int64, now time.Time) (*domain.LoginOTP, error) {
	var o domain.LoginOTP
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, otp_hash, attempts, expired_at, created_at
		 FROM login_otps WHERE user_id = ? AND expired_at >= ? ORDER BY id DESC LIMIT 1`,
		userID, now).Scan(&o.ID, &o.UserID, &o.OTPHash, &o.Attempts, &o.ExpiredAt, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *MySQLLoginOTPRepo) IncrementAttempts(ctx context.Context, id int64, attempts int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE login_otps SET attempts = ? WHERE id = ?`, attempts, id)
	return err
}

func (r *MySQLLoginOTPRepo) DeleteByID(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_otps WHERE id = ?`, id)
	return err
}

func (r *MySQLLoginOTPRepo) DeleteByUserID(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_otps WHERE user_id = ?`, userID)
	return err
}

// ---------- PasswordResetRepository ----------

type MySQLPasswordResetRepo struct {
	db *sql.DB
}

func NewMySQLPasswordResetRepo(db *sql.DB) *MySQLPasswordResetRepo {
	return &MySQLPasswordResetRepo{db: db}
}

func (r *MySQLPasswordResetRepo) ReplaceForEmail(ctx context.Context, pr *domain.PasswordReset) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM password_resets WHERE email = ?`, pr.Email); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO password_resets (email, token, expired_at) VALUES (?, ?, ?)`,
		pr.Email, pr.TokenHash, pr.ExpiredAt)
	return err
}

func (r *MySQLPasswordResetRepo) FindValidByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*domain.PasswordReset, error) {
	var pr domain.PasswordReset
	err := r.db.QueryRowContext(ctx,
		`SELECT id, email, token, expired_at FROM password_resets WHERE token = ? AND expired_at >= ? LIMIT 1`,
		tokenHash, now).Scan(&pr.ID, &pr.Email, &pr.TokenHash, &pr.ExpiredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pr, nil
}

func (r *MySQLPasswordResetRepo) DeleteByID(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM password_resets WHERE id = ?`, id)
	return err
}

// ---------- TOTPRepository ----------

type MySQLTOTPRepo struct {
	db *sql.DB
}

func NewMySQLTOTPRepo(db *sql.DB) *MySQLTOTPRepo {
	return &MySQLTOTPRepo{db: db}
}

func (r *MySQLTOTPRepo) FindByUserID(ctx context.Context, userID int64) (*domain.UserTOTP, error) {
	var rec domain.UserTOTP
	var enabled int
	var verifiedAt sql.NullTime
	err := r.db.QueryRowContext(ctx,
		`SELECT user_id, secret, enabled, verified_at, updated_at FROM user_totp WHERE user_id = ? LIMIT 1`,
		userID).Scan(&rec.UserID, &rec.Secret, &enabled, &verifiedAt, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Enabled = enabled == 1
	if verifiedAt.Valid {
		t := verifiedAt.Time
		rec.VerifiedAt = &t
	}
	return &rec, nil
}

func (r *MySQLTOTPRepo) Upsert(ctx context.Context, rec *domain.UserTOTP) error {
	en := 0
	if rec.Enabled {
		en = 1
	}
	now := rec.UpdatedAt
	if now.IsZero() {
		now = time.Now()
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO user_totp (user_id, secret, enabled, verified_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE secret = VALUES(secret), enabled = VALUES(enabled), verified_at = VALUES(verified_at), updated_at = VALUES(updated_at)`,
		rec.UserID, rec.Secret, en, rec.VerifiedAt, now)
	return err
}

func (r *MySQLTOTPRepo) Enable(ctx context.Context, userID int64, verifiedAt time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE user_totp SET enabled = 1, verified_at = ?, updated_at = ? WHERE user_id = ?`,
		verifiedAt, verifiedAt, userID)
	return err
}

func (r *MySQLTOTPRepo) DeleteByUserID(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_totp WHERE user_id = ?`, userID)
	return err
}

// ---------- TOTPResetRepository ----------

type MySQLTOTPResetRepo struct {
	db *sql.DB
}

func NewMySQLTOTPResetRepo(db *sql.DB) *MySQLTOTPResetRepo {
	return &MySQLTOTPResetRepo{db: db}
}

func (r *MySQLTOTPResetRepo) ReplaceForUser(ctx context.Context, rec *domain.TOTPReset) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM totp_resets WHERE user_id = ?`, rec.UserID); err != nil {
		return err
	}
	now := rec.CreatedAt
	if now.IsZero() {
		now = time.Now()
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO totp_resets (user_id, email, token, expired_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		rec.UserID, rec.Email, rec.TokenHash, rec.ExpiredAt, now)
	return err
}

func (r *MySQLTOTPResetRepo) FindValidByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*domain.TOTPReset, error) {
	var rec domain.TOTPReset
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, email, token, expired_at, created_at
		 FROM totp_resets WHERE token = ? AND expired_at >= ? LIMIT 1`,
		tokenHash, now).Scan(&rec.ID, &rec.UserID, &rec.Email, &rec.TokenHash, &rec.ExpiredAt, &rec.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *MySQLTOTPResetRepo) DeleteByID(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM totp_resets WHERE id = ?`, id)
	return err
}

func (r *MySQLTOTPResetRepo) DeleteByUserID(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM totp_resets WHERE user_id = ?`, userID)
	return err
}
