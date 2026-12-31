package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrMobileBadRequest   = errors.New("bad request")
	ErrMobileUnauthorized = errors.New("unauthorized")
	ErrMobileInactive     = errors.New("inactive")
	ErrMobileLocked       = errors.New("locked")
	ErrMobileNotFound     = errors.New("not found")
	ErrServerMisconfig    = errors.New("server misconfig")

	jamHHMMPattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	validDaysOrder = []string{"Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu", "Minggu"}
)

type MobileAuthService struct {
	cfg   *config.Config
	repo  repository.BSUAuthRepository
	cache cache.Store
}

func NewMobileAuthService(cfg *config.Config, repo repository.BSUAuthRepository, cacheStore cache.Store) *MobileAuthService {
	return &MobileAuthService{cfg: cfg, repo: repo, cache: cacheStore}
}

type MobileLoginResult struct {
	Token string
	User  domain.MobileUserPayload
}

func (s *MobileAuthService) Login(ctx context.Context, emailBSU, password string) (*MobileLoginResult, string, error) {
	emailBSU = strings.TrimSpace(emailBSU)
	if emailBSU == "" || password == "" {
		return nil, "Email BSU dan Password wajib diisi.", ErrMobileBadRequest
	}

	// Case-insensitive lockout key (normalized in Phase 1).
	emailHash := md5Hex(strings.ToLower(emailBSU))
	attemptKey := "api_login_attempts_" + emailHash
	lockKey := "api_login_locked_" + emailHash

	if rawLock, ok, _ := s.cache.Get(ctx, lockKey); ok {
		if lockedUntil, err := strconv.ParseInt(rawLock, 10, 64); err == nil && time.Now().Unix() < lockedUntil {
			rem := int(math.Ceil(float64(lockedUntil-time.Now().Unix()) / 60.0))
			return nil, fmt.Sprintf("Terlalu banyak percobaan. Coba lagi dalam %d menit.", rem), ErrMobileLocked
		}
	}

	user, err := s.repo.FindByEmail(ctx, emailBSU)
	if err != nil {
		return nil, "Terjadi kesalahan internal.", err
	}
	if user == nil || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		s.recordFailedMobileLogin(ctx, attemptKey, lockKey)
		return nil, "Email BSU atau Password Anda Salah", ErrMobileUnauthorized
	}

	// Check is_active AFTER password verification to prevent account enumeration.
	if user.IsActive == 0 {
		return nil, "Akun BSU dinonaktifkan", ErrMobileInactive
	}

	_ = s.cache.Delete(ctx, attemptKey)
	_ = s.cache.Delete(ctx, lockKey)

	if s.cfg.JWTSecret == "" {
		return nil, "Konfigurasi server tidak lengkap.", ErrServerMisconfig
	}

	totalKg, _ := s.repo.SumPenimbanganByBSU(ctx, user.ID)
	payloadUser := domain.MobileUserPayload{
		ID:           user.ID,
		NamaBSU:      user.NamaBSU,
		SK:           user.SK,
		TPenimbangan: totalKg,
		Nama:         user.NamaPIC,
		Email:        user.EmailBSU,
		Alamat:       user.Alamat,
		Latitude:     parseOptionalFloat(user.Latitude),
		Longitude:    parseOptionalFloat(user.Longitude),
	}

	now := time.Now()
	claims := jwt.MapClaims{
		"iss":  "etos",
		"aud":  "Mobile-App",
		"iat":  now.Unix(),
		"nbf":  now.Unix(),
		"exp":  now.Add(domain.MobileJWTTTL).Unix(),
		"data": payloadUser,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		return nil, "Gagal membuat token.", err
	}

	if err := s.repo.UpdateLoginSession(ctx, user.ID, signed, now); err != nil {
		return nil, "Gagal menyimpan sesi login.", err
	}

	return &MobileLoginResult{Token: signed, User: payloadUser}, "", nil
}

func (s *MobileAuthService) GetProfile(ctx context.Context, bsuID int64) (*domain.MobileUserPayload, error) {
	user, err := s.repo.FindByID(ctx, bsuID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrMobileNotFound
	}
	totalKg, _ := s.repo.SumPenimbanganByBSU(ctx, bsuID)
	nasabah := user.JumlahNasabah
	hari := user.HariBuka
	jb := formatClockHHMM(user.JamBuka)
	jt := formatClockHHMM(user.JamTutup)

	return &domain.MobileUserPayload{
		ID:           user.ID,
		NamaBSU:      user.NamaBSU,
		SK:           user.SK,
		TPenimbangan: totalKg,
		Nama:         user.NamaPIC,
		Email:        user.EmailBSU,
		Alamat:       user.Alamat,
		Nasabah:      &nasabah,
		Latitude:     parseOptionalFloat(user.Latitude),
		Longitude:    parseOptionalFloat(user.Longitude),
		HariBuka:     &hari,
		JamBuka:      &jb,
		JamTutup:     &jt,
	}, nil
}

type UpdateMobileProfileInput struct {
	NamaPIC   string
	Email     string
	Alamat    string
	Nasabah   *int
	Latitude  *float64
	Longitude *float64
	HariBuka  []string
	JamBuka   string
	JamTutup  string
}

