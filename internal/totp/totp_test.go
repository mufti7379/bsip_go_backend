package totp

import (
	"strings"
	"testing"
	"time"
)

func TestRFC6238AndQRAndCrypto(t *testing.T) {
	// RFC 6238 Appendix B test vector (SHA-1, secret = "12345678901234567890" -> Base32: GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ)
	rfcSecret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	// At T = 59s, RFC 6238 8-digit value is 94287082 -> last 6 digits = 287082
	code, err := CodeAt(rfcSecret, time.Unix(59, 0))
	if err != nil || code != "287082" {
		t.Fatalf("expected RFC 6238 6-digit code 287082 at t=59, got %q (err=%v)", code, err)
	}
	if step, ok := Verify(rfcSecret, "287 082", time.Unix(60, 0), DefaultSkew); !ok || step != 1 {
		t.Fatalf("expected Verify with skew=1 at t=60 to match step 1, got step=%d ok=%v", step, ok)
	}
	if _, ok := Verify(rfcSecret, "000000", time.Unix(59, 0), DefaultSkew); ok {
		t.Fatal("expected invalid code to fail verification")
	}

	sec, err := GenerateSecret()
	if err != nil || len(sec) != 32 {
		t.Fatalf("GenerateSecret failed: %q err=%v", sec, err)
	}
	uri := BuildOTPAuthURI(DefaultIssuer, "admin@bsip.id", sec)
	if !strings.HasPrefix(uri, "otpauth://totp/BSIP%20ETOS:admin@bsip.id?") || !strings.Contains(uri, "secret="+sec) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}
	qr, err := GenerateQRDataURI(uri, 220)
	if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Fatalf("GenerateQRDataURI failed: err=%v prefix=%q", err, qr[:min(len(qr), 30)])
	}

	enc, err := EncryptSecret(sec, "super-secret-jwt-key")
	if err != nil || !strings.HasPrefix(enc, "enc:v1:") || enc == sec {
		t.Fatalf("EncryptSecret failed: %q err=%v", enc, err)
	}
	dec, err := DecryptSecret(enc, "super-secret-jwt-key")
	if err != nil || dec != sec {
		t.Fatalf("DecryptSecret failed: got %q want %q err=%v", dec, sec, err)
	}
}
