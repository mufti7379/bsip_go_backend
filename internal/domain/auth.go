package domain

import "time"

const (
	RoleSuperAdmin  = 1
	RoleAdmin       = 2
	RoleUser        = 3
	RoleStakeholder = 4

	MaxLoginAttempts     = 5
	LoginLockoutDuration = 15 * time.Minute
	ResetCooldown        = 5 * time.Minute
	ResetTokenTTL        = 30 * time.Minute

	OTPLength         = 6
	OTPTTL            = 5 * time.Minute
	OTPMaxAttempts    = 5
	OTPResendCooldown = 60 * time.Second

	TOTPChallengeTTL  = 10 * time.Minute
	TOTPSetupTTL      = 15 * time.Minute
	TOTPResetTokenTTL = 30 * time.Minute

	MaxDevices    = 3
	TouchInterval = 60 * time.Second
	SessionTTL    = 7200 * time.Second
)

type User struct {
	ID                    int64      `json:"id"`
	Email                 string     `json:"email"`
	Password              string     `json:"-"`
	NamaLengkap           string     `json:"nama_lengkap"`
	Jabatan               string     `json:"jabatan"`
	Foto                  *string    `json:"foto"`
	RoleID                int        `json:"role_id"`
	IsActive              int        `json:"is_active"`
	LastLogin             *time.Time `json:"last_login,omitempty"`
	CreatedAt             *time.Time `json:"created_at,omitempty"`
	UpdatedAt             *time.Time `json:"updated_at,omitempty"`
	IsTempPassword        int        `json:"is_temp_password"`
	TempPasswordExpiredAt *time.Time `json:"temp_password_expired_at,omitempty"`
}

type LoginSession struct {
	ID           int64     `json:"id"`
	SessionID    string    `json:"session_id"` // Stores stable device_uid
	UserID       int64     `json:"user_id"`
	DeviceLabel  string    `json:"device_label"`
	IPAddress    string    `json:"ip_address"`
	CreatedAt    time.Time `json:"created_at"`
	LastActivity time.Time `json:"last_activity"`
	IsCurrent    bool      `json:"is_current,omitempty"`
}

type LoginOTP struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	OTPHash   string    `json:"-"`
	Attempts  int       `json:"attempts"`
	ExpiredAt time.Time `json:"expired_at"`
	CreatedAt time.Time `json:"created_at"`
}

type PasswordReset struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	TokenHash string    `json:"-"`
	ExpiredAt time.Time `json:"expired_at"`
}

type UserTOTP struct {
	UserID     int64      `json:"user_id"`
	Secret     string     `json:"-"`
	Enabled    bool       `json:"enabled"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type TOTPReset struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	TokenHash string    `json:"-"`
	ExpiredAt time.Time `json:"expired_at"`
	CreatedAt time.Time `json:"created_at"`
}

type Role struct {
	ID   int    `json:"id"`
	Role string `json:"role"`
}

type Menu struct {
	ID          int       `json:"id"`
	Menu        string    `json:"menu"`
	IsTitle     int       `json:"is_title"`
	Sort        int       `json:"sort"`
	IsActive    int       `json:"is_active"`
	SubmenuTree []SubMenu `json:"submenu_tree,omitempty"`
}

type SubMenu struct {
	ID       int       `json:"id"`
	MenuID   int       `json:"menu_id"`
	ParentID *int      `json:"parent_id"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	Icon     string    `json:"icon"`
	IsActive int       `json:"is_active"`
	Sort     int       `json:"sort"`
	Children []SubMenu `json:"children,omitempty"`
}

type SubmenuAccess struct {
	ID        int64 `json:"id"`
	RoleID    int   `json:"role_id"`
	SubmenuID int   `json:"submenu_id"`
	C         int   `json:"c"`
	R         int   `json:"r"`
	U         int   `json:"u"`
	D         int   `json:"d"`
}

type SidebarGroup struct {
	Menu    string    `json:"menu"`
	IsTitle bool      `json:"is_title"`
	Submenu []SubMenu `json:"submenu"`
}

type ActionPermissions struct {
	CanCreate bool `json:"can_create"`
	CanRead   bool `json:"can_read"`
	CanUpdate bool `json:"can_update"`
	CanDelete bool `json:"can_delete"`
}

// WebSessionData stores authenticated and pending-OTP state in the server-side session store.
type WebSessionData struct {
	UserID      int64  `json:"user_id,omitempty"`
	Email       string `json:"email,omitempty"`
	RoleID      int    `json:"role_id,omitempty"`
	NamaLengkap string `json:"nama_lengkap,omitempty"`
	Jabatan     string `json:"jabatan,omitempty"`
	Foto        string `json:"foto,omitempty"`
	DeviceUID   string `json:"device_uid,omitempty"`

	// 2FA Authenticator (TOTP) pending challenge state
	OTPPendingUserID  int64  `json:"otp_pending_user_id,omitempty"`
	OTPPendingExpires int64  `json:"otp_pending_expires,omitempty"`
	OTPLastSent       int64  `json:"otp_last_sent,omitempty"`
	OTPMode           string `json:"otp_mode,omitempty"` // "totp" or "totp_setup"
	OTPAttempts       int    `json:"otp_attempts,omitempty"`

	// Flash messages
	FlashError   string `json:"flash_error,omitempty"`
	FlashSuccess string `json:"flash_success,omitempty"`
	FlashMessage string `json:"flash_message,omitempty"`
}
