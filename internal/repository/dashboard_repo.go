package repository

import (
	"context"
	"database/sql"
	"math"
	"time"
)

type OverviewCounts struct {
	Pengurus int `json:"pengurus"`
	Korwil   int `json:"korwil"`
	Korlap   int `json:"korlap"`
	Lapak    int `json:"lapak"`
	BSU      int `json:"bsu"`
}

type AktivitasCounts struct {
	Harian   int `json:"harian"`
	Mingguan int `json:"mingguan"`
	Bulanan  int `json:"bulanan"`
}

type StatistikBulananItem struct {
	YM       string             `json:"ym"`
	Tahun    int                `json:"tahun"`
	Bulan    int                `json:"bulan"`
	Label    string             `json:"label"`
	TotalKg  float64            `json:"total_kg"`
	Sesi     int                `json:"sesi"`
	BSUAktif int                `json:"bsu_aktif"`
	Kategori map[string]float64 `json:"kategori"`
}

type PerbandinganBulan struct {
	Hari        int      `json:"hari"`
	BeratIni    float64  `json:"berat_ini"`
	BeratLalu   float64  `json:"berat_lalu"`
	PersenBerat *float64 `json:"persen_berat"`
	BSUIni      int      `json:"bsu_ini"`
	BSULalu     int      `json:"bsu_lalu"`
	PersenBSU   *float64 `json:"persen_bsu"`
}

type AktivitasRow struct {
	ID               int64   `json:"id"`
	TglPenimbangan   string  `json:"tgl_penimbangan"`
	TotalBeratAll    float64 `json:"total_berat_all"`
	TotalTabunganAll float64 `json:"total_tabungan_all"`
	NamaBSU          string  `json:"nama_bsu"`
	Koordinator      string  `json:"koordinator"`
	NamaKelurahan    string  `json:"nama_kelurahan"`
	LastActive       *string `json:"last_active"`
	BuktiFoto        *string `json:"bukti_foto,omitempty"`
	BuktiURL         string  `json:"bukti_url,omitempty"`
}

type CalendarEvent struct {
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	Category   string   `json:"category,omitempty"`
	Start      string   `json:"start"`
	End        string   `json:"end"`
	StartClock string   `json:"start_clock,omitempty"`
	EndClock   string   `json:"end_clock,omitempty"`
	AllDay     bool     `json:"allDay"`
	ClassName  []string `json:"className"`
}

type DashboardRepository interface {
	GetOverviewCounts(ctx context.Context) (OverviewCounts, error)
	GetTotalBerat(ctx context.Context) (float64, error)
	GetAktivitasCounts(ctx context.Context) (AktivitasCounts, error)
	GetStatistikBulanan(ctx context.Context) ([]StatistikBulananItem, error)
	GetPerbandinganBulan(ctx context.Context) (PerbandinganBulan, error)
	GetAktivitasTerbaru(ctx context.Context, limit int) ([]AktivitasRow, error)

	// Calendar
	ListCalendarEvents(ctx context.Context) ([]CalendarEvent, error)
	SaveCalendarEvent(ctx context.Context, ev CalendarEvent) error
	DeleteCalendarEvent(ctx context.Context, id int64) error
}

type MySQLDashboardRepo struct {
	db *sql.DB
}

func NewMySQLDashboardRepo(db *sql.DB) *MySQLDashboardRepo {
	return &MySQLDashboardRepo{db: db}
}

func (r *MySQLDashboardRepo) GetOverviewCounts(ctx context.Context) (OverviewCounts, error) {
	var c OverviewCounts
	err := r.db.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM m_pengurus),
			(SELECT COUNT(*) FROM m_korwil),
			(SELECT COUNT(*) FROM m_korlap),
			(SELECT COUNT(*) FROM m_lapak),
			(SELECT COUNT(*) FROM m_bsu)
	`).Scan(&c.Pengurus, &c.Korwil, &c.Korlap, &c.Lapak, &c.BSU)
	return c, err
}

func (r *MySQLDashboardRepo) GetTotalBerat(ctx context.Context) (float64, error) {
	var total sql.NullFloat64
	err := r.db.QueryRowContext(ctx, `SELECT SUM(total_berat_all) FROM t_penimbangan`).Scan(&total)
	return total.Float64, err
}

func (r *MySQLDashboardRepo) GetAktivitasCounts(ctx context.Context) (AktivitasCounts, error) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	tomorrow := today.AddDate(0, 0, 1)

	weekday := int(today.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	weekStart := today.AddDate(0, 0, -(weekday - 1))
	weekEnd := weekStart.AddDate(0, 0, 7)

	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	monthEnd := monthStart.AddDate(0, 1, 0)

	var a AktivitasCounts
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(DISTINCT CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN id_user END),
			COUNT(DISTINCT CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN id_user END),
			COUNT(DISTINCT CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN id_user END)
		FROM t_penimbangan
		WHERE tgl_penimbangan >= ? AND tgl_penimbangan < ?`,
		today.Format("2006-01-02"), tomorrow.Format("2006-01-02"),
		weekStart.Format("2006-01-02"), weekEnd.Format("2006-01-02"),
		monthStart.Format("2006-01-02"), monthEnd.Format("2006-01-02"),
		minDateStr(weekStart, monthStart), maxDateStr(weekEnd, monthEnd),
	).Scan(&a.Harian, &a.Mingguan, &a.Bulanan)
	return a, err
}

