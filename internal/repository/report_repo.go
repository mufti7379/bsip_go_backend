package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"
)

type ReportFilter struct {
	MinDate   string `json:"min_date"`
	MaxDate   string `json:"max_date"`
	IDBSU     string `json:"id_bsu"`
	IDLapak   string `json:"id_lapak,omitempty"`
	Kecamatan string `json:"kecamatan"`
	Kelurahan string `json:"kelurahan"`
	RW        string `json:"rw"`
	Status    string `json:"status"`
	Search    string `json:"-"`
	OrderCol  string `json:"-"`
	OrderDir  string `json:"-"`
	Start     int    `json:"-"`
	Length    int    `json:"-"` // < 0 means unlimited (for DataTables export all)
}

type JenisSampahRow struct {
	ID               int64   `json:"id"`
	JenisSampah      string  `json:"jenis_sampah"`
	TipeSampah       string  `json:"tipe_sampah"`
	NamaSampah       string  `json:"nama_sampah"`
	Satuan           string  `json:"satuan"`
	HargaBeliNasabah float64 `json:"harga_beli_nasabah"`
	TotalBerat       float64 `json:"total_berat"`
	TotalNilai       float64 `json:"total_nilai"`
}

type ReportRepository interface {
	CountReportRows(ctx context.Context, reportType string, f ReportFilter) (int, error)
	QueryDataTablePage(ctx context.Context, reportType string, f ReportFilter, canSeeFinance bool) (total int, filtered int, rows []map[string]any, summary map[string]any, err error)
	ListJenisSampahRekap(ctx context.Context, startDate, endDate string) ([]JenisSampahRow, error)
}

type MySQLReportRepo struct {
	db *sql.DB
}

func NewMySQLReportRepo(db *sql.DB) *MySQLReportRepo {
	return &MySQLReportRepo{db: db}
}

func (r *MySQLReportRepo) CountReportRows(ctx context.Context, reportType string, f ReportFilter) (int, error) {
	baseSQL, args := buildReportBaseSQL(reportType, f, false)
	if baseSQL == "" {
		return 0, fmt.Errorf("unknown report type: %s", reportType)
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+baseSQL+") t", args...).Scan(&cnt)
	return cnt, err
}

func (r *MySQLReportRepo) QueryDataTablePage(
	ctx context.Context,
	reportType string,
	f ReportFilter,
	canSeeFinance bool,
) (int, int, []map[string]any, map[string]any, error) {
	totalSQL, totalArgs := buildReportBaseSQL(reportType, f, false)
	if totalSQL == "" {
		return 0, 0, nil, nil, fmt.Errorf("unknown report type: %s", reportType)
	}

	var recordsTotal int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+totalSQL+") t", totalArgs...).Scan(&recordsTotal); err != nil {
		return 0, 0, nil, nil, err
	}

	filtSQL, filtArgs := totalSQL, totalArgs
	recordsFiltered := recordsTotal
	if strings.TrimSpace(f.Search) != "" {
		filtSQL, filtArgs = buildReportBaseSQL(reportType, f, true)
		if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+filtSQL+") t", filtArgs...).Scan(&recordsFiltered); err != nil {
			return 0, 0, nil, nil, err
		}
	}

	orderDir := "ASC"
	if strings.EqualFold(f.OrderDir, "DESC") {
		orderDir = "DESC"
	}
	orderExpr := safeOrderExpr(reportType, f.OrderCol, orderDir)

	pageSQL := "SELECT * FROM (" + filtSQL + ") t ORDER BY " + orderExpr
	pageArgs := append([]any{}, filtArgs...)
	if f.Length >= 0 {
		limit := f.Length
		if limit == 0 {
			limit = 25
		}
		pageSQL += " LIMIT ? OFFSET ?"
		pageArgs = append(pageArgs, limit, f.Start)
	}

	rows, err := r.db.QueryContext(ctx, pageSQL, pageArgs...)
	if err != nil {
		return 0, 0, nil, nil, err
	}
	defer rows.Close()

	dataRows, err := scanGenericMaps(rows)
	if err != nil {
		return 0, 0, nil, nil, err
	}

	formatReportRows(reportType, dataRows, canSeeFinance)
	summary := r.computeSummary(ctx, reportType, filtSQL, filtArgs)
	return recordsTotal, recordsFiltered, dataRows, summary, nil
}

