package service

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/repository"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("Email atau password salah!")
	ErrLockedOut          = errors.New("Akun dikunci")
	ErrOTPExpired         = errors.New("Kode OTP sudah kedaluwarsa. Silakan login ulang.")
	ErrOTPMaxAttempts     = errors.New("Kode OTP salah berkali-kali. Silakan login ulang.")
	ErrOTPInvalid         = errors.New("Kode OTP salah")
	ErrInvalidResetToken  = errors.New("Token tidak valid atau kadaluarsa")
)

type WebAuthService struct {
	cfg       *config.Config
	users     repository.UserRepository
	sessions  repository.LoginSessionRepository
	otps      repository.LoginOTPRepository
	resets    repository.PasswordResetRepository
	cache     cache.Store
	mailer    mailer.Mailer
}

func NewWebAuthService(
	cfg *config.Config,
	users repository.UserRepository,
	sessions repository.LoginSessionRepository,
	otps repository.LoginOTPRepository,
	resets repository.PasswordResetRepository,
	cacheStore cache.Store,
	m mailer.Mailer,
) *WebAuthService {
	return &WebAuthService{
		cfg:      cfg,
		users:    users,
		sessions: sessions,
		otps:     otps,
		resets:   resets,
		cache:    cacheStore,
		mailer:   m,
	}
}

type LoginStep1Result struct {
	User        *domain.User
	OTPExpires  time.Time
	OTPLastSent time.Time
}

// StartLogin verifies credentials, enforces brute-force lockout, and dispatches a 6-digit email OTP
// for all roles (1..4) matching CI4 Auth::OTP_ROLES.
func (s *WebAuthService) StartLogin(ctx context.Context, email, password string) (*LoginStep1Result, string, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return nil, "Email dan password wajib diisi.", ErrInvalidCredentials
	}
	if _, err := mail.ParseAddress(email); err != nil || len(email) > 255 {
		return nil, "Format email tidak valid.", ErrInvalidCredentials
	}

	emailHash := md5Hex(strings.ToLower(email))
	attemptKey := "web_login_attempts_" + emailHash
	lockKey := "web_login_locked_" + emailHash

	if rawLock, ok, _ := s.cache.Get(ctx, lockKey); ok {
		if lockedUntil, err := strconv.ParseInt(rawLock, 10, 64); err == nil && time.Now().Unix() < lockedUntil {
			rem := int(math.Ceil(float64(lockedUntil-time.Now().Unix()) / 60.0))
			return nil, fmt.Sprintf("Terlalu banyak percobaan. Coba lagi dalam %d menit.", rem), ErrLockedOut
		}
	}

	user, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		return nil, "Gangguan server. Silakan coba lagi.", err
	}
	if user == nil || user.IsActive != 1 || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		msg := s.recordFailedLogin(ctx, attemptKey, lockKey)
		return nil, msg, ErrInvalidCredentials
	}

	_ = s.cache.Delete(ctx, attemptKey)
	_ = s.cache.Delete(ctx, lockKey)

	now := time.Now()
	if err := s.IssueOTP(ctx, user, now); err != nil {
		return nil, "Gagal memproses verifikasi OTP.", err
	}

	return &LoginStep1Result{
		User:        user,
		OTPExpires:  now.Add(domain.OTPTTL),
		OTPLastSent: now,
	}, "", nil
}

