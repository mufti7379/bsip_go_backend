package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	DefaultIssuer = "BSIP ETOS"
	PeriodSeconds = 30
	Digits        = 6
	DefaultSkew   = 1 // +/- 1 step (30s clock drift tolerance)
	encPrefix     = "enc:v1:"
)

var b32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret returns a random 160-bit Base32 secret (32 uppercase chars)
// compatible with both Google Authenticator and Microsoft Authenticator.
func GenerateSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return b32NoPad.EncodeToString(raw), nil
}

// FormatSecretGrouped formats a Base32 secret in 4-character groups for manual entry.
func FormatSecretGrouped(secret string) string {
	s := normalizeSecret(secret)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// BuildOTPAuthURI builds a standard otpauth:// URI for Google Authenticator & Microsoft Authenticator.
func BuildOTPAuthURI(issuer, accountName, secret string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = DefaultIssuer
	}
	accountName = strings.TrimSpace(accountName)
	label := url.PathEscape(issuer + ":" + accountName)
	q := url.Values{}
	q.Set("secret", normalizeSecret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateQRDataURI renders the otpauth URI locally into a PNG data URI (never leaks secret externally).
func GenerateQRDataURI(otpAuthURI string, size int) (string, error) {
	if size <= 0 {
		size = 240
	}
	pngBytes, err := qrcode.Encode(otpAuthURI, qrcode.Medium, size)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

// CodeAt computes the 6-digit RFC 6238 TOTP code for secret at timestamp t.
func CodeAt(secret string, t time.Time) (string, error) {
	return codeForCounter(secret, uint64(t.Unix()/PeriodSeconds))
}

// Verify checks code against secret at timestamp t within +/- skew steps.
// Returns (matchedStep, true) on success so callers can prevent replay of the same step.
func Verify(secret, code string, t time.Time, skew int) (int64, bool) {
	code = normalizeCode(code)
	if len(code) != Digits {
		return 0, false
	}
	if skew < 0 {
		skew = 0
	}
	baseStep := t.Unix() / PeriodSeconds
	for delta := -skew; delta <= skew; delta++ {
		step := baseStep + int64(delta)
		if step < 0 {
			continue
		}
		expected, err := codeForCounter(secret, uint64(step))
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func codeForCounter(secret string, counter uint64) (string, error) {
	key, err := b32NoPad.DecodeString(normalizeSecret(secret))
	if err != nil || len(key) == 0 {
		return "", errors.New("invalid base32 totp secret")
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)

	return fmt.Sprintf("%06d", binCode%1_000_000), nil
}

// EncryptSecret encrypts a Base32 TOTP secret at rest using AES-256-GCM keyed from appSecret.
// If appSecret is empty (e.g., unit tests without JWT_SECRET), returns the normalized plaintext secret.
func EncryptSecret(plainSecret, appSecret string) (string, error) {
	plainSecret = normalizeSecret(plainSecret)
	if strings.TrimSpace(appSecret) == "" {
		return plainSecret, nil
	}
	key := sha256.Sum256([]byte("bsip-totp-v1:" + appSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plainSecret), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(ct), nil
}

// DecryptSecret decrypts a stored TOTP secret (supports both encrypted "enc:v1:..." and legacy plaintext Base32).
func DecryptSecret(stored, appSecret string) (string, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", errors.New("empty totp secret")
	}
	if !strings.HasPrefix(stored, encPrefix) {
		return normalizeSecret(stored), nil
	}
	if strings.TrimSpace(appSecret) == "" {
		return "", errors.New("missing encryption key for totp secret")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte("bsip-totp-v1:" + appSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("corrupted totp ciphertext")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return normalizeSecret(string(pt)), nil
}

func normalizeSecret(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.TrimRight(s, "=")
	return s
}

func normalizeCode(code string) string {
	var b strings.Builder
	for _, r := range code {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