func (r *MySQLDashboardRepo) GetStatistikBulanan(ctx context.Context) ([]StatistikBulananItem, error) {
	now := time.Now()
	bulanIni := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	akhir := bulanIni.AddDate(0, 1, 0)
	batasJauh := time.Date(now.Year()-10, 1, 1, 0, 0, 0, 0, now.Location())
	minimal12 := bulanIni.AddDate(0, -11, 0)

	var firstDate sql.NullTime
	_ = r.db.QueryRowContext(ctx,
		`SELECT MIN(tgl_penimbangan) FROM t_penimbangan WHERE tgl_penimbangan >= ? AND tgl_penimbangan < ?`,
		batasJauh.Format("2006-01-02"), akhir.Format("2006-01-02")).Scan(&firstDate)

	mulai := minimal12
	if firstDate.Valid {
		cand := time.Date(firstDate.Time.Year(), 1, 1, 0, 0, 0, 0, now.Location())
		if cand.Before(mulai) {
			mulai = cand
		}
	}

	hRows, err := r.db.QueryContext(ctx, `
		SELECT DATE_FORMAT(tgl_penimbangan, '%Y-%m') AS ym,
		       COALESCE(SUM(total_berat_all), 0), COUNT(*), COUNT(DISTINCT id_user)
		FROM t_penimbangan
		WHERE tgl_penimbangan >= ? AND tgl_penimbangan < ?
		GROUP BY ym`, mulai.Format("2006-01-02"), akhir.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	type hAgg struct {
		kg       float64
		sesi     int
		bsuAktif int
	}
	byHeader := make(map[string]hAgg)
	for hRows.Next() {
		var ym string
		var a hAgg
		if err := hRows.Scan(&ym, &a.kg, &a.sesi, &a.bsuAktif); err != nil {
			hRows.Close()
			return nil, err
		}
		byHeader[ym] = a
	}
	hRows.Close()

	dRows, err := r.db.QueryContext(ctx, `
		SELECT DATE_FORMAT(t.tgl_penimbangan, '%Y-%m') AS ym,
		       CASE
		           WHEN p.jenis_sampah = 'Organik' THEN 'organik'
		           WHEN p.tipe_sampah = 'Residu' THEN 'residu'
		           WHEN p.tipe_sampah = 'B3' THEN 'b3'
		           ELSE 'daur_ulang'
		       END AS kategori,
		       COALESCE(SUM(d.berat), 0)
		FROM t_penimbangan_detail d
		JOIN t_penimbangan t ON t.id = d.id_penimbangan
		JOIN m_produk p ON p.id = d.id_produk
		WHERE t.tgl_penimbangan >= ? AND t.tgl_penimbangan < ?
		GROUP BY ym, kategori`, mulai.Format("2006-01-02"), akhir.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	byDetail := make(map[string]map[string]float64)
	for dRows.Next() {
		var ym, cat string
		var kg float64
		if err := dRows.Scan(&ym, &cat, &kg); err != nil {
			dRows.Close()
			return nil, err
		}
		if byDetail[ym] == nil {
			byDetail[ym] = make(map[string]float64)
		}
		byDetail[ym][cat] = kg
	}
	dRows.Close()

	namaBulan := []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
	var out []StatistikBulananItem
	for cur := mulai; cur.Before(akhir); cur = cur.AddDate(0, 1, 0) {
		ym := cur.Format("2006-01")
		h := byHeader[ym]
		d := byDetail[ym]
		out = append(out, StatistikBulananItem{
			YM:       ym,
			Tahun:    cur.Year(),
			Bulan:    int(cur.Month()),
			Label:    namaBulan[int(cur.Month())-1] + " " + cur.Format("06"),
			TotalKg:  h.kg,
			Sesi:     h.sesi,
			BSUAktif: h.bsuAktif,
			Kategori: map[string]float64{
				"organik":    d["organik"],
				"daur_ulang": d["daur_ulang"],
				"residu":     d["residu"],
				"b3":         d["b3"],
			},
		})
	}
	return out, nil
}

func (r *MySQLDashboardRepo) GetPerbandinganBulan(ctx context.Context) (PerbandinganBulan, error) {
	now := time.Now()
	awalIni := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	besok := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1)
	awalLalu := awalIni.AddDate(0, -1, 0)
	hari := now.Day()
	batasLalu := awalLalu.AddDate(0, 0, hari)
	if batasLalu.After(awalIni) {
		batasLalu = awalIni
	}

	var bIni, bLalu float64
	var uIni, uLalu int
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN total_berat_all ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN total_berat_all ELSE 0 END), 0),
			COUNT(DISTINCT CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN id_user END),
			COUNT(DISTINCT CASE WHEN tgl_penimbangan >= ? AND tgl_penimbangan < ? THEN id_user END)
		FROM t_penimbangan
		WHERE tgl_penimbangan >= ? AND tgl_penimbangan < ?`,
		awalIni.Format("2006-01-02"), besok.Format("2006-01-02"),
		awalLalu.Format("2006-01-02"), batasLalu.Format("2006-01-02"),
		awalIni.Format("2006-01-02"), besok.Format("2006-01-02"),
		awalLalu.Format("2006-01-02"), batasLalu.Format("2006-01-02"),
		awalLalu.Format("2006-01-02"), besok.Format("2006-01-02"),
	).Scan(&bIni, &bLalu, &uIni, &uLalu)
	if err != nil {
		return PerbandinganBulan{}, err
	}

	calcPct := func(ini, lalu float64) *float64 {
		if lalu <= 0 {
			return nil
		}
		v := math.Round(((ini-lalu)/lalu)*1000) / 10
		return &v
	}

	return PerbandinganBulan{
		Hari:        hari,
		BeratIni:    bIni,
		BeratLalu:   bLalu,
		PersenBerat: calcPct(bIni, bLalu),
		BSUIni:      uIni,
		BSULalu:     uLalu,
		PersenBSU:   calcPct(float64(uIni), float64(uLalu)),
	}, nil
}

func (r *MySQLDashboardRepo) GetAktivitasTerbaru(ctx context.Context, limit int) ([]AktivitasRow, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d'), COALESCE(t.total_berat_all,0), COALESCE(t.total_tabungan_all,0),
		       COALESCE(b.nama_bsu,''), COALESCE(b.nama_pic,''), COALESCE(kl.nama_kelurahan,''), b.last_ping, t.bukti_foto
		FROM t_penimbangan t
		LEFT JOIN m_bsu b ON b.id = t.id_user
		LEFT JOIN m_rw rw ON rw.id = b.id_rw
		LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
		ORDER BY t.tgl_penimbangan DESC, t.id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AktivitasRow, 0)
	for rows.Next() {
		var a AktivitasRow
		var ping sql.NullTime
		var bukti sql.NullString
		if err := rows.Scan(&a.ID, &a.TglPenimbangan, &a.TotalBeratAll, &a.TotalTabunganAll, &a.NamaBSU, &a.Koordinator, &a.NamaKelurahan, &ping, &bukti); err != nil {
			return nil, err
		}
		if ping.Valid {
			s := ping.Time.Format("2006-01-02 15:04:05")
			a.LastActive = &s
		}
		if bukti.Valid && bukti.String != "" {
			v := bukti.String
			a.BuktiFoto = &v
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- Calendar Events ----------

func (r *MySQLDashboardRepo) ListCalendarEvents(ctx context.Context) ([]CalendarEvent, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, title, category, start_date, end_date, is_all_day FROM t_kalender_kegiatan ORDER BY start_date ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CalendarEvent, 0)
	for rows.Next() {
		var e CalendarEvent
		var cat string
		var sd, ed time.Time
		var allDay int
		if err := rows.Scan(&e.ID, &e.Title, &cat, &sd, &ed, &allDay); err != nil {
			return nil, err
		}
		e.Start = sd.Format("2006-01-02 15:04:05")
		e.End = ed.Format("2006-01-02 15:04:05")
		e.AllDay = allDay == 1
		e.ClassName = []string{cat}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *MySQLDashboardRepo) SaveCalendarEvent(ctx context.Context, ev CalendarEvent) error {
	allDayInt := 0
	if ev.AllDay {
		allDayInt = 1
	}
	if ev.ID > 0 {
		_, err := r.db.ExecContext(ctx, `
			UPDATE t_kalender_kegiatan
			SET title=?, category=?, start_date=?, end_date=?, start_clock=?, end_clock=?, is_all_day=?
			WHERE id=?`,
			ev.Title, ev.Category, ev.Start, ev.End, ev.StartClock, ev.EndClock, allDayInt, ev.ID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO t_kalender_kegiatan (title, category, start_date, end_date, start_clock, end_clock, is_all_day)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.Title, ev.Category, ev.Start, ev.End, ev.StartClock, ev.EndClock, allDayInt)
	return err
}

func (r *MySQLDashboardRepo) DeleteCalendarEvent(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM t_kalender_kegiatan WHERE id = ?`, id)
	return err
}

func minDateStr(a, b time.Time) string {
	if a.Before(b) {
		return a.Format("2006-01-02")
	}
	return b.Format("2006-01-02")
}

func maxDateStr(a, b time.Time) string {
	if a.After(b) {
		return a.Format("2006-01-02")
	}
	return b.Format("2006-01-02")
}