func (s *WebAuthService) IssueOTP(ctx context.Context, user *domain.User, now time.Time) error {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := s.otps.ReplaceForUser(ctx, &domain.LoginOTP{
		UserID:    user.ID,
		OTPHash:   string(hashBytes),
		Attempts:  0,
		ExpiredAt: now.Add(domain.OTPTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}

	body := fmt.Sprintf(
		"<p>Kode verifikasi login Anda:</p><p style='font-size:28px;font-weight:700;letter-spacing:6px;'>%s</p><p><small>Berlaku %d menit. Jangan bagikan kode ini ke siapa pun.</small></p>",
		code, int(domain.OTPTTL.Minutes()),
	)
	_ = s.mailer.SendHTML(user.Email, "Kode Verifikasi Login", body)
	return nil
}

type VerifyOTPResult struct {
	User      *domain.User
	DeviceUID string
	Remaining int
}

func (s *WebAuthService) VerifyOTP(ctx context.Context, userID int64, code, userAgent, ip string) (*VerifyOTPResult, string, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil || user == nil {
		return nil, "Sesi verifikasi OTP telah berakhir. Silakan login ulang.", ErrOTPExpired
	}

	otpRow, err := s.otps.FindActiveLatest(ctx, userID, time.Now())
	if err != nil {
		return nil, "Gangguan server.", err
	}
	if otpRow == nil {
		return nil, ErrOTPExpired.Error(), ErrOTPExpired
	}

	if bcrypt.CompareHashAndPassword([]byte(otpRow.OTPHash), []byte(strings.TrimSpace(code))) != nil {
		newAttempts := otpRow.Attempts + 1
		if newAttempts >= domain.OTPMaxAttempts {
			_ = s.otps.DeleteByID(ctx, otpRow.ID)
			return nil, ErrOTPMaxAttempts.Error(), ErrOTPMaxAttempts
		}
		_ = s.otps.IncrementAttempts(ctx, otpRow.ID, newAttempts)
		rem := domain.OTPMaxAttempts - newAttempts
		return &VerifyOTPResult{Remaining: rem},
			fmt.Sprintf("Kode OTP salah. Sisa percobaan: %d", rem),
			ErrOTPInvalid
	}

	_ = s.otps.DeleteByUserID(ctx, userID)

	deviceUID, err := s.sessions.Register(ctx, user.ID, ParseDeviceLabel(userAgent), ip)
	if err != nil {
		return nil, "Login gagal karena gangguan server. Silakan coba lagi.", err
	}

	return &VerifyOTPResult{User: user, DeviceUID: deviceUID}, "", nil
}

// RequestPasswordReset always succeeds externally to avoid email enumeration.
func (s *WebAuthService) RequestPasswordReset(ctx context.Context, email string) {
	email = strings.TrimSpace(email)
	if email == "" {
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return
	}

	cooldownKey := "pw_reset_cooldown_" + md5Hex(strings.ToLower(email))
	if _, ok, _ := s.cache.Get(ctx, cooldownKey); ok {
		return
	}
	_ = s.cache.Set(ctx, cooldownKey, strconv.FormatInt(time.Now().Unix(), 10), domain.ResetCooldown)

	user, err := s.users.FindByEmail(ctx, email)
	if err != nil || user == nil {
		return
	}

	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		return
	}
	plainToken := hex.EncodeToString(tokBytes)
	tokenHash := sha256Hex(plainToken)

	if err := s.resets.ReplaceForEmail(ctx, &domain.PasswordReset{
		Email:     email,
		TokenHash: tokenHash,
		ExpiredAt: time.Now().Add(domain.ResetTokenTTL),
	}); err != nil {
		return
	}

	link := fmt.Sprintf("%s/reset_password?token=%s", s.cfg.BaseURL, plainToken)
	body := fmt.Sprintf(
		"<p>Kami menerima permintaan reset password.</p><p>Klik link berikut:</p><a href='%s'>%s</a><p><small>Berlaku 30 menit</small></p>",
		link, link,
	)
	_ = s.mailer.SendHTML(email, "Reset Password", body)
}

func (s *WebAuthService) ValidateResetToken(ctx context.Context, plainToken string) (*domain.PasswordReset, error) {
	plainToken = strings.TrimSpace(plainToken)
	if plainToken == "" {
		return nil, ErrInvalidResetToken
	}
	pr, err := s.resets.FindValidByTokenHash(ctx, sha256Hex(plainToken), time.Now())
	if err != nil || pr == nil {
		return nil, ErrInvalidResetToken
	}
	return pr, nil
}

func (s *WebAuthService) ResetPassword(ctx context.Context, plainToken, newPassword, confirm string) (string, error) {
	pr, err := s.ValidateResetToken(ctx, plainToken)
	if err != nil {
		return "Token tidak valid atau kadaluarsa", err
	}
	if newPassword != confirm {
		return "Password tidak cocok", errors.New("password mismatch")
	}
	if len(newPassword) < 8 {
		return "Password minimal 8 karakter", errors.New("password too short")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "Gagal mengubah password.", err
	}

	user, _ := s.users.FindByEmail(ctx, pr.Email)
	if err := s.users.UpdatePasswordByEmail(ctx, pr.Email, string(hash)); err != nil {
		return "Gagal mengubah password.", err
	}
	_ = s.resets.DeleteByID(ctx, pr.ID)

	if user != nil {
		_ = s.sessions.DeleteAllForUser(ctx, user.ID)
	}

	emailHash := md5Hex(strings.ToLower(pr.Email))
	_ = s.cache.Delete(ctx, "web_login_attempts_"+emailHash)
	_ = s.cache.Delete(ctx, "web_login_locked_"+emailHash)

	return "", nil
}

func (s *WebAuthService) recordFailedLogin(ctx context.Context, attemptKey, lockKey string) string {
	attempts := 0
	if raw, ok, _ := s.cache.Get(ctx, attemptKey); ok {
		attempts, _ = strconv.Atoi(raw)
	}
	attempts++

	if attempts >= domain.MaxLoginAttempts {
		until := time.Now().Add(domain.LoginLockoutDuration).Unix()
		_ = s.cache.Set(ctx, lockKey, strconv.FormatInt(until, 10), domain.LoginLockoutDuration)
		_ = s.cache.Delete(ctx, attemptKey)
		return fmt.Sprintf("Akun dikunci. Coba lagi dalam %d menit.", int(domain.LoginLockoutDuration.Minutes()))
	}

	_ = s.cache.Set(ctx, attemptKey, strconv.Itoa(attempts), domain.LoginLockoutDuration)
	return fmt.Sprintf("Email atau password salah! Sisa percobaan: %d", domain.MaxLoginAttempts-attempts)
}

func MaskEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	local := []rune(parts[0])
	visible := string(local)
	if len(local) > 2 {
		visible = string(local[:2])
	}
	stars := len(local) - 2
	if stars < 3 {
		stars = 3
	}
	return visible + strings.Repeat("*", stars) + "@" + parts[1]
}

func ParseDeviceLabel(ua string) string {
	u := strings.ToLower(ua)
	browser := "Browser"
	switch {
	case strings.Contains(u, "edg"):
		browser = "Edge"
	case strings.Contains(u, "chrome") && !strings.Contains(u, "edg"):
		browser = "Chrome"
	case strings.Contains(u, "firefox"):
		browser = "Firefox"
	case strings.Contains(u, "safari") && !strings.Contains(u, "chrome"):
		browser = "Safari"
	}

	osName := "Unknown OS"
	switch {
	case strings.Contains(u, "windows"):
		osName = "Windows"
	case strings.Contains(u, "android"):
		osName = "Android"
	case strings.Contains(u, "iphone") || strings.Contains(u, "ipad"):
		osName = "iOS"
	case strings.Contains(u, "mac os") || strings.Contains(u, "macintosh"):
		osName = "macOS"
	case strings.Contains(u, "linux"):
		osName = "Linux"
	}

	label := browser + " di " + osName
	if len(label) > 150 {
		return label[:150]
	}
	return label
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
