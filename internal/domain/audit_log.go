package domain

import "time"

type AuditLog struct {
	ID          int64     `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedDisp string    `json:"created_display"`
	ActorType   string    `json:"actor_type"` // "web" | "mobile"
	UserID      int64     `json:"user_id"`
	RoleID      int       `json:"role_id"`
	RoleLabel   string    `json:"role_label"`
	UserName    string    `json:"user_name"`
	UserEmail   string    `json:"user_email"`
	Module      string    `json:"module"`
	Action      string    `json:"action"`
	EntityID    string    `json:"entity_id"`
	Summary     string    `json:"summary"`
	Method      string    `json:"method"`
	Path        string    `json:"path"`
	StatusCode  int       `json:"status_code"`
	IPAddress   string    `json:"ip_address"`
	UserAgent   string    `json:"user_agent"`
	PayloadJSON string    `json:"payload_json"`
}

type AuditLogFilter struct {
	MinDate   string
	MaxDate   string
	Module    string
	Action    string
	ActorType string
	Search    string
	Start     int
	Length    int
}

type AuditLogSummary struct {
	TotalFiltered int `json:"total_filtered"`
	TodayCount    int `json:"today_count"`
	UniqueActors  int `json:"unique_actors"`
	CriticalCount int `json:"critical_count"`
}

func AuditRoleLabel(actorType string, roleID int) string {
	if actorType == "mobile" {
		return "Mobile BSU"
	}
	switch roleID {
	case RoleSuperAdmin:
		return "Super Admin"
	case RoleAdmin:
		return "Admin"
	case RoleUser:
		return "User"
	case RoleStakeholder:
		return "Stakeholder"
	default:
		return "Sistem"
	}
}
