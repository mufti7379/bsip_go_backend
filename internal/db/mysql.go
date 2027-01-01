package db

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"fmt"
	"os"
	"time"

	"bsip-backend/internal/config"

	"github.com/go-sql-driver/mysql"
)

// OpenMySQL opens a pooled MySQL connection configured for Asia/Jakarta (WIB)
// and optional TLS CA verification (e.g. OVHcloud Managed MySQL).
func OpenMySQL(cfg *config.Config) (*sql.DB, error) {
	mysqlCfg := mysql.NewConfig()
	mysqlCfg.User = cfg.DBUser
	mysqlCfg.Passwd = cfg.DBPass
	mysqlCfg.Net = "tcp"
	mysqlCfg.Addr = fmt.Sprintf("%s:%s", cfg.DBHost, cfg.DBPort)
	mysqlCfg.DBName = cfg.DBName
	mysqlCfg.ParseTime = true
	mysqlCfg.Loc = cfg.Location
	mysqlCfg.Params = map[string]string{
		"charset":   "utf8mb4",
		"collation": "utf8mb4_general_ci",
	}

	if cfg.DBSSLCA != "" {
		pemBytes, err := os.ReadFile(cfg.DBSSLCA)
		if err != nil {
			return nil, fmt.Errorf("read mysql ssl ca: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("invalid mysql ssl ca PEM: %s", cfg.DBSSLCA)
		}
		if err := mysql.RegisterTLSConfig("bsip-custom", &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return nil, fmt.Errorf("register mysql tls: %w", err)
		}
		mysqlCfg.TLSConfig = "bsip-custom"
	}

	conn, err := sql.Open("mysql", mysqlCfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("sql open mysql: %w", err)
	}

	conn.SetMaxOpenConns(25)
	conn.SetMaxIdleConns(10)
	conn.SetConnMaxLifetime(5 * time.Minute)
	conn.SetConnMaxIdleTime(2 * time.Minute)

	return conn, nil
}

// EnsureAuthSchema idempotently ensures TOTP Authenticator & recovery tables exist
// without altering the existing CI4 user table.
func EnsureAuthSchema(ctx context.Context, conn *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS user_totp (
			user_id BIGINT NOT NULL PRIMARY KEY,
			secret VARCHAR(255) NOT NULL,
			enabled TINYINT(1) NOT NULL DEFAULT 0,
			verified_at DATETIME NULL,
			updated_at DATETIME NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS totp_resets (
			id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
			user_id BIGINT NOT NULL,
			email VARCHAR(255) NOT NULL,
			token VARCHAR(64) NOT NULL,
			expired_at DATETIME NOT NULL,
			created_at DATETIME NOT NULL,
			KEY idx_totp_resets_user (user_id),
			UNIQUE KEY uk_totp_resets_token (token)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}
	for _, q := range stmts {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("ensure auth schema: %w", err)
		}
	}
	return nil
}

// EnsureAuditSchema idempotently ensures the audit_logs table exists for
// tracking data changes (Super Admin exclusive viewer).
func EnsureAuditSchema(ctx context.Context, conn *sql.DB) error {
	const q = `CREATE TABLE IF NOT EXISTS audit_logs (
		id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
		created_at DATETIME NOT NULL,
		actor_type VARCHAR(16) NOT NULL DEFAULT 'web',
		user_id BIGINT NOT NULL DEFAULT 0,
		role_id INT NOT NULL DEFAULT 0,
		user_name VARCHAR(150) NOT NULL DEFAULT '',
		user_email VARCHAR(191) NOT NULL DEFAULT '',
		module VARCHAR(64) NOT NULL DEFAULT '',
		action VARCHAR(64) NOT NULL DEFAULT '',
		entity_id VARCHAR(64) NOT NULL DEFAULT '',
		summary VARCHAR(255) NOT NULL DEFAULT '',
		method VARCHAR(10) NOT NULL DEFAULT '',
		path VARCHAR(255) NOT NULL DEFAULT '',
		status_code INT NOT NULL DEFAULT 0,
		ip_address VARCHAR(64) NOT NULL DEFAULT '',
		user_agent VARCHAR(255) NOT NULL DEFAULT '',
		payload_json TEXT NULL,
		KEY idx_audit_created (created_at),
		KEY idx_audit_user (user_id, created_at),
		KEY idx_audit_module_action (module, action, created_at)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`
	if _, err := conn.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("ensure audit schema: %w", err)
	}
	return nil
}
