package domain

import "time"

const MobileJWTTTL = 3600 * time.Second

// BSU represents a row in m_bsu (also the mobile authentication principal).
type BSU struct {
	ID            int64      `json:"id"`
	IDUser        int64      `json:"id_user"`
	IDRW          *int64     `json:"id_rw"`
	EmailBSU      string     `json:"email_bsu"`
	Password      string     `json:"-"`
	NamaBSU       string     `json:"nama_bsu"`
	SK            string     `json:"sk"`
	NamaPIC       string     `json:"nama_pic"`
	Alamat        string     `json:"alamat"`
	Latitude      string     `json:"latitude"`
	Longitude     string     `json:"longitude"`
	JumlahNasabah int        `json:"jumlah_nasabah"`
	HariBuka      string     `json:"hari_buka"`
	HariTutup     string     `json:"hari_tutup"`
	JamBuka       string     `json:"jam_buka"`
	JamTutup      string     `json:"jam_tutup"`
	IsActive      int        `json:"is_active"`
	Token         *string    `json:"-"`
	LastPing      *time.Time `json:"last_ping,omitempty"`
}

// MobileUserPayload matches Flutter User.fromJson() contract on /api/login and /api/profile.
type MobileUserPayload struct {
	ID           int64    `json:"id"`
	NamaBSU      string   `json:"nama_bsu"`
	SK           string   `json:"sk"`
	TPenimbangan float64  `json:"t_penimbangan"`
	Nama         string   `json:"nama"`
	Email        string   `json:"email"`
	Alamat       string   `json:"alamat"`
	Nasabah      *int     `json:"nasabah,omitempty"`
	Latitude     *float64 `json:"latitude"`
	Longitude    *float64 `json:"longitude"`
	HariBuka     *string  `json:"hari_buka,omitempty"`
	JamBuka      *string  `json:"jam_buka,omitempty"`
	JamTutup     *string  `json:"jam_tutup,omitempty"`
}
