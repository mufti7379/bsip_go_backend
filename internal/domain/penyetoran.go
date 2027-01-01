package domain

type Produk struct {
	ID          int64  `json:"id"`
	JenisSampah string `json:"jenis_sampah"`
	TipeSampah  string `json:"tipe_sampah"`
	NamaSampah  string `json:"nama_sampah"`
	Satuan      string `json:"satuan"`
}

type BSUWilayah struct {
	ID            int64
	NamaBSU       string
	NamaKecamatan string
}

type LapakWilayah struct {
	ID        int64
	NamaLapak string
	Domisili  string
}

type PenimbanganHeader struct {
	ID               int64   `json:"id"`
	IDUser           int64   `json:"id_user"`
	IDLapak          *int64  `json:"id_lapak"`
	NamaBSU          string  `json:"nama_bsu"`
	Koordinator      string  `json:"koordinator"`
	Alamat           string  `json:"alamat"`
	NamaKecamatan    string  `json:"nama_kecamatan"`
	NamaKelurahan    string  `json:"nama_kelurahan"`
	TglPenimbangan   string  `json:"tgl_penimbangan"` // YYYY-MM-DD
	TotalBeratAll    float64 `json:"total_berat_all"`
	TotalTabunganAll float64 `json:"total_tabungan_all"`
	JumlahNasabah    int     `json:"jumlah_nasabah"`
	NasabahSetor     int     `json:"nasabah_setor"`
	NamaLapak        *string `json:"nama_lapak"`
	BuktiFoto        *string `json:"bukti_foto"`
}

type PenimbanganDetailItem struct {
	ID             int64   `json:"id"`
	IDPenimbangan  int64   `json:"id_penimbangan"`
	IDProduk       int64   `json:"id_produk"`
	NamaSampah     string  `json:"nama_sampah"`
	JenisSampah    string  `json:"jenis_sampah"`
	TipeSampah     string  `json:"tipe_sampah"`
	Berat          float64 `json:"berat"`
	HargaSaatIni   int     `json:"harga_saat_ini"`
	SubtotalHarga  float64 `json:"subtotal_harga"`
}

// MobileLaporanListItem matches Flutter Laporan.fromJson().
type MobileLaporanListItem struct {
	ID           int64   `json:"id"`
	IDLapak      *int64  `json:"id_lapak"`
	Nama         string  `json:"nama"`
	Wilayah      string  `json:"wilayah"`
	Tanggal      string  `json:"tanggal"` // j-n-Y (Go "2-1-2006")
	Total        float64 `json:"total"`
	Nasabah      int     `json:"nasabah"`
	NasabahSetor int     `json:"nasabah_setor"`
	NamaLapak    *string `json:"nama_lapak"`
	Bukti        *string `json:"bukti"`
}

type MobileItemEntry struct {
	Berat float64 `json:"berat"`
	Harga float64 `json:"harga"`
}

// MobileLaporanDetail matches Flutter LaporanDetail.fromJson().
type MobileLaporanDetail struct {
	ID           int64                                 `json:"id"`
	IDLapak      *int64                                `json:"id_lapak"`
	Nama         string                                `json:"nama"`
	Wilayah      string                                `json:"wilayah"`
	Tanggal      string                                `json:"tanggal"`
	Total        float64                               `json:"total"`
	TotalNilai   float64                               `json:"total_nilai"`
	Nasabah      int                                   `json:"nasabah"`
	NasabahSetor int                                   `json:"nasabah_setor"`
	NamaLapak    *string                               `json:"nama_lapak"`
	Bukti        *string                               `json:"bukti"`
	Organik      map[string]MobileItemEntry            `json:"organik"`
	Anorganik    map[string]map[string]MobileItemEntry `json:"anorganik"`
}

type PhotoCompressJob struct {
	ID            int64
	IDPenimbangan int64
	RawFilename   string
	Status        string
	Attempts      int
	ErrorMessage  string
}
