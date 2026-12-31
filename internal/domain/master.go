package domain

import "time"

type Korwil struct {
	ID            int64  `json:"id"`
	NamaKecamatan string `json:"nama_kecamatan"`
}

type Korlap struct {
	ID            int64  `json:"id"`
	NamaKorlap    string `json:"nama_korlap"`
	NamaKecamatan string `json:"nama_kecamatan"`
	NamaKelurahan string `json:"nama_kelurahan"`
	IDKorwil      *int64 `json:"id_korwil"`
}

type Pengurus struct {
	ID           int64  `json:"id"`
	NIP          string `json:"nip"`
	NamaPengurus string `json:"nama_pengurus"`
	Jabatan      string `json:"jabatan"`
}

type Lapak struct {
	ID          int64  `json:"id"`
	NamaLapak   string `json:"nama_lapak"`
	AlamatLapak string `json:"alamat_lapak"`
	IDKorwil    *int64 `json:"id_korwil,omitempty"`
	TipeLapak   string `json:"tipe_lapak"`
	Domisili    string `json:"domisili,omitempty"`
}

type Banner struct {
	ID        int64      `json:"id"`
	Gambar    string     `json:"gambar"`
	GambarURL string     `json:"gambar_url,omitempty"`
	Urutan    int        `json:"urutan"`
	IsActive  int        `json:"is_active"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type Agenda struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Category   string `json:"category"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date"`
	StartClock string `json:"start_clock"`
	EndClock   string `json:"end_clock"`
	IsAllDay   bool   `json:"is_all_day"`
}

// BSUDetail represents a BSU record joined with wilayah & penimbangan totals for Web Admin.
type BSUDetail struct {
	BSU
	NamaRW           string  `json:"nama_rw"`
	IDKorlap         *int64  `json:"id_korlap"`
	NamaKecamatan    string  `json:"nama_kecamatan"`
	NamaKelurahan    string  `json:"nama_kelurahan"`
	TotalPenimbangan float64 `json:"total_penimbangan"`
}

type BSUOnlineStatus struct {
	ID       int64   `json:"id"`
	IsOnline bool    `json:"is_online"`
	LastPing *string `json:"last_ping"`
}

// MobileBSUItem matches GET /api/bsu contract consumed by Flutter ApiService.getBsuSk.
type MobileBSUItem struct {
	ID        int64           `json:"id"`
	Nama      string          `json:"nama"`
	SK        string          `json:"sk"`
	Alamat    string          `json:"alamat"`
	JamBuka   string          `json:"jam_buka"`
	Hari      string          `json:"hari"`
	Koordinat MobileKoordinat `json:"koordinat"`
}

type MobileKoordinat struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// MobileLapakItem matches GET /api/lapak contract consumed by Flutter Lapak / LapakOption.
type MobileLapakItem struct {
	ID        int64  `json:"id"`
	Nama      string `json:"nama"`
	Alamat    string `json:"alamat"`
	Kecamatan string `json:"kecamatan,omitempty"`
	Tipe      string `json:"tipe"`
}