func (s *MobileAuthService) UpdateProfile(ctx context.Context, bsuID int64, in UpdateMobileProfileInput) (*domain.MobileUserPayload, string, error) {
	namaPIC := strings.TrimSpace(in.NamaPIC)
	email := strings.TrimSpace(in.Email)
	alamat := strings.TrimSpace(in.Alamat)
	jamBuka := strings.TrimSpace(in.JamBuka)
	jamTutup := strings.TrimSpace(in.JamTutup)

	if namaPIC == "" || email == "" || alamat == "" || in.Nasabah == nil || *in.Nasabah < 0 {
		return nil, "Nama PIC, email, alamat, dan jumlah nasabah wajib diisi dengan benar.", ErrMobileBadRequest
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return nil, "Format email tidak valid.", ErrMobileBadRequest
	}
	if (jamBuka != "" && !jamHHMMPattern.MatchString(jamBuka)) || (jamTutup != "" && !jamHHMMPattern.MatchString(jamTutup)) {
		return nil, "Format jam buka/tutup tidak valid (HH:MM).", ErrMobileBadRequest
	}

	existing, err := s.repo.FindByID(ctx, bsuID)
	if err != nil {
		return nil, "Terjadi kesalahan internal.", err
	}
	if existing == nil {
		return nil, "User tidak ditemukan", ErrMobileNotFound
	}

	dupe, err := s.repo.ExistsEmailOtherThan(ctx, email, bsuID)
	if err != nil {
		return nil, "Terjadi kesalahan internal.", err
	}
	if dupe {
		return nil, "Email sudah dipakai akun BSU lain.", ErrMobileBadRequest
	}

	// Whitelist hari_buka in canonical Indonesian order.
	daySet := make(map[string]struct{}, len(in.HariBuka))
	for _, d := range in.HariBuka {
		daySet[strings.TrimSpace(d)] = struct{}{}
	}
	var filteredDays []string
	for _, validDay := range validDaysOrder {
		if _, ok := daySet[validDay]; ok {
			filteredDays = append(filteredDays, validDay)
		}
	}

	// Strict MySQL safety: m_bsu.latitude, longitude, jam_buka, jam_tutup are NOT NULL.
	// Preserve existing values (or safe non-null defaults) when omitted.
	latStr := existing.Latitude
	if in.Latitude != nil {
		latStr = strconv.FormatFloat(*in.Latitude, 'f', -1, 64)
	}
	lngStr := existing.Longitude
	if in.Longitude != nil {
		lngStr = strconv.FormatFloat(*in.Longitude, 'f', -1, 64)
	}

	jbDB := existing.JamBuka
	if jbDB == "" {
		jbDB = "00:00:00"
	}
	if jamBuka != "" {
		jbDB = jamBuka + ":00"
	}
	jtDB := existing.JamTutup
	if jtDB == "" {
		jtDB = "00:00:00"
	}
	if jamTutup != "" {
		jtDB = jamTutup + ":00"
	}

	existing.NamaPIC = namaPIC
	existing.EmailBSU = email
	existing.Alamat = alamat
	existing.JumlahNasabah = *in.Nasabah
	existing.Latitude = latStr
	existing.Longitude = lngStr
	existing.HariBuka = strings.Join(filteredDays, ",")
	existing.JamBuka = jbDB
	existing.JamTutup = jtDB

	if err := s.repo.UpdateProfile(ctx, existing); err != nil {
		return nil, "Gagal memperbarui profil.", err
	}

	profile, err := s.GetProfile(ctx, bsuID)
	if err != nil {
		return nil, "Gagal memuat profil terbaru.", err
	}
	return profile, "", nil
}

func (s *MobileAuthService) ChangePassword(ctx context.Context, bsuID int64, passwordLama, passwordBaru string) (string, error) {
	if passwordLama == "" || passwordBaru == "" {
		return "Password lama dan password baru wajib diisi.", ErrMobileBadRequest
	}
	if len(passwordBaru) < 8 {
		return "Password baru minimal 8 karakter.", ErrMobileBadRequest
	}

	user, err := s.repo.FindByID(ctx, bsuID)
	if err != nil {
		return "Terjadi kesalahan internal.", err
	}
	if user == nil {
		return "User tidak ditemukan", ErrMobileNotFound
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(passwordLama)) != nil {
		return "Password lama tidak sesuai.", ErrMobileBadRequest
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(passwordBaru), bcrypt.DefaultCost)
	if err != nil {
		return "Gagal memproses password baru.", err
	}
	if err := s.repo.UpdatePassword(ctx, bsuID, string(hash)); err != nil {
		return "Gagal mengubah password.", err
	}
	return "", nil
}

func (s *MobileAuthService) Heartbeat(ctx context.Context, bsuID int64) (time.Time, float64, error) {
	now := time.Now()
	if err := s.repo.UpdateLastPing(ctx, bsuID, now); err != nil {
		return now, 0, err
	}
	totalKg, err := s.repo.SumPenimbanganByBSU(ctx, bsuID)
	if err != nil {
		return now, 0, err
	}
	return now, totalKg, nil
}

func (s *MobileAuthService) Logout(ctx context.Context, bsuID int64) error {
	return s.repo.ClearLoginSession(ctx, bsuID)
}

func (s *MobileAuthService) recordFailedMobileLogin(ctx context.Context, attemptKey, lockKey string) {
	attempts := 0
	if raw, ok, _ := s.cache.Get(ctx, attemptKey); ok {
		attempts, _ = strconv.Atoi(raw)
	}
	attempts++
	if attempts >= domain.MaxLoginAttempts {
		until := time.Now().Add(domain.LoginLockoutDuration).Unix()
		_ = s.cache.Set(ctx, lockKey, strconv.FormatInt(until, 10), domain.LoginLockoutDuration)
		_ = s.cache.Delete(ctx, attemptKey)
		return
	}
	_ = s.cache.Set(ctx, attemptKey, strconv.Itoa(attempts), domain.LoginLockoutDuration)
}

func parseOptionalFloat(raw string) *float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil
	}
	return &v
}

func formatClockHHMM(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 5 {
		return raw[:5]
	}
	return raw
}
