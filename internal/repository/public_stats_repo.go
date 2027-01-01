package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func parseCoord(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	s = strings.ReplaceAll(s, ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

type PublicStatsResponse struct {
	Ringkasan               PublicStatsRingkasan       `json:"ringkasan"`
	ReduksiSampahPerTahun   []PublicReduksiTahunan     `json:"reduksi_sampah_per_tahun"`
	TotalReduksiKg          float64                    `json:"total_reduksi_kg"`
	PemilahanSampah         PublicPemilahanSampah      `json:"pemilahan_sampah"`
	BSUAktifBulanan         []PublicBSUAktifBulanan    `json:"bsu_aktif_bulanan"`
}

type PublicStatsRingkasan struct {
	BankSampahTerdaftar      int `json:"bank_sampah_terdaftar"`
	BankSampahAktif          int `json:"bank_sampah_aktif"`
	TotalPengurusPusat       int `json:"total_pengurus_pusat"`
	TotalKoordinatorLapangan int `json:"total_koordinator_lapangan"`
	TotalKorwil              int `json:"total_korwil"`
	TotalJenisSampah         int `json:"total_jenis_sampah"`
	NasabahAktif             int `json:"nasabah_aktif"`
}

type PublicReduksiTahunan struct {
	Tahun          int     `json:"tahun"`
	TotalKg        float64 `json:"total_kg"`
	BSUAktifRata2  int     `json:"bsu_aktif_rata2"`
}

type PublicPemilahanSampah struct {
	TotalKg  float64                  `json:"total_kg"`
	Kategori []PublicPemilahanItem    `json:"kategori"`
}

type PublicPemilahanItem struct {
	Kategori string  `json:"kategori"`
	Label    string  `json:"label"`
	TotalKg  float64 `json:"total_kg"`
	Persen   float64 `json:"persen"`
}

type PublicBSUAktifBulanan struct {
	Tahun          int    `json:"tahun"`
	Bulan          int    `json:"bulan"`
	BulanLabel     string `json:"bulan_label"`
	JumlahBSUAktif int    `json:"jumlah_bsu_aktif"`
}

type PublicBSUMapPoint struct {
	NamaBSU       string  `json:"nama_bsu"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	NamaKecamatan *string `json:"nama_kecamatan"`
}

type PublicStatsRepository interface {
	ComputePublicStats(ctx context.Context) (*PublicStatsResponse, error)
	ListPublicMapPoints(ctx context.Context) ([]PublicBSUMapPoint, error)
}

type MySQLPublicStatsRepo struct {
	db *sql.DB
}

func NewMySQLPublicStatsRepo(db *sql.DB) *MySQLPublicStatsRepo {
	return &MySQLPublicStatsRepo{db: db}
}

func (r *MySQLPublicStatsRepo) ComputePublicStats(ctx context.Context) (*PublicStatsResponse, error) {
	now := time.Now()

	// 1. Ringkasan counts
	var ring PublicStatsRingkasan
	err := r.db.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM m_bsu),
			(SELECT COUNT(*) FROM m_bsu WHERE is_active = 1),
			(SELECT COUNT(*) FROM m_pengurus),
			(SELECT COUNT(*) FROM m_korlap),
			(SELECT COUNT(*) FROM m_korwil),
			(SELECT COUNT(*) FROM m_produk),
			COALESCE((SELECT SUM(jumlah_nasabah) FROM m_bsu WHERE is_active = 1 AND jumlah_nasabah > 0), 0)
	`).Scan(
		&ring.BankSampahTerdaftar,
		&ring.BankSampahAktif,
		&ring.TotalPengurusPusat,
		&ring.TotalKoordinatorLapangan,
		&ring.TotalKorwil,
		&ring.TotalJenisSampah,
		&ring.NasabahAktif,
	)
	if err != nil {
		return nil, err
	}

	// 2. Reduksi per tahun (abaikan tgl NULL / zero-date 0000-00-00 agar tidak merusak grafik)
	yrRows, err := r.db.QueryContext(ctx, `
		SELECT YEAR(tgl_penimbangan) AS tahun, COALESCE(SUM(total_berat_all), 0) AS total_kg
		FROM t_penimbangan
		WHERE tgl_penimbangan IS NOT NULL AND YEAR(tgl_penimbangan) >= 2000
		GROUP BY YEAR(tgl_penimbangan)
		ORDER BY tahun ASC`)
	if err != nil {
		return nil, err
	}
	var rawYears []struct {
		tahun   int
		totalKg float64
	}
	var totalReduksi float64
	for yrRows.Next() {
		var y sql.NullInt64
		var kg float64
		if err := yrRows.Scan(&y, &kg); err != nil {
			yrRows.Close()
			return nil, err
		}
		if !y.Valid || y.Int64 < 2000 {
			continue
		}
		kg = round2(kg)
		rawYears = append(rawYears, struct {
			tahun   int
			totalKg float64
		}{int(y.Int64), kg})
		totalReduksi += kg
	}
	yrRows.Close()
	totalReduksi = round2(totalReduksi)

	// Monthly active BSU for yearly averages
	bsuAktifPerTahun := make(map[int]int)
	if len(rawYears) > 0 {
		minY, maxY := rawYears[0].tahun, rawYears[len(rawYears)-1].tahun
		mRows, err := r.db.QueryContext(ctx, `
			SELECT YEAR(tgl_penimbangan), MONTH(tgl_penimbangan), COUNT(DISTINCT id_user)
			FROM t_penimbangan
			WHERE YEAR(tgl_penimbangan) BETWEEN ? AND ?
			GROUP BY YEAR(tgl_penimbangan), MONTH(tgl_penimbangan)`, minY, maxY)
		if err != nil {
			return nil, err
		}
		byYM := make(map[string]int)
		for mRows.Next() {
			var y, m, cnt int
			if err := mRows.Scan(&y, &m, &cnt); err != nil {
				mRows.Close()
				return nil, err
			}
			byYM[fmt.Sprintf("%04d-%02d", y, m)] = cnt
		}
		mRows.Close()

		curY, curM := now.Year(), int(now.Month())
		for _, ry := range rawYears {
			if ry.tahun > curY {
				continue
			}
			lastM := 12
			if ry.tahun == curY {
				lastM = curM
			}
			sum := 0
			for b := 1; b <= lastM; b++ {
				sum += byYM[fmt.Sprintf("%04d-%02d", ry.tahun, b)]
			}
			if lastM > 0 {
				bsuAktifPerTahun[ry.tahun] = int(math.Round(float64(sum) / float64(lastM)))
			}
		}
	}

	reduksi := make([]PublicReduksiTahunan, 0, len(rawYears))
	for _, ry := range rawYears {
		reduksi = append(reduksi, PublicReduksiTahunan{
			Tahun:         ry.tahun,
			TotalKg:       ry.totalKg,
			BSUAktifRata2: bsuAktifPerTahun[ry.tahun],
		})
	}

	// 3. Pemilahan sampah 4 kategori kanonik (case/whitespace-insensitive)
	pemRows, err := r.db.QueryContext(ctx, `
		SELECT
			CASE
				WHEN LOWER(TRIM(COALESCE(p.jenis_sampah, ''))) = 'organik' THEN 'organik'
				WHEN LOWER(TRIM(COALESCE(p.tipe_sampah, ''))) = 'residu' THEN 'residu'
				WHEN LOWER(TRIM(COALESCE(p.tipe_sampah, ''))) = 'b3' THEN 'b3'
				ELSE 'daur_ulang'
			END AS kategori,
			COALESCE(SUM(d.berat), 0) AS total_kg
		FROM t_penimbangan_detail d
		JOIN m_produk p ON p.id = d.id_produk
		GROUP BY kategori`)
	if err != nil {
		return nil, err
	}
	beratByCat := map[string]float64{"organik": 0, "daur_ulang": 0, "residu": 0, "b3": 0}
	for pemRows.Next() {
		var cat string
		var kg float64
		if err := pemRows.Scan(&cat, &kg); err != nil {
			pemRows.Close()
			return nil, err
		}
		beratByCat[cat] = round2(kg)
	}
	pemRows.Close()

	totalPemilahan := round2(beratByCat["organik"] + beratByCat["daur_ulang"] + beratByCat["residu"] + beratByCat["b3"])
	catOrder := []struct {
		key   string
		label string
	}{
		{"organik", "Sampah Organik / Sisa"},
		{"daur_ulang", "Daur Ulang"},
		{"residu", "Residu"},
		{"b3", "Sampah B3"},
	}
	kats := make([]PublicPemilahanItem, 0, 4)
	for _, c := range catOrder {
		kg := round2(beratByCat[c.key])
		persen := 0.0
		if totalPemilahan > 0 {
			persen = round2((kg / totalPemilahan) * 100)
		}
		kats = append(kats, PublicPemilahanItem{
			Kategori: c.key,
			Label:    c.label,
			TotalKg:  kg,
			Persen:   persen,
		})
	}

	// 4. BSU aktif 12 bulan terakhir (zero-filled)
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	start12 := firstOfMonth.AddDate(0, -11, 0)
	bulRows, err := r.db.QueryContext(ctx, `
		SELECT YEAR(tgl_penimbangan), MONTH(tgl_penimbangan), COUNT(DISTINCT id_user)
		FROM t_penimbangan
		WHERE tgl_penimbangan >= ?
		GROUP BY YEAR(tgl_penimbangan), MONTH(tgl_penimbangan)`, start12.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	activeByYM := make(map[string]int)
	for bulRows.Next() {
		var y, m, cnt int
		if err := bulRows.Scan(&y, &m, &cnt); err != nil {
			bulRows.Close()
			return nil, err
		}
		activeByYM[fmt.Sprintf("%04d-%02d", y, m)] = cnt
	}
	bulRows.Close()

	bulanan := make([]PublicBSUAktifBulanan, 0, 12)
	for i := 11; i >= 0; i-- {
		t := firstOfMonth.AddDate(0, -i, 0)
		key := fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month()))
		bulanan = append(bulanan, PublicBSUAktifBulanan{
			Tahun:          t.Year(),
			Bulan:          int(t.Month()),
			BulanLabel:     t.Month().String(),
			JumlahBSUAktif: activeByYM[key],
		})
	}

	return &PublicStatsResponse{
		Ringkasan:             ring,
		ReduksiSampahPerTahun: reduksi,
		TotalReduksiKg:        totalReduksi,
		PemilahanSampah: PublicPemilahanSampah{
			TotalKg:  totalPemilahan,
			Kategori: kats,
		},
		BSUAktifBulanan: bulanan,
	}, nil
}

