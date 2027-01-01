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
	Tahun                   *int                       `json:"tahun,omitempty"`
	DaftarTahun             []int                      `json:"daftar_tahun"`
	Ringkasan               PublicStatsRingkasan       `json:"ringkasan"`
	ReduksiSampahPerTahun   []PublicReduksiTahunan     `json:"reduksi_sampah_per_tahun"`
	TotalReduksiKg          float64                    `json:"total_reduksi_kg"`
	PemilahanSampah         PublicPemilahanSampah      `json:"pemilahan_sampah"`
	PemilahanSampahPerTahun []PublicPemilahanTahunan   `json:"pemilahan_sampah_per_tahun"`
	BSUAktifBulanan         []PublicBSUAktifBulanan    `json:"bsu_aktif_bulanan"`
	BSUAktifBulananPerTahun []PublicBSUAktifTahunan    `json:"bsu_aktif_bulanan_per_tahun"`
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
	TotalKg  float64               `json:"total_kg"`
	Kategori []PublicPemilahanItem `json:"kategori"`
}

type PublicPemilahanTahunan struct {
	Tahun    int                   `json:"tahun"`
	TotalKg  float64               `json:"total_kg"`
	Kategori []PublicPemilahanItem `json:"kategori"`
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

type PublicBSUAktifTahunan struct {
	Tahun   int                     `json:"tahun"`
	Bulanan []PublicBSUAktifBulanan `json:"bulanan"`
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

type PublicStatsYearQuerier interface {
	ComputePublicStatsForYear(ctx context.Context, tahun int) (*PublicStatsResponse, error)
}

type MySQLPublicStatsRepo struct {
	db *sql.DB
}

func NewMySQLPublicStatsRepo(db *sql.DB) *MySQLPublicStatsRepo {
	return &MySQLPublicStatsRepo{db: db}
}

func buildPemilahanStruct(beratByCat map[string]float64) PublicPemilahanSampah {
	org := round2(beratByCat["organik"])
	du := round2(beratByCat["daur_ulang"])
	res := round2(beratByCat["residu"])
	b3 := round2(beratByCat["b3"])
	total := round2(org + du + res + b3)

	catOrder := []struct {
		key   string
		label string
		kg    float64
	}{
		{"organik", "Sampah Organik / Sisa", org},
		{"daur_ulang", "Daur Ulang", du},
		{"residu", "Residu", res},
		{"b3", "Sampah B3", b3},
	}
	kats := make([]PublicPemilahanItem, 0, 4)
	for _, c := range catOrder {
		persen := 0.0
		if total > 0 {
			persen = round2((c.kg / total) * 100)
		}
		kats = append(kats, PublicPemilahanItem{
			Kategori: c.key,
			Label:    c.label,
			TotalKg:  c.kg,
			Persen:   persen,
		})
	}
	return PublicPemilahanSampah{
		TotalKg:  total,
		Kategori: kats,
	}
}

func (r *MySQLPublicStatsRepo) ComputePublicStats(ctx context.Context) (*PublicStatsResponse, error) {
	return r.ComputePublicStatsForYear(ctx, 0)
}

// ComputePublicStatsForYear computes landing-page statistics with clean per-year separation
// (pemilahan_sampah_per_tahun & bsu_aktif_bulanan_per_tahun) so 2026 and 2027 data are never
// forced together. When filterTahun > 0, top-level total_reduksi_kg, reduksi_sampah_per_tahun,
// pemilahan_sampah, and bsu_aktif_bulanan are scoped exclusively to that year while daftar_tahun
// retains all available years for UI dropdowns.
func (r *MySQLPublicStatsRepo) ComputePublicStatsForYear(ctx context.Context, filterTahun int) (*PublicStatsResponse, error) {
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
	daftarTahun := make([]int, 0)
	var totalReduksiAll float64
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
		yr := int(y.Int64)
		kg = round2(kg)
		rawYears = append(rawYears, struct {
			tahun   int
			totalKg float64
		}{yr, kg})
		daftarTahun = append(daftarTahun, yr)
		totalReduksiAll += kg
	}
	yrRows.Close()
	totalReduksiAll = round2(totalReduksiAll)

	// Monthly active BSU across all recorded years (feeds yearly averages + per-year monthly series)
	byYM := make(map[string]int)
	bsuAktifPerTahun := make(map[int]int)
	if len(rawYears) > 0 {
		minY, maxY := rawYears[0].tahun, rawYears[len(rawYears)-1].tahun
		mRows, err := r.db.QueryContext(ctx, `
			SELECT YEAR(tgl_penimbangan), MONTH(tgl_penimbangan), COUNT(DISTINCT id_user)
			FROM t_penimbangan
			WHERE tgl_penimbangan IS NOT NULL AND YEAR(tgl_penimbangan) BETWEEN ? AND ?
			GROUP BY YEAR(tgl_penimbangan), MONTH(tgl_penimbangan)`, minY, maxY)
		if err != nil {
			return nil, err
		}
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
	totalReduksi := totalReduksiAll
	if filterTahun > 0 {
		totalReduksi = 0
	}
	for _, ry := range rawYears {
		if filterTahun > 0 && ry.tahun != filterTahun {
			continue
		}
		reduksi = append(reduksi, PublicReduksiTahunan{
			Tahun:         ry.tahun,
			TotalKg:       ry.totalKg,
			BSUAktifRata2: bsuAktifPerTahun[ry.tahun],
		})
		if filterTahun > 0 {
			totalReduksi = ry.totalKg
		}
	}

	// 3. Pemilahan sampah 4 kategori kanonik — dihitung per tahun sekaligus total
	pemRows, err := r.db.QueryContext(ctx, `
		SELECT
			YEAR(t.tgl_penimbangan) AS tahun,
			CASE
				WHEN LOWER(TRIM(COALESCE(p.jenis_sampah, ''))) = 'organik' THEN 'organik'
				WHEN LOWER(TRIM(COALESCE(p.tipe_sampah, ''))) = 'residu' THEN 'residu'
				WHEN LOWER(TRIM(COALESCE(p.tipe_sampah, ''))) = 'b3' THEN 'b3'
				ELSE 'daur_ulang'
			END AS kategori,
			COALESCE(SUM(d.berat), 0) AS total_kg
		FROM t_penimbangan_detail d
		JOIN t_penimbangan t ON t.id = d.id_penimbangan
		JOIN m_produk p ON p.id = d.id_produk
		WHERE t.tgl_penimbangan IS NOT NULL AND YEAR(t.tgl_penimbangan) >= 2000
		GROUP BY YEAR(t.tgl_penimbangan), kategori`)
	if err != nil {
		return nil, err
	}
	beratAll := map[string]float64{"organik": 0, "daur_ulang": 0, "residu": 0, "b3": 0}
	beratByYear := make(map[int]map[string]float64)
	for pemRows.Next() {
		var y sql.NullInt64
		var cat string
		var kg float64
		if err := pemRows.Scan(&y, &cat, &kg); err != nil {
			pemRows.Close()
			return nil, err
		}
		if !y.Valid || y.Int64 < 2000 {
			continue
		}
		yr := int(y.Int64)
		if beratByYear[yr] == nil {
			beratByYear[yr] = map[string]float64{"organik": 0, "daur_ulang": 0, "residu": 0, "b3": 0}
		}
		beratByYear[yr][cat] = round2(beratByYear[yr][cat] + kg)
		beratAll[cat] = round2(beratAll[cat] + kg)
	}
	pemRows.Close()

	pemPerTahun := make([]PublicPemilahanTahunan, 0, len(daftarTahun))
	for _, yr := range daftarTahun {
		if filterTahun > 0 && yr != filterTahun {
			continue
		}
		m := beratByYear[yr]
		if m == nil {
			m = map[string]float64{"organik": 0, "daur_ulang": 0, "residu": 0, "b3": 0}
		}
		built := buildPemilahanStruct(m)
		pemPerTahun = append(pemPerTahun, PublicPemilahanTahunan{
			Tahun:    yr,
			TotalKg:  built.TotalKg,
			Kategori: built.Kategori,
		})
	}
	var pemilahan PublicPemilahanSampah
	if filterTahun > 0 {
		m := beratByYear[filterTahun]
		if m == nil {
			m = map[string]float64{"organik": 0, "daur_ulang": 0, "residu": 0, "b3": 0}
		}
		pemilahan = buildPemilahanStruct(m)
		if len(pemPerTahun) == 0 {
			pemPerTahun = append(pemPerTahun, PublicPemilahanTahunan{
				Tahun:    filterTahun,
				TotalKg:  pemilahan.TotalKg,
				Kategori: pemilahan.Kategori,
			})
		}
	} else {
		pemilahan = buildPemilahanStruct(beratAll)
	}

	// 4. BSU aktif bulanan per tahun (Jan–Des terpisah per tahun) + seri default
	buildYearMonths := func(yr int) []PublicBSUAktifBulanan {
		months := make([]PublicBSUAktifBulanan, 0, 12)
		for m := 1; m <= 12; m++ {
			key := fmt.Sprintf("%04d-%02d", yr, m)
			months = append(months, PublicBSUAktifBulanan{
				Tahun:          yr,
				Bulan:          m,
				BulanLabel:     time.Month(m).String(),
				JumlahBSUAktif: byYM[key],
			})
		}
		return months
	}

	bulananPerTahun := make([]PublicBSUAktifTahunan, 0, len(daftarTahun))
	for _, yr := range daftarTahun {
		if filterTahun > 0 && yr != filterTahun {
			continue
		}
		bulananPerTahun = append(bulananPerTahun, PublicBSUAktifTahunan{
			Tahun:   yr,
			Bulanan: buildYearMonths(yr),
		})
	}

	var bulanan []PublicBSUAktifBulanan
	if filterTahun > 0 {
		bulanan = buildYearMonths(filterTahun)
		if len(bulananPerTahun) == 0 {
			bulananPerTahun = append(bulananPerTahun, PublicBSUAktifTahunan{
				Tahun:   filterTahun,
				Bulanan: bulanan,
			})
		}
	} else {
		// Default bsu_aktif_bulanan: 12 bulan terakhir (zero-filled) untuk kompatibilitas landing page
		firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		start12 := firstOfMonth.AddDate(0, -11, 0)
		bulRows, err := r.db.QueryContext(ctx, `
			SELECT YEAR(tgl_penimbangan), MONTH(tgl_penimbangan), COUNT(DISTINCT id_user)
			FROM t_penimbangan
			WHERE tgl_penimbangan >= ? AND tgl_penimbangan < ?
			GROUP BY YEAR(tgl_penimbangan), MONTH(tgl_penimbangan)`,
			start12.Format("2006-01-02"), firstOfMonth.AddDate(0, 1, 0).Format("2006-01-02"))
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

		bulanan = make([]PublicBSUAktifBulanan, 0, 12)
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
	}

	var tahunPtr *int
	if filterTahun > 0 {
		tVal := filterTahun
		tahunPtr = &tVal
	}

	return &PublicStatsResponse{
		Tahun:                   tahunPtr,
		DaftarTahun:             daftarTahun,
		Ringkasan:               ring,
		ReduksiSampahPerTahun:   reduksi,
		TotalReduksiKg:          totalReduksi,
		PemilahanSampah:         pemilahan,
		PemilahanSampahPerTahun: pemPerTahun,
		BSUAktifBulanan:         bulanan,
		BSUAktifBulananPerTahun: bulananPerTahun,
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
