-- Migration: Google Authenticator & Microsoft Authenticator (TOTP RFC 6238) + SMTP Recovery
-- Also applied idempotently at startup via db.EnsureAuthSchema().

CREATE TABLE IF NOT EXISTS user_totp (
    user_id BIGINT NOT NULL PRIMARY KEY,
    secret VARCHAR(255) NOT NULL,
    enabled TINYINT(1) NOT NULL DEFAULT 0,
    verified_at DATETIME NULL,
    updated_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS totp_resets (
    id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    email VARCHAR(255) NOT NULL,
    token VARCHAR(64) NOT NULL,
    expired_at DATETIME NOT NULL,
    created_at DATETIME NOT NULL,
    KEY idx_totp_resets_user (user_id),
    UNIQUE KEY uk_totp_resets_token (token)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