func (r *MySQLPublicStatsRepo) ListPublicMapPoints(ctx context.Context) ([]PublicBSUMapPoint, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT b.nama_bsu, b.latitude, b.longitude, kl.nama_kecamatan
		FROM m_bsu b
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		WHERE TRIM(COALESCE(b.latitude, '')) != '' AND TRIM(COALESCE(b.longitude, '')) != ''
		ORDER BY kl.nama_kecamatan ASC, b.nama_bsu ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PublicBSUMapPoint, 0)
	for rows.Next() {
		var nama, latS, lngS string
		var kec sql.NullString
		if err := rows.Scan(&nama, &latS, &lngS, &kec); err != nil {
			return nil, err
		}
		lat, okLat := parseCoord(latS)
		lng, okLng := parseCoord(lngS)
		if !okLat || !okLng || lat == 0 || lng == 0 || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			continue
		}
		var kecPtr *string
		if kec.Valid {
			if trimmed := strings.TrimSpace(kec.String); trimmed != "" {
				kecPtr = &trimmed
			}
		}
		out = append(out, PublicBSUMapPoint{
			NamaBSU:       strings.TrimSpace(nama),
			Latitude:      lat,
			Longitude:     lng,
			NamaKecamatan: kecPtr,
		})
	}
	return out, rows.Err()
}
