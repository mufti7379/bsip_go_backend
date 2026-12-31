package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings loaded from environment variables.
// Variable names preserve compatibility with the existing CI4 production .env.
type Config struct {
	Env        string
	Port       string
	BaseURL    string
	Location   *time.Location
	CookieSec  bool

	// MySQL
	DBHost   string
	DBPort   string
	DBName   string
	DBUser   string
	DBPass   string
	DBSSLCA  string

	// Redis Cache
	RedisHost string
	RedisPort string
	RedisPass string
	RedisDB   int

	// Auth & Public API Security
	JWTSecret           string
	PublicAPIAllowedIPs []string
	PublicAPIKey        string
	CORSAllowedOrigins  []string
	TrustedProxies      []string
	MetricsToken        string

	// Hybrid Object Storage (S3 / Cloudflare R2)
	OSCEndpoint     string
	OSCRegion       string
	OSCBucket       string
	OSCAccessKey    string
	OSCSecretKey    string
	OSCSignedURLTTL time.Duration
	PublicAssetsDir string
	PublicUploadsDir string
	WritableDir      string

	// SMTP Mailer
	SMTPHost      string
	SMTPPort      string
	SMTPUser      string
	SMTPPass      string
	SMTPCrypto    string
	EmailFrom     string
	EmailFromName string
}

// LoadLocationWIB returns Asia/Jakarta, falling back to fixed UTC+7 if tzdata is absent.
func LoadLocationWIB() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*3600)
	}
	return loc
}

func Load() *Config {
	loc := LoadLocationWIB()
	time.Local = loc

	redisDB, _ := strconv.Atoi(firstEnv("REDIS_DATABASE", "0"))
	signedTTL, err := strconv.Atoi(firstEnv("OCI_OS_SIGNED_URL_TTL", "300"))
	if err != nil || signedTTL <= 0 {
		signedTTL = 300
	}

	cookieSecure := true
	if raw := firstEnv("COOKIE_SECURE", "cookie.secure"); raw != "" {
		cookieSecure = strings.EqualFold(raw, "true") || raw == "1"
	}

	allowedIPs := splitCSV(os.Getenv("PUBLIC_API_ALLOWED_IPS"))
	corsOrigins := splitCSV(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if len(corsOrigins) == 0 {
		corsOrigins = []string{
			"https://bsi-patriot.id",
			"https://www.bsi-patriot.id",
		}
	}

	return &Config{
		Env:        firstEnvDefault("ETOS_ENV", "CI_ENVIRONMENT", "development"),
		Port:       firstEnvDefault("PORT", "APP_PORT", "8080"),
		BaseURL:    strings.TrimRight(firstEnvDefault("APP_BASE_URL", "app.baseURL", "http://localhost:8080"), "/"),
		Location:   loc,
		CookieSec:  cookieSecure,

		DBHost:  firstEnvDefault("DB_HOST", "database.default.hostname", "127.0.0.1"),
		DBPort:  firstEnvDefault("DB_PORT", "database.default.port", "3306"),
		DBName:  firstEnvDefault("DB_NAME", "database.default.database", "bsip_login"),
		DBUser:  firstEnvDefault("DB_USER", "database.default.username", "root"),
		DBPass:  firstEnvDefault("DB_PASS", "database.default.password", ""),
		DBSSLCA: firstEnv("DB_SSL_CA", "database.default.sslCa"),

		RedisHost: os.Getenv("REDIS_HOST"),
		RedisPort: firstEnvDefault("REDIS_PORT", "", "6379"),
		RedisPass: os.Getenv("REDIS_PASSWORD"),
		RedisDB:   redisDB,

		JWTSecret:           os.Getenv("JWT_SECRET"),
		PublicAPIAllowedIPs: allowedIPs,
		PublicAPIKey:        strings.TrimSpace(os.Getenv("PUBLIC_API_KEY")),
		CORSAllowedOrigins:  corsOrigins,
		TrustedProxies:      splitCSV(os.Getenv("TRUSTED_PROXIES")),
		MetricsToken:        strings.TrimSpace(os.Getenv("METRICS_TOKEN")),

		OSCEndpoint:      strings.TrimSpace(os.Getenv("OCI_OS_ENDPOINT")),
		OSCRegion:        firstEnvDefault("OCI_OS_REGION", "", "auto"),
		OSCBucket:        strings.TrimSpace(os.Getenv("OCI_OS_BUCKET")),
		OSCAccessKey:     strings.TrimSpace(os.Getenv("OCI_OS_ACCESS_KEY")),
		OSCSecretKey:     strings.TrimSpace(os.Getenv("OCI_OS_SECRET_KEY")),
		OSCSignedURLTTL:  time.Duration(signedTTL) * time.Second,
		PublicAssetsDir:  firstEnvDefault("PUBLIC_ASSETS_DIR", "", "public/assets"),
		PublicUploadsDir: firstEnvDefault("PUBLIC_UPLOADS_DIR", "", "public/uploads"),
		WritableDir:      firstEnvDefault("WRITABLE_DIR", "", "writable"),

		SMTPHost:      strings.TrimSpace(firstEnv("SMTP_HOST", "email.SMTPHost")),
		SMTPPort:      strings.TrimSpace(firstEnvDefault("SMTP_PORT", "email.SMTPPort", "587")),
		SMTPUser:      strings.TrimSpace(firstEnv("SMTP_USER", "email.SMTPUser")),
		SMTPPass:      firstEnv("SMTP_PASS", "email.SMTPPass"),
		SMTPCrypto:    strings.ToLower(strings.TrimSpace(firstEnvDefault("SMTP_CRYPTO", "email.SMTPCrypto", "tls"))),
		EmailFrom:     strings.TrimSpace(firstEnvDefault("EMAIL_FROM_ADDRESS", "email.fromEmail", "")),
		EmailFromName: strings.TrimSpace(firstEnvDefault("EMAIL_FROM_NAME", "email.fromName", "BSIP ETOS")),
	}
}

func (c *Config) IsObjectStorageConfigured() bool {
	return c.OSCEndpoint != "" && c.OSCBucket != ""
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func firstEnvDefault(k1, k2, fallback string) string {
	if v := firstEnv(k1, k2); v != "" {
		return v
	}
	return fallback
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
