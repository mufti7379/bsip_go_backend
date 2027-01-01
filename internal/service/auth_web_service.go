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
	"bsip-backend/internal/totp"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials    = errors.New("Email atau password salah!")
	ErrLockedOut             = errors.New("Akun dikunci")
	ErrOTPExpired            = errors.New("Kode OTP sudah kedaluwarsa. Silakan login ulang.")
	ErrOTPMaxAttempts        = errors.New("Kode OTP salah berkali-kali. Silakan login ulang.")
	ErrOTPInvalid            = errors.New("Kode OTP salah")
	ErrInvalidResetToken     = errors.New("Token tidak valid atau kadaluarsa")
	ErrInvalidAuthResetToken = errors.New("Token reset Authenticator tidak valid atau sudah kedaluwarsa")
)

type WebAuthService struct {
	cfg        *config.Config
	users      repository.UserRepository
	sessions   repository.LoginSessionRepository
	otps       repository.LoginOTPRepository
	resets     repository.PasswordResetRepository
	totps      repository.TOTPRepository
	totpResets repository.TOTPResetRepository
	cache      cache.Store
	mailer     mailer.Mailer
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

// WithTOTP enables Google Authenticator / Microsoft Authenticator (TOTP RFC 6238)
// for login 2FA and SMTP email recovery for lost phone / forgotten authenticator.
func (s *WebAuthService) WithTOTP(totps repository.TOTPRepository, totpResets repository.TOTPResetRepository) *WebAuthService {
	s.totps = totps
	s.totpResets = totpResets
	return s
}

func (s *WebAuthService) UsesTOTP() bool {
	return s.totps != nil
}

type LoginStep1Result struct {
	User        *domain.User
	OTPExpires  time.Time
	OTPLastSent time.Time
	OTPMode     string // "totp", "totp_setup", or "email_otp"
}

type TOTPSetupData struct {
	QRDataURI  string `json:"qr_data_uri"`
	ManualKey  string `json:"manual_key"`
	RawSecret  string `json:"-"`
	OTPAuthURI string `json:"otpauth_uri"`
	Issuer     string `json:"issuer"`
	Account    string `json:"account"`
}

// StartLogin verifies credentials, enforces brute-force lockout, and initiates 2FA:
// - When TOTP is enabled (production default): uses Google/Microsoft Authenticator (NO SMTP on login).
// - When TOTP repo is nil (legacy fallback): dispatches 6-digit email OTP.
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
	if s.totps != nil {
		rec, err := s.totps.FindByUserID(ctx, user.ID)
		if err != nil {
			return nil, "Gagal memeriksa konfigurasi Authenticator.", err
		}
		if rec != nil && rec.Enabled {
			return &LoginStep1Result{
				User:        user,
				OTPExpires:  now.Add(domain.TOTPChallengeTTL),
				OTPLastSent: now,
				OTPMode:     "totp",
			}, "", nil
		}
		// First login or post-recovery: ensure a pending unverified secret exists for QR pairing.
		if rec == nil || strings.TrimSpace(rec.Secret) == "" {
			if _, err := s.createPendingTOTPSecret(ctx, user.ID, now); err != nil {
				return nil, "Gagal menyiapkan Authenticator.", err
			}
		}
		return &LoginStep1Result{
			User:        user,
			OTPExpires:  now.Add(domain.TOTPSetupTTL),
			OTPLastSent: now,
			OTPMode:     "totp_setup",
		}, "", nil
	}

	if err := s.IssueOTP(ctx, user, now); err != nil {
		return nil, "Gagal memproses verifikasi OTP.", err
	}

	return &LoginStep1Result{
		User:        user,
		OTPExpires:  now.Add(domain.OTPTTL),
		OTPLastSent: now,
		OTPMode:     "email_otp",
	}, "", nil
}

func (s *WebAuthService) createPendingTOTPSecret(ctx context.Context, userID int64, now time.Time) (string, error) {
	plain, err := totp.GenerateSecret()
	if err != nil {
		return "", err
	}
	stored, err := totp.EncryptSecret(plain, s.totpEncryptionKey())
	if err != nil {
		return "", err
	}
	if err := s.totps.Upsert(ctx, &domain.UserTOTP{
		UserID:    userID,
		Secret:    stored,
		Enabled:   false,
		UpdatedAt: now,
	}); err != nil {
		return "", err
	}
	return plain, nil
}

func (s *WebAuthService) totpEncryptionKey() string {
	if s.cfg == nil {
		return ""
	}
	return s.cfg.JWTSecret
}