func (r *MySQLReportRepo) ListJenisSampahRekap(ctx context.Context, startDate, endDate string) ([]JenisSampahRow, error) {
	sd := "1970-01-01"
	if startDate != "" {
		sd = startDate
	}
	ed := "2030-12-31"
	if endDate != "" {
		ed = endDate
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.id, p.jenis_sampah, p.tipe_sampah, COALESCE(p.nama_sampah,''), COALESCE(p.satuan,'kg'),
		       COALESCE(MAX(d.harga_saat_ini), 0),
		       COALESCE(SUM(CASE WHEN t.tgl_penimbangan >= ? AND t.tgl_penimbangan <= ? THEN d.berat ELSE 0 END), 0)
		FROM m_produk p
		LEFT JOIN t_penimbangan_detail d ON d.id_produk = p.id
		LEFT JOIN t_penimbangan t ON t.id = d.id_penimbangan
		GROUP BY p.id
		ORDER BY p.jenis_sampah ASC, p.nama_sampah ASC`, sd, ed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]JenisSampahRow, 0)
	for rows.Next() {
		var row JenisSampahRow
		if err := rows.Scan(&row.ID, &row.JenisSampah, &row.TipeSampah, &row.NamaSampah, &row.Satuan, &row.HargaBeliNasabah, &row.TotalBerat); err != nil {
			return nil, err
		}
		row.TotalNilai = row.TotalBerat * row.HargaBeliNasabah
		out = append(out, row)
	}
	return out, rows.Err()
}

func buildReportBaseSQL(reportType string, f ReportFilter, withSearch bool) (string, []any) {
	var conds []string
	var args []any

	addDate := func() {
		if f.MinDate != "" {
			conds = append(conds, "t.tgl_penimbangan >= ?")
			args = append(args, f.MinDate)
		}
		if f.MaxDate != "" {
			conds = append(conds, "t.tgl_penimbangan <= ?")
			args = append(args, f.MaxDate)
		}
	}
	addWilayah := func() {
		if f.IDBSU != "" {
			conds = append(conds, "b.id = ?")
			args = append(args, f.IDBSU)
		}
		if f.Kecamatan != "" {
			conds = append(conds, "kl.nama_kecamatan = ?")
			args = append(args, f.Kecamatan)
		}
		if f.Kelurahan != "" {
			conds = append(conds, "kl.nama_kelurahan = ?")
			args = append(args, f.Kelurahan)
		}
		if f.RW != "" {
			conds = append(conds, "rw.nama_rw = ?")
			args = append(args, f.RW)
		}
	}

	whereClause := func() string {
		if len(conds) == 0 {
			return ""
		}
		return "WHERE " + strings.Join(conds, " AND ")
	}

	like := "%" + strings.TrimSpace(f.Search) + "%"

	switch reportType {
	case "penyetoran":
		addDate()
		addWilayah()
		if withSearch && f.Search != "" {
			conds = append(conds, "(b.nama_bsu LIKE ? OR lp.nama_lapak LIKE ? OR kl.nama_kelurahan LIKE ? OR b.nama_pic LIKE ?)")
			args = append(args, like, like, like, like)
		}
		sqlStr := `
			SELECT t.id, t.id_user, t.id_lapak, DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d') AS tgl_penimbangan,
			       COALESCE(t.total_berat_all,0) AS total_berat_all, COALESCE(t.total_tabungan_all,0) AS total_tabungan_all,
			       t.nasabah_setor, t.bukti_foto, COALESCE(b.nama_bsu,'') AS nama_bsu, b.last_ping AS last_active,
			       COALESCE(kl.nama_kecamatan,'') AS nama_kecamatan, COALESCE(b.nama_pic,'') AS koordinator,
			       COALESCE(kl.nama_kelurahan,'') AS nama_kelurahan, COALESCE(rw.nama_rw,'') AS nama_rw,
			       COALESCE(lp.nama_lapak,'') AS nama_lapak, COALESCE(lp.tipe_lapak,'') AS tipe_lapak,
			       COALESCE(lkw.nama_kecamatan,'') AS kecamatan_lapak
			FROM t_penimbangan t
			LEFT JOIN m_bsu b ON b.id = t.id_user
			LEFT JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			LEFT JOIN m_lapak lp ON lp.id = t.id_lapak
			LEFT JOIN m_korwil lkw ON lkw.id = lp.id_korwil
			` + whereClause()
		return sqlStr, args

	case "rekap_bsu_list":
		joinConds := []string{"t.id_user = b.id"}
		var joinArgs []any
		if f.MinDate != "" {
			joinConds = append(joinConds, "t.tgl_penimbangan >= ?")
			joinArgs = append(joinArgs, f.MinDate)
		}
		if f.MaxDate != "" {
			joinConds = append(joinConds, "t.tgl_penimbangan <= ?")
			joinArgs = append(joinArgs, f.MaxDate)
		}
		addWilayah()
		if f.Status != "" {
			conds = append(conds, "b.is_active = ?")
			args = append(args, f.Status)
		}
		having := ""
		var havingArgs []any
		if withSearch && f.Search != "" {
			having = "HAVING nama_bsu LIKE ? OR alamat LIKE ? OR nama_kecamatan LIKE ? OR nama_kelurahan LIKE ? OR nama_rw LIKE ?"
			havingArgs = append(havingArgs, like, like, like, like, like)
		}
		allArgs := append(append(joinArgs, args...), havingArgs...)
		sqlStr := `
			SELECT b.id AS id_bsu, b.nama_bsu, COALESCE(b.alamat,'') AS alamat, b.is_active,
			       COALESCE(kl.nama_kecamatan,'') AS nama_kecamatan, COALESCE(kl.nama_kelurahan,'') AS nama_kelurahan,
			       COALESCE(rw.nama_rw,'') AS nama_rw, COUNT(DISTINCT t.id) AS jumlah_sesi,
			       COALESCE(SUM(t.total_berat_all), 0) AS total_kg
			FROM m_bsu b
			LEFT JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			LEFT JOIN t_penimbangan t ON ` + strings.Join(joinConds, " AND ") + `
			` + whereClause() + `
			GROUP BY b.id ` + having
		return sqlStr, allArgs

	case "rekap_bsu":
		addDate()
		addWilayah()
		having := ""
		if withSearch && f.Search != "" {
			having = "HAVING nama_bsu LIKE ? OR pic_bsu LIKE ? OR nama_kelurahan LIKE ? OR nama_rw LIKE ?"
			args = append(args, like, like, like, like)
		}
		sqlStr := `
			SELECT b.id AS id_bsu, COALESCE(b.nama_bsu,'') AS nama_bsu, COALESCE(kl.nama_korlap,'') AS pic_bsu,
			       COALESCE(kl.nama_kelurahan,'') AS nama_kelurahan, COALESCE(rw.nama_rw,'') AS nama_rw,
			       YEAR(t.tgl_penimbangan) AS tahun, MONTH(t.tgl_penimbangan) AS bulan_angka,
			       MONTHNAME(t.tgl_penimbangan) AS nama_bulan, COUNT(DISTINCT t.id) AS jumlah_setor,
			       SUM(sub.berat_detail) AS total_berat, SUM(sub.nilai_detail) AS total_tabungan,
			       SUM(t.nasabah_setor) AS total_nasabah_setor
			FROM t_penimbangan t
			INNER JOIN (
				SELECT id_penimbangan, SUM(berat) AS berat_detail, SUM(subtotal_harga) AS nilai_detail
				FROM t_penimbangan_detail GROUP BY id_penimbangan
			) sub ON sub.id_penimbangan = t.id
			LEFT JOIN m_bsu b ON b.id = t.id_user
			LEFT JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			` + whereClause() + `
			GROUP BY b.id, YEAR(t.tgl_penimbangan), MONTH(t.tgl_penimbangan) ` + having
		return sqlStr, args

	case "rekap_item_sampah":
		addDate()
		addWilayah()
		having := ""
		if withSearch && f.Search != "" {
			having = "HAVING nama_bsu LIKE ? OR nama_kelurahan LIKE ? OR nama_rw LIKE ? OR jenis_sampah LIKE ? OR tipe_sampah LIKE ? OR nama_sampah LIKE ?"
			args = append(args, like, like, like, like, like, like)
		}
		sqlStr := `
			SELECT b.id AS id_bsu, COALESCE(b.nama_bsu,'') AS nama_bsu, COALESCE(kl.nama_kelurahan,'') AS nama_kelurahan,
			       COALESCE(rw.nama_rw,'') AS nama_rw, YEAR(t.tgl_penimbangan) AS tahun,
			       MONTH(t.tgl_penimbangan) AS bulan_angka, MONTHNAME(t.tgl_penimbangan) AS nama_bulan,
			       p.jenis_sampah, p.tipe_sampah, COALESCE(p.nama_sampah,'') AS nama_sampah, COALESCE(p.satuan,'kg') AS satuan,
			       SUM(d.berat) AS total_berat, SUM(d.subtotal_harga) AS total_nilai
			FROM t_penimbangan_detail d
			JOIN t_penimbangan t ON t.id = d.id_penimbangan
			JOIN m_produk p ON p.id = d.id_produk
			LEFT JOIN m_bsu b ON b.id = t.id_user
			LEFT JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			` + whereClause() + `
			GROUP BY b.id, YEAR(t.tgl_penimbangan), MONTH(t.tgl_penimbangan), p.id ` + having
		return sqlStr, args

	case "rekap_lapak":
		conds = append(conds, "t.id_lapak IS NOT NULL")
		addDate()
		if f.IDLapak != "" {
			conds = append(conds, "l.id = ?")
			args = append(args, f.IDLapak)
		}
		if f.IDBSU != "" {
			conds = append(conds, "b.id = ?")
			args = append(args, f.IDBSU)
		}
		if f.Kecamatan != "" {
			conds = append(conds, "kl.nama_kecamatan = ?")
			args = append(args, f.Kecamatan)
		}
		having := ""
		if withSearch && f.Search != "" {
			having = "HAVING nama_lapak LIKE ? OR kecamatan_lapak LIKE ? OR nama_bsu LIKE ? OR kecamatan_bsu LIKE ?"
			args = append(args, like, like, like, like)
		}
		sqlStr := `
			SELECT l.id AS id_lapak, l.nama_lapak, COALESCE(lk.nama_kecamatan,'') AS kecamatan_lapak,
			       b.id AS id_bsu, b.nama_bsu, COALESCE(kl.nama_kecamatan,'') AS kecamatan_bsu,
			       YEAR(t.tgl_penimbangan) AS tahun, MONTH(t.tgl_penimbangan) AS bulan_angka,
			       MONTHNAME(t.tgl_penimbangan) AS nama_bulan, COUNT(t.id) AS jumlah_setor,
			       SUM(t.total_berat_all) AS total_berat, SUM(t.total_tabungan_all) AS total_nilai
			FROM t_penimbangan t
			INNER JOIN m_lapak l ON l.id = t.id_lapak
			INNER JOIN m_bsu b ON b.id = t.id_user
			LEFT JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			LEFT JOIN m_korwil lk ON lk.id = l.id_korwil
			` + whereClause() + `
			GROUP BY l.id, b.id, YEAR(t.tgl_penimbangan), MONTH(t.tgl_penimbangan) ` + having
		return sqlStr, args

	case "rekap_rw":
		conds = append(conds, "b.id_rw IS NOT NULL")
		addDate()
		addWilayah()
		having := ""
		if withSearch && f.Search != "" {
			having = "HAVING nama_bsu LIKE ? OR nama_rw LIKE ? OR kelurahan LIKE ? OR kecamatan LIKE ? OR nama_lapak LIKE ?"
			args = append(args, like, like, like, like, like)
		}
		sqlStr := `
			SELECT rw.id AS id_rw, rw.nama_rw, COALESCE(kl.nama_kecamatan,'') AS kecamatan,
			       COALESCE(kl.nama_kelurahan,'') AS kelurahan, b.id AS id_bsu, b.nama_bsu,
			       COALESCE(b.alamat,'') AS alamat_bsu, t.id AS id_penimbangan,
			       DATE_FORMAT(t.tgl_penimbangan, '%Y-%m-%d') AS tgl_penimbangan,
			       COALESCE(t.total_berat_all,0) AS total_berat, COALESCE(t.total_tabungan_all,0) AS total_nilai,
			       t.nasabah_setor, COALESCE(lp.nama_lapak,'') AS nama_lapak
			FROM t_penimbangan t
			INNER JOIN m_bsu b ON b.id = t.id_user
			INNER JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			LEFT JOIN m_lapak lp ON lp.id = t.id_lapak
			` + whereClause() + ` ` + having
		return sqlStr, args

	case "rekap_kecamatan":
		conds = append(conds, "b.id_rw IS NOT NULL")
		addDate()
		having := ""
		if withSearch && f.Search != "" {
			having = "HAVING kecamatan LIKE ?"
			args = append(args, like)
		}
		sqlStr := `
			SELECT COALESCE(kl.nama_kecamatan, '-') AS kecamatan,
			       COUNT(DISTINCT b.id) AS jumlah_bsu, COUNT(DISTINCT rw.id) AS jumlah_rw,
			       COUNT(t.id) AS jumlah_setor, COALESCE(SUM(t.total_berat_all),0) AS total_berat,
			       COALESCE(SUM(t.total_tabungan_all),0) AS total_nilai
			FROM t_penimbangan t
			INNER JOIN m_bsu b ON b.id = t.id_user
			INNER JOIN m_rw rw ON rw.id = b.id_rw
			LEFT JOIN m_korlap kl ON kl.id = rw.id_korlap
			` + whereClause() + `
			GROUP BY kl.nama_kecamatan ` + having
		return sqlStr, args
	}
	return "", nil
}

func safeOrderExpr(reportType, col, dir string) string {
	allowed := map[string]map[string]string{
		"penyetoran": {
			"nama_bsu": "nama_bsu", "nama_lapak": "nama_lapak", "tgl_penimbangan": "tgl_penimbangan",
			"nama_kelurahan": "nama_kelurahan", "koordinator": "koordinator", "total_berat_all": "total_berat_all",
			"total_tabungan_all": "total_tabungan_all", "nasabah_setor": "nasabah_setor",
		},
		"rekap_bsu_list": {
			"nama_bsu": "nama_bsu", "alamat": "alamat", "nama_rw": "nama_rw", "nama_kelurahan": "nama_kelurahan",
			"nama_kecamatan": "nama_kecamatan", "is_active": "is_active", "jumlah_sesi": "jumlah_sesi", "total_kg": "total_kg",
		},
		"rekap_bsu": {
			"tahun_bulan": "tahun_bulan", "nama_bsu": "nama_bsu", "pic_bsu": "pic_bsu",
			"nama_kelurahan": "nama_kelurahan", "nama_rw": "nama_rw", "jumlah_setor": "jumlah_setor",
			"total_berat": "total_berat", "total_tabungan": "total_tabungan", "total_nasabah_setor": "total_nasabah_setor",
		},
		"rekap_item_sampah": {
			"tahun_bulan": "tahun_bulan", "nama_bsu": "nama_bsu", "nama_kelurahan": "nama_kelurahan",
			"nama_rw": "nama_rw", "jenis_sampah": "jenis_sampah", "tipe_sampah": "tipe_sampah",
			"nama_sampah": "nama_sampah", "total_berat": "total_berat", "total_nilai": "total_nilai",
		},
		"rekap_lapak": {
			"tahun_bulan": "tahun_bulan", "nama_lapak": "nama_lapak", "kecamatan_lapak": "kecamatan_lapak",
			"nama_bsu": "nama_bsu", "kecamatan_bsu": "kecamatan_bsu", "jumlah_setor": "jumlah_setor",
			"total_berat": "total_berat", "total_nilai": "total_nilai",
		},
		"rekap_rw": {
			"tgl_penimbangan": "tgl_penimbangan", "kecamatan": "kecamatan", "kelurahan": "kelurahan",
			"nama_rw": "nama_rw", "nama_bsu": "nama_bsu", "nama_lapak": "nama_lapak",
			"total_berat": "total_berat", "total_nilai": "total_nilai",
		},
		"rekap_kecamatan": {
			"kecamatan": "kecamatan", "jumlah_bsu": "jumlah_bsu", "jumlah_rw": "jumlah_rw",
			"jumlah_setor": "jumlah_setor", "total_berat": "total_berat", "total_nilai": "total_nilai",
		},
	}

	defaults := map[string]string{
		"penyetoran": "tgl_penimbangan", "rekap_bsu_list": "nama_bsu", "rekap_bsu": "tahun_bulan",
		"rekap_item_sampah": "tahun_bulan", "rekap_lapak": "tahun_bulan", "rekap_rw": "tgl_penimbangan",
		"rekap_kecamatan": "kecamatan",
	}

	safeCol := allowed[reportType][col]
	if safeCol == "" {
		safeCol = defaults[reportType]
	}
	if safeCol == "tahun_bulan" {
		return fmt.Sprintf("tahun %s, bulan_angka %s", dir, dir)
	}
	return fmt.Sprintf("%s %s", safeCol, dir)
}

func (r *MySQLReportRepo) computeSummary(ctx context.Context, reportType, baseSQL string, args []any) map[string]any {
	switch reportType {
	case "penyetoran":
		var tSesi int
		var tBerat, tTab float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(SUM(total_berat_all),0), COALESCE(SUM(total_tabungan_all),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&tSesi, &tBerat, &tTab)
		return map[string]any{
			"total_setor": tSesi, "total_berat": FormatIDNumber(tBerat, 2), "total_tabungan": FormatIDNumber(tTab, 0),
		}
	case "rekap_lapak":
		var tRows, tSetor int
		var tBerat, tNilai float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(SUM(jumlah_setor),0), COALESCE(SUM(total_berat),0), COALESCE(SUM(total_nilai),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&tRows, &tSetor, &tBerat, &tNilai)
		return map[string]any{
			"total_rows": tRows, "total_setor": tSetor, "total_berat": FormatIDNumber(tBerat, 2), "total_nilai": FormatIDNumber(tNilai, 0),
		}
	case "rekap_bsu_list":
		var jBsu, jAktif, tSesi int
		var tKg float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(SUM(CASE WHEN is_active=1 THEN 1 ELSE 0 END),0), COALESCE(SUM(jumlah_sesi),0), COALESCE(SUM(total_kg),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&jBsu, &jAktif, &tSesi, &tKg)
		return map[string]any{
			"jumlah_bsu": jBsu, "jumlah_aktif": jAktif, "jumlah_nonaktif": jBsu - jAktif,
			"total_sesi": tSesi, "total_kg": FormatIDNumber(tKg, 2),
		}
	case "rekap_bsu":
		var jBsu, tSetor int
		var tBerat, tTab float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(DISTINCT id_bsu), COALESCE(SUM(total_berat),0), COALESCE(SUM(total_tabungan),0), COALESCE(SUM(jumlah_setor),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&jBsu, &tBerat, &tTab, &tSetor)
		return map[string]any{
			"jumlah_bsu": jBsu, "total_berat": FormatIDNumber(tBerat, 2), "total_tabungan": FormatIDNumber(tTab, 0), "total_setor": tSetor,
		}
	case "rekap_item_sampah":
		var jJenis int
		var tBerat, tNilai float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(total_berat),0), COALESCE(SUM(total_nilai),0), COUNT(DISTINCT nama_sampah) FROM (`+baseSQL+`) t`,
			args...).Scan(&tBerat, &tNilai, &jJenis)
		return map[string]any{
			"total_berat": FormatIDNumber(tBerat, 2), "total_nilai": FormatIDNumber(tNilai, 0), "jumlah_jenis": jJenis,
		}
	case "rekap_rw":
		var jRw, jBsu, tSetor int
		var tBerat, tNilai float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(DISTINCT id_rw), COUNT(DISTINCT id_bsu), COUNT(*), COALESCE(SUM(total_berat),0), COALESCE(SUM(total_nilai),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&jRw, &jBsu, &tSetor, &tBerat, &tNilai)
		return map[string]any{
			"jumlah_rw": jRw, "jumlah_bsu": jBsu, "total_setor": tSetor, "total_berat": FormatIDNumber(tBerat, 2), "total_nilai": FormatIDNumber(tNilai, 0),
		}
	case "rekap_kecamatan":
		var jKec, jBsu, tSetor int
		var tBerat, tNilai float64
		_ = r.db.QueryRowContext(ctx,
			`SELECT COUNT(*), COALESCE(SUM(jumlah_bsu),0), COALESCE(SUM(jumlah_setor),0), COALESCE(SUM(total_berat),0), COALESCE(SUM(total_nilai),0) FROM (`+baseSQL+`) t`,
			args...).Scan(&jKec, &jBsu, &tSetor, &tBerat, &tNilai)
		return map[string]any{
			"jumlah_kecamatan": jKec, "jumlah_bsu": jBsu, "total_setor": tSetor, "total_berat": FormatIDNumber(tBerat, 2), "total_nilai": FormatIDNumber(tNilai, 0),
		}
	}
	return nil
}

