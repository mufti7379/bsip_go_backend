-- Audit log table for tracking data changes across web & mobile endpoints.
-- Visible exclusively to Role 1 (Super Admin) via /system/audit-logs.

CREATE TABLE IF NOT EXISTS audit_logs (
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