// PrepareTOTPSetup builds the QR code PNG data URI and formatted manual key for first-time pairing.
func (s *WebAuthService) PrepareTOTPSetup(ctx context.Context, user *domain.User) (*TOTPSetupData, error) {
	if s.totps == nil || user == nil {
		return nil, errors.New("totp not configured")
	}
	rec, err := s.totps.FindByUserID(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	var plain string
	if rec == nil || strings.TrimSpace(rec.Secret) == "" {
		plain, err = s.createPendingTOTPSecret(ctx, user.ID, time.Now())
		if err != nil {
			return nil, err
		}
	} else {
		plain, err = totp.DecryptSecret(rec.Secret, s.totpEncryptionKey())
		if err != nil {
			// If stored ciphertext cannot be decrypted (e.g. rotated JWT_SECRET) and not yet enabled, regenerate.
			if !rec.Enabled {
				plain, err = s.createPendingTOTPSecret(ctx, user.ID, time.Now())
				if err != nil {
					return nil, err
				}
			} else {
				return nil, err
			}
		}
	}
	uri := totp.BuildOTPAuthURI(totp.DefaultIssuer, user.Email, plain)
	qr, err := totp.GenerateQRDataURI(uri, 240)
	if err != nil {
		return nil, err
	}
	return &TOTPSetupData{
		QRDataURI:  qr,
		ManualKey:  totp.FormatSecretGrouped(plain),
		RawSecret:  plain,
		OTPAuthURI: uri,
		Issuer:     totp.DefaultIssuer,
		Account:    user.Email,
	}, nil
}

// GetUserTOTPStatus reports whether the user currently has an active Authenticator configured.
func (s *WebAuthService) GetUserTOTPStatus(ctx context.Context, userID int64) (*domain.UserTOTP, error) {
	if s.totps == nil {
		return nil, nil
	}
	return s.totps.FindByUserID(ctx, userID)
}

// VerifyTOTP validates a 6-digit Google/Microsoft Authenticator code, activates setup on first success,
// prevents code replay within the same 30s time-step, and registers the login session.
func (s *WebAuthService) VerifyTOTP(ctx context.Context, userID int64, code string, currentAttempts int, userAgent, ip string) (*VerifyOTPResult, string, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil || user == nil {
		return nil, "Sesi verifikasi telah berakhir. Silakan login ulang.", ErrOTPExpired
	}
	if s.totps == nil {
		return s.VerifyOTP(ctx, userID, code, userAgent, ip)
	}
	rec, err := s.totps.FindByUserID(ctx, userID)
	if err != nil || rec == nil || strings.TrimSpace(rec.Secret) == "" {
		return nil, "Konfigurasi Authenticator tidak ditemukan. Silakan login ulang.", ErrOTPExpired
	}
	plainSecret, err := totp.DecryptSecret(rec.Secret, s.totpEncryptionKey())
	if err != nil {
		return nil, "Konfigurasi Authenticator tidak valid. Gunakan fitur Lupa Authenticator untuk reset via email.", ErrOTPExpired
	}

	now := time.Now()
	matchedStep, ok := totp.Verify(plainSecret, code, now, totp.DefaultSkew)
	if ok {
		replayKey := fmt.Sprintf("totp_used:%d:%d", userID, matchedStep)
		if _, alreadyUsed, _ := s.cache.Get(ctx, replayKey); alreadyUsed {
			ok = false
		} else {
			_ = s.cache.Set(ctx, replayKey, "1", 90*time.Second)
		}
	}

	if !ok {
		newAttempts := currentAttempts + 1
		if newAttempts >= domain.OTPMaxAttempts {
			return nil, "Kode Authenticator salah berkali-kali. Silakan login ulang.", ErrOTPMaxAttempts
		}
		rem := domain.OTPMaxAttempts - newAttempts
		return &VerifyOTPResult{Remaining: rem},
			fmt.Sprintf("Kode Authenticator salah atau sudah digunakan. Pastikan jam HP otomatis & coba kode 6 digit terbaru. Sisa percobaan: %d", rem),
			ErrOTPInvalid
	}

	if !rec.Enabled {
		if err := s.totps.Enable(ctx, userID, now); err != nil {
			return nil, "Gagal mengaktifkan Authenticator. Silakan coba lagi.", err
		}
	}

	deviceUID, err := s.sessions.Register(ctx, user.ID, ParseDeviceLabel(userAgent), ip)
	if err != nil {
		return nil, "Login gagal karena gangguan server. Silakan coba lagi.", err
	}

	return &VerifyOTPResult{User: user, DeviceUID: deviceUID}, "", nil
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

// RequestAuthenticatorReset dispatches an SMTP email recovery link when a user lost their phone
// or cannot access Google/Microsoft Authenticator. Always succeeds externally to avoid enumeration.
func (s *WebAuthService) RequestAuthenticatorReset(ctx context.Context, email string) {
	if s.totpResets == nil {
		return
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return
	}

	cooldownKey := "totp_reset_cooldown_" + md5Hex(strings.ToLower(email))
	if _, ok, _ := s.cache.Get(ctx, cooldownKey); ok {
		return
	}
	_ = s.cache.Set(ctx, cooldownKey, strconv.FormatInt(time.Now().Unix(), 10), domain.ResetCooldown)

	user, err := s.users.FindByEmail(ctx, email)
	if err != nil || user == nil || user.IsActive != 1 {
		return
	}

	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		return
	}
	plainToken := hex.EncodeToString(tokBytes)
	tokenHash := sha256Hex(plainToken)
	now := time.Now()

	if err := s.totpResets.ReplaceForUser(ctx, &domain.TOTPReset{
		UserID:    user.ID,
		Email:     user.Email,
		TokenHash: tokenHash,
		ExpiredAt: now.Add(domain.TOTPResetTokenTTL),
		CreatedAt: now,
	}); err != nil {
		return
	}

	link := fmt.Sprintf("%s/reset_authenticator?token=%s", s.cfg.BaseURL, plainToken)
	body := fmt.Sprintf(
		"<p>Kami menerima permintaan <strong>reset Authenticator (HP hilang / lupa Google atau Microsoft Authenticator)</strong> untuk akun Anda.</p>"+
			"<p>Klik link berikut untuk mereset Authenticator dan mendaftarkan perangkat baru:</p>"+
			"<p><a href='%s'>%s</a></p>"+
			"<p><small>Link berlaku 30 menit. Setelah reset, seluruh perangkat yang sedang login akan otomatis di-logout demi keamanan. Abaikan email ini jika Anda tidak meminta reset.</small></p>",
		link, link,
	)
	_ = s.mailer.SendHTML(user.Email, "Reset Authenticator (HP Hilang)", body)
}

func (s *WebAuthService) ValidateAuthenticatorResetToken(ctx context.Context, plainToken string) (*domain.TOTPReset, error) {
	if s.totpResets == nil {
		return nil, ErrInvalidAuthResetToken
	}
	plainToken = strings.TrimSpace(plainToken)
	if plainToken == "" {
		return nil, ErrInvalidAuthResetToken
	}
	rec, err := s.totpResets.FindValidByTokenHash(ctx, sha256Hex(plainToken), time.Now())
	if err != nil || rec == nil {
		return nil, ErrInvalidAuthResetToken
	}
	return rec, nil
}

// ResetAuthenticator verifies the SMTP recovery token and the user's password, resets their TOTP secret,
// and revokes all active sessions (including any lost/stolen device).
func (s *WebAuthService) ResetAuthenticator(ctx context.Context, plainToken, password string) (string, error) {
	rec, err := s.ValidateAuthenticatorResetToken(ctx, plainToken)
	if err != nil {
		return ErrInvalidAuthResetToken.Error(), err
	}
	if strings.TrimSpace(password) == "" {
		return "Password wajib diisi untuk konfirmasi reset Authenticator.", errors.New("empty password")
	}
	user, err := s.users.FindByID(ctx, rec.UserID)
	if err != nil || user == nil || user.IsActive != 1 {
		return "Akun tidak ditemukan atau tidak aktif.", ErrInvalidAuthResetToken
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		return "Password tidak sesuai. Jika lupa password juga, silakan reset password terlebih dahulu.", ErrInvalidCredentials
	}

	if s.totps != nil {
		if err := s.totps.DeleteByUserID(ctx, user.ID); err != nil {
			return "Gagal mereset Authenticator.", err
		}
	}
	_ = s.totpResets.DeleteByID(ctx, rec.ID)
	_ = s.sessions.DeleteAllForUser(ctx, user.ID)

	emailHash := md5Hex(strings.ToLower(user.Email))
	_ = s.cache.Delete(ctx, "web_login_attempts_"+emailHash)
	_ = s.cache.Delete(ctx, "web_login_locked_"+emailHash)

	return "", nil
}

// ResetAuthenticatorForLoggedInUser lets an authenticated user unpair their current phone (e.g. changing phones)
// after confirming their password, so their next login pairs a new Google/Microsoft Authenticator.
func (s *WebAuthService) ResetAuthenticatorForLoggedInUser(ctx context.Context, userID int64, currentPassword string) (string, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil || user == nil {
		return "User tidak ditemukan.", errors.New("user not found")
	}
	if currentPassword == "" || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(currentPassword)) != nil {
		return "Password saat ini tidak sesuai.", ErrInvalidCredentials
	}
	if s.totps != nil {
		if err := s.totps.DeleteByUserID(ctx, user.ID); err != nil {
			return "Gagal mereset Authenticator.", err
		}
	}
	if s.totpResets != nil {
		_ = s.totpResets.DeleteByUserID(ctx, user.ID)
	}
	_ = s.sessions.DeleteAllForUser(ctx, user.ID)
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