func formatReportRows(reportType string, rows []map[string]any, canSeeFinance bool) {
	threshold := time.Now().Add(-5 * time.Minute)
	for _, row := range rows {
		switch reportType {
		case "penyetoran":
			isOnline := false
			if t, ok := row["last_active"].(time.Time); ok {
				isOnline = t.After(threshold)
			}
			row["is_online"] = isOnline
			if tgl, ok := row["tgl_penimbangan"].(string); ok {
				row["tgl_iso"] = tgl
				if parsed, err := time.Parse("2006-01-02", tgl); err == nil {
					row["tgl_display"] = parsed.Format("02/01/2006")
				}
			}
			row["total_berat_all"] = FormatIDNumber(toFloat(row["total_berat_all"]), 2)
			if canSeeFinance {
				row["total_tabungan_all"] = FormatIDNumber(toFloat(row["total_tabungan_all"]), 0)
			} else {
				delete(row, "total_tabungan_all")
			}
		case "rekap_bsu_list":
			row["total_kg"] = FormatIDNumber(toFloat(row["total_kg"]), 2)
		case "rekap_bsu":
			row["total_berat"] = FormatIDNumber(toFloat(row["total_berat"]), 2)
			row["total_tabungan"] = FormatIDNumber(toFloat(row["total_tabungan"]), 0)
		case "rekap_item_sampah", "rekap_lapak", "rekap_kecamatan":
			row["total_berat"] = FormatIDNumber(toFloat(row["total_berat"]), 2)
			row["total_nilai"] = FormatIDNumber(toFloat(row["total_nilai"]), 0)
		case "rekap_rw":
			if tgl, ok := row["tgl_penimbangan"].(string); ok {
				if parsed, err := time.Parse("2006-01-02", tgl); err == nil {
					row["tgl_penimbangan_fmt"] = parsed.Format("02 Jan 2006")
				}
			}
			row["total_berat"] = FormatIDNumber(toFloat(row["total_berat"]), 2)
			row["total_nilai"] = FormatIDNumber(toFloat(row["total_nilai"]), 0)
		}
	}
}

// FormatIDNumber formats numbers using Indonesian separators: "." for thousands, "," for decimals.
func FormatIDNumber(v float64, decimals int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	pow := math.Pow(10, float64(decimals))
	rounded := math.Round(v*pow) / pow
	raw := fmt.Sprintf("%.*f", decimals, rounded)
	parts := strings.Split(raw, ".")
	intPart := parts[0]

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(intPart) % 3
	if rem > 0 {
		b.WriteString(intPart[:rem])
		if len(intPart) > rem {
			b.WriteByte('.')
		}
	}
	for i := rem; i < len(intPart); i += 3 {
		if i > rem {
			b.WriteByte('.')
		}
		b.WriteString(intPart[i : i+3])
	}
	if decimals > 0 && len(parts) == 2 {
		b.WriteByte(',')
		b.WriteString(parts[1])
	}
	return b.String()
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case []byte:
		var f float64
		_, _ = fmt.Sscanf(string(x), "%f", &f)
		return f
	case string:
		var f float64
		_, _ = fmt.Sscanf(x, "%f", &f)
		return f
	default:
		return 0
	}
}

func scanGenericMaps(rows *sql.Rows) ([]map[string]any, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[col] = string(b)
			} else {
				m[col] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
