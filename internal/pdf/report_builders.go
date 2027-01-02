package pdf

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/repository"

	"github.com/go-pdf/fpdf"
)

type BuiltReportPDF struct {
	Filename string
	Bytes    []byte
}

type summaryItem struct {
	Label string
	Value string
}

// RenderJenisSampahPDF renders the portrait PDF for Rekap Kategori & Jenis Sampah (with financial totals).
func RenderJenisSampahPDF(rows []repository.JenisSampahRow, startDate, endDate string) (*BuiltReportPDF, error) {
	return RenderJenisSampahPDFWithFinance(rows, startDate, endDate, true)
}

// RenderJenisSampahPDFWithFinance renders the portrait PDF for Rekap Kategori & Jenis Sampah,
// optionally omitting financial value columns for non-finance roles (e.g. RoleUser).
func RenderJenisSampahPDFWithFinance(rows []repository.JenisSampahRow, startDate, endDate string, canSeeFinance bool) (*BuiltReportPDF, error) {
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetMargins(12, 12, 12)
	doc.SetAutoPageBreak(true, 14)
	doc.AddPage()

	DrawKopSurat(doc)

	doc.SetFont("Arial", "B", 12)
	doc.CellFormat(0, 6.5, "LAPORAN REKAP KATEGORI & JENIS SAMPAH", "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 8.5)
	period := "Semua Periode"
	if startDate != "" || endDate != "" {
		period = fmt.Sprintf("%s s/d %s", fmtDateID(startDate, "Awal"), fmtDateID(endDate, "Akhir"))
	}
	doc.CellFormat(0, 5, "Periode: "+period+"  |  Tanggal Cetak: "+time.Now().Format("02/01/2006"), "", 1, "C", false, 0, "")
	doc.Ln(2)

	var sumKg, sumNilai float64
	for _, r := range rows {
		sumKg += r.TotalBerat
		sumNilai += r.TotalNilai
	}
	summaryItems := []summaryItem{
		{Label: "Total Produk Sampah", Value: repository.FormatIDNumber(float64(len(rows)), 0) + " item"},
		{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumKg, 2) + " Kg"},
	}
	if canSeeFinance {
		summaryItems = append(summaryItems, summaryItem{Label: "Total Estimasi Nilai", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)})
	}
	drawSummaryBox(doc, 186, summaryItems)

	type jsCol struct {
		title string
		w     float64
		align string
	}
	var headers []jsCol
	if canSeeFinance {
		headers = []jsCol{
			{"No", 10, "C"},
			{"Jenis", 28, "L"},
			{"Tipe", 28, "L"},
			{"Nama Sampah", 56, "L"},
			{"Berat (Kg)", 28, "R"},
			{"Est. Nilai (Rp)", 36, "R"},
		}
	} else {
		headers = []jsCol{
			{"No", 10, "C"},
			{"Jenis", 32, "L"},
			{"Tipe", 32, "L"},
			{"Nama Sampah", 78, "L"},
			{"Berat (Kg)", 34, "R"},
		}
	}
	drawHeader := func() {
		doc.SetFillColor(31, 92, 153)
		doc.SetTextColor(255, 255, 255)
		doc.SetFont("Arial", "B", 8.5)
		for _, h := range headers {
			doc.CellFormat(h.w, 7, h.title, "1", 0, h.align, true, 0, "")
		}
		doc.Ln(-1)
		doc.SetTextColor(0, 0, 0)
		doc.SetFont("Arial", "", 8)
	}
	drawHeader()

	for i, r := range rows {
		if doc.GetY() > 272 {
			doc.AddPage()
			drawHeader()
		}
		fill := i%2 == 1
		if fill {
			doc.SetFillColor(248, 250, 252)
		}
		doc.CellFormat(headers[0].w, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", fill, 0, "")
		doc.CellFormat(headers[1].w, 6, truncateStr(r.JenisSampah, 18), "1", 0, "L", fill, 0, "")
		doc.CellFormat(headers[2].w, 6, truncateStr(r.TipeSampah, 18), "1", 0, "L", fill, 0, "")
		doc.CellFormat(headers[3].w, 6, truncateStr(r.NamaSampah, int(headers[3].w/1.65)), "1", 0, "L", fill, 0, "")
		if canSeeFinance {
			doc.CellFormat(headers[4].w, 6, repository.FormatIDNumber(r.TotalBerat, 2), "1", 0, "R", fill, 0, "")
			doc.CellFormat(headers[5].w, 6, "Rp "+repository.FormatIDNumber(r.TotalNilai, 0), "1", 1, "R", fill, 0, "")
		} else {
			doc.CellFormat(headers[4].w, 6, repository.FormatIDNumber(r.TotalBerat, 2), "1", 1, "R", fill, 0, "")
		}
	}

	if doc.GetY() > 272 {
		doc.AddPage()
		drawHeader()
	}
	doc.SetFont("Arial", "B", 8.5)
	doc.SetFillColor(232, 240, 254)
	labelW := headers[0].w + headers[1].w + headers[2].w + headers[3].w
	if canSeeFinance {
		doc.CellFormat(labelW, 7, "TOTAL AKUMULASI :", "1", 0, "R", true, 0, "")
		doc.CellFormat(headers[4].w, 7, repository.FormatIDNumber(sumKg, 2)+" Kg", "1", 0, "R", true, 0, "")
		doc.CellFormat(headers[5].w, 7, "Rp "+repository.FormatIDNumber(sumNilai, 0), "1", 1, "R", true, 0, "")
	} else {
		doc.CellFormat(labelW, 7, "TOTAL AKUMULASI :", "1", 0, "R", true, 0, "")
		doc.CellFormat(headers[4].w, 7, repository.FormatIDNumber(sumKg, 2)+" Kg", "1", 1, "R", true, 0, "")
	}

	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return &BuiltReportPDF{
		Filename: "Laporan_Rekap_Jenis_Sampah_" + time.Now().Format("20060102") + ".pdf",
		Bytes:    buf.Bytes(),
	}, nil
}

// RenderTabularReportPDF renders any of the 6 async queue report types in A4 Landscape pure-Go fpdf
// with full financial columns.
func RenderTabularReportPDF(reportType string, f repository.ReportFilter, rows []map[string]any) (*BuiltReportPDF, error) {
	return RenderTabularReportPDFWithFinance(reportType, f, rows, true)
}

// RenderTabularReportPDFWithFinance renders any of the 6 async queue report types in A4 Landscape pure-Go fpdf,
// optionally omitting financial columns when canSeeFinance is false (e.g. RoleUser).
func RenderTabularReportPDFWithFinance(reportType string, f repository.ReportFilter, rows []map[string]any, canSeeFinance bool) (*BuiltReportPDF, error) {
	type colSpec struct {
		key      string
		title    string
		w        float64
		align    string
		sumKind  string // "", "int", "kg", "rp"
		sumUnit  string
		isStatus bool
		isMoney  bool
	}

	specs := map[string]struct {
		title string
		file  string
		cols  []colSpec
	}{
		"penyetoran": {
			title: "LAPORAN TOTAL PENYETORAN SAMPAH",
			file:  "Laporan_Penyetoran_Sampah",
			cols: []colSpec{
				{key: "tgl_display", title: "Tanggal", w: 22, align: "C"},
				{key: "nama_bsu", title: "Nama BSU", w: 50, align: "L"},
				{key: "nama_lapak", title: "Lapak", w: 46, align: "L"},
				{key: "nama_kelurahan", title: "Kelurahan", w: 38, align: "L"},
				{key: "koordinator", title: "PIC BSU", w: 36, align: "L"},
				{key: "total_berat_all", title: "Berat (Kg)", w: 32, align: "R", sumKind: "kg", sumUnit: " Kg"},
				{key: "total_tabungan_all", title: "Total Tabungan", w: 39, align: "R", sumKind: "rp", isMoney: true},
			},
		},
		"rekap_bsu_list": {
			title: "LAPORAN REKAP DAFTAR BSU",
			file:  "Laporan_Rekap_BSU",
			cols: []colSpec{
				{key: "nama_bsu", title: "Nama BSU", w: 56, align: "L"},
				{key: "nama_kecamatan", title: "Kecamatan", w: 40, align: "L"},
				{key: "nama_kelurahan", title: "Kelurahan", w: 40, align: "L"},
				{key: "nama_rw", title: "RW", w: 22, align: "C"},
				{key: "is_active", title: "Status", w: 25, align: "C", isStatus: true},
				{key: "jumlah_sesi", title: "Jml Sesi", w: 34, align: "C", sumKind: "int", sumUnit: " sesi"},
				{key: "total_kg", title: "Total Berat (Kg)", w: 46, align: "R", sumKind: "kg", sumUnit: " Kg"},
			},
		},
		"rekap_bsu": {
			title: "LAPORAN REKAP TOTAL BSU PER BULAN",
			file:  "Laporan_Rekap_BSU_Bulanan",
			cols: []colSpec{
				{key: "nama_bulan", title: "Bulan", w: 26, align: "C"},
				{key: "tahun", title: "Tahun", w: 16, align: "C"},
				{key: "nama_bsu", title: "Nama BSU", w: 54, align: "L"},
				{key: "pic_bsu", title: "PIC BSU", w: 34, align: "L"},
				{key: "nama_kelurahan", title: "Kelurahan", w: 36, align: "L"},
				{key: "jumlah_setor", title: "Jml Setor", w: 26, align: "C", sumKind: "int", sumUnit: " sesi"},
				{key: "total_berat", title: "Total Berat (Kg)", w: 33, align: "R", sumKind: "kg", sumUnit: " Kg"},
				{key: "total_tabungan", title: "Total Tabungan", w: 38, align: "R", sumKind: "rp", isMoney: true},
			},
		},
		"rekap_item_sampah": {
			title: "LAPORAN REKAP ITEM SAMPAH BSU PER BULAN",
			file:  "Laporan_Rekap_Item_Sampah",
			cols: []colSpec{
				{key: "nama_bulan", title: "Bulan", w: 22, align: "C"},
				{key: "nama_bsu", title: "Nama BSU", w: 50, align: "L"},
				{key: "jenis_sampah", title: "Jenis", w: 28, align: "L"},
				{key: "tipe_sampah", title: "Tipe", w: 30, align: "L"},
				{key: "nama_sampah", title: "Nama Item Sampah", w: 61, align: "L"},
				{key: "total_berat", title: "Total Berat (Kg)", w: 34, align: "R", sumKind: "kg", sumUnit: " Kg"},
				{key: "total_nilai", title: "Total Nilai (Rp)", w: 38, align: "R", sumKind: "rp", isMoney: true},
			},
		},
		"rekap_rw": {
			title: "LAPORAN REKAP PENYETORAN PER RW",
			file:  "Laporan_Rekap_RW",
			cols: []colSpec{
				{key: "tgl_penimbangan_fmt", title: "Tanggal", w: 24, align: "C"},
				{key: "kecamatan", title: "Kecamatan", w: 34, align: "L"},
				{key: "kelurahan", title: "Kelurahan", w: 34, align: "L"},
				{key: "nama_rw", title: "RW", w: 18, align: "C"},
				{key: "nama_bsu", title: "Nama BSU", w: 48, align: "L"},
				{key: "nama_lapak", title: "Lapak", w: 38, align: "L"},
				{key: "total_berat", title: "Berat (Kg)", w: 31, align: "R", sumKind: "kg", sumUnit: " Kg"},
				{key: "total_nilai", title: "Total Nilai (Rp)", w: 36, align: "R", sumKind: "rp", isMoney: true},
			},
		},
		"rekap_kecamatan": {
			title: "LAPORAN REKAP PERBANDINGAN ANTAR KECAMATAN",
			file:  "Laporan_Rekap_Kecamatan",
			cols: []colSpec{
				{key: "kecamatan", title: "Kecamatan", w: 71, align: "L"},
				{key: "jumlah_bsu", title: "Jumlah BSU", w: 32, align: "C", sumKind: "int", sumUnit: " BSU"},
				{key: "jumlah_rw", title: "Jumlah RW", w: 32, align: "C", sumKind: "int", sumUnit: " RW"},
				{key: "jumlah_setor", title: "Jumlah Setor", w: 34, align: "C", sumKind: "int", sumUnit: " sesi"},
				{key: "total_berat", title: "Total Berat (Kg)", w: 44, align: "R", sumKind: "kg", sumUnit: " Kg"},
				{key: "total_nilai", title: "Total Nilai (Rp)", w: 50, align: "R", sumKind: "rp", isMoney: true},
			},
		},
	}

	spec, ok := specs[reportType]
	if !ok {
		return nil, fmt.Errorf("unsupported pdf report type: %s", reportType)
	}
	if !canSeeFinance {
		filtered := make([]colSpec, 0, len(spec.cols))
		var removedW float64
		for _, c := range spec.cols {
			if c.isMoney || c.sumKind == "rp" {
				removedW += c.w
				continue
			}
			filtered = append(filtered, c)
		}
		if removedW > 0 && len(filtered) > 0 {
			extra := removedW / float64(len(filtered))
			for i := range filtered {
				filtered[i].w += extra
			}
		}
		spec.cols = filtered
	}

	const noColW = 10.0
	totalTableW := noColW
	for _, c := range spec.cols {
		totalTableW += c.w
	}

	// Precompute column sums and report-specific summary metrics from all filtered rows.
	colSums := make([]float64, len(spec.cols))
	var sumBerat, sumNilai, sumSetor, sumBSU, sumRW float64
	var aktifCount, nonAktifCount int
	uniqueItems := make(map[string]struct{})
	uniqueBSU := make(map[string]struct{})

	for _, row := range rows {
		for idx, c := range spec.cols {
			if c.sumKind != "" {
				colSums[idx] += parseIDFloat(row[c.key])
			}
		}
		if bName := strings.TrimSpace(fmt.Sprintf("%v", row["nama_bsu"])); bName != "" && bName != "<nil>" {
			uniqueBSU[bName] = struct{}{}
		}
		switch reportType {
		case "penyetoran":
			sumBerat += parseIDFloat(row["total_berat_all"])
			sumNilai += parseIDFloat(row["total_tabungan_all"])
		case "rekap_bsu_list":
			if int(parseIDFloat(row["is_active"])) == 1 {
				aktifCount++
			} else {
				nonAktifCount++
			}
			sumSetor += parseIDFloat(row["jumlah_sesi"])
			sumBerat += parseIDFloat(row["total_kg"])
		case "rekap_bsu":
			sumSetor += parseIDFloat(row["jumlah_setor"])
			sumBerat += parseIDFloat(row["total_berat"])
			sumNilai += parseIDFloat(row["total_tabungan"])
		case "rekap_item_sampah":
			if item := strings.TrimSpace(fmt.Sprintf("%v", row["nama_sampah"])); item != "" && item != "<nil>" {
				uniqueItems[item] = struct{}{}
			}
			sumBerat += parseIDFloat(row["total_berat"])
			sumNilai += parseIDFloat(row["total_nilai"])
		case "rekap_rw":
			sumBerat += parseIDFloat(row["total_berat"])
			sumNilai += parseIDFloat(row["total_nilai"])
		case "rekap_kecamatan":
			sumBSU += parseIDFloat(row["jumlah_bsu"])
			sumRW += parseIDFloat(row["jumlah_rw"])
			sumSetor += parseIDFloat(row["jumlah_setor"])
			sumBerat += parseIDFloat(row["total_berat"])
			sumNilai += parseIDFloat(row["total_nilai"])
		}
	}

	var summaryCards []summaryItem
	switch reportType {
	case "penyetoran":
		summaryCards = []summaryItem{
			{Label: "Total Sesi Setor", Value: repository.FormatIDNumber(float64(len(rows)), 0) + " sesi"},
			{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
		}
		if canSeeFinance {
			summaryCards = append(summaryCards, summaryItem{Label: "Total Tabungan", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)})
		}
	case "rekap_bsu_list":
		summaryCards = []summaryItem{
			{Label: "Jumlah BSU", Value: repository.FormatIDNumber(float64(len(rows)), 0) + " BSU"},
			{Label: "Aktif / Tidak Aktif", Value: fmt.Sprintf("%s / %s", repository.FormatIDNumber(float64(aktifCount), 0), repository.FormatIDNumber(float64(nonAktifCount), 0))},
			{Label: "Total Sesi Penimbangan", Value: repository.FormatIDNumber(sumSetor, 0) + " sesi"},
			{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
		}
	case "rekap_bsu":
		summaryCards = []summaryItem{
			{Label: "Jumlah BSU", Value: repository.FormatIDNumber(float64(len(uniqueBSU)), 0) + " BSU"},
			{Label: "Total Sesi Penyetoran", Value: repository.FormatIDNumber(sumSetor, 0) + " sesi"},
			{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
			{Label: "Total Tabungan", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)},
		}
	case "rekap_item_sampah":
		summaryCards = []summaryItem{
			{Label: "Total Jenis Item", Value: repository.FormatIDNumber(float64(len(uniqueItems)), 0) + " jenis"},
			{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
			{Label: "Total Nilai Sampah", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)},
		}
	case "rekap_rw":
		summaryCards = []summaryItem{
			{Label: "Total Sesi Penyetoran", Value: repository.FormatIDNumber(float64(len(rows)), 0) + " sesi"},
			{Label: "Total Berat Keseluruhan", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
			{Label: "Total Nilai", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)},
		}
	case "rekap_kecamatan":
		summaryCards = []summaryItem{
			{Label: "Jumlah Kecamatan", Value: repository.FormatIDNumber(float64(len(rows)), 0) + " kecamatan"},
			{Label: "Total BSU", Value: repository.FormatIDNumber(sumBSU, 0) + " BSU"},
			{Label: "Total RW", Value: repository.FormatIDNumber(sumRW, 0) + " RW"},
			{Label: "Total Sesi Setor", Value: repository.FormatIDNumber(sumSetor, 0) + " sesi"},
			{Label: "Total Berat", Value: repository.FormatIDNumber(sumBerat, 2) + " Kg"},
			{Label: "Total Nilai", Value: "Rp " + repository.FormatIDNumber(sumNilai, 0)},
		}
	}

	doc := fpdf.New("L", "mm", "A4", "")
	doc.SetMargins(12, 12, 12)
	doc.SetAutoPageBreak(true, 14)
	doc.AddPage()

	DrawKopSurat(doc)

	doc.SetFont("Arial", "B", 12)
	doc.CellFormat(0, 6.5, spec.title, "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 8.5)
	doc.CellFormat(0, 5, buildFilterSubtitle(f, len(rows)), "", 1, "C", false, 0, "")
	doc.Ln(2)

	drawSummaryBox(doc, totalTableW, summaryCards)

	drawHeader := func() {
		doc.SetFillColor(31, 92, 153)
		doc.SetTextColor(255, 255, 255)
		doc.SetFont("Arial", "B", 8)
		doc.CellFormat(noColW, 7, "No", "1", 0, "C", true, 0, "")
		for _, c := range spec.cols {
			doc.CellFormat(c.w, 7, c.title, "1", 0, c.align, true, 0, "")
		}
		doc.Ln(-1)
		doc.SetTextColor(0, 0, 0)
		doc.SetFont("Arial", "", 7.5)
	}
	drawHeader()

	for i, row := range rows {
		if doc.GetY() > 186 {
			doc.AddPage()
			drawHeader()
		}
		fill := i%2 == 1
		if fill {
			doc.SetFillColor(248, 250, 252)
		}
		doc.CellFormat(noColW, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", fill, 0, "")
		for _, c := range spec.cols {
			rawVal := row[c.key]
			var val string
			if rawVal == nil {
				val = "-"
			} else if c.isStatus {
				if int(parseIDFloat(rawVal)) == 1 {
					val = "Aktif"
				} else {
					val = "Tidak Aktif"
				}
			} else {
				val = strings.TrimSpace(fmt.Sprintf("%v", rawVal))
				if val == "" {
					val = "-"
				} else if c.isMoney && !strings.HasPrefix(val, "Rp") {
					val = "Rp " + val
				}
			}
			doc.CellFormat(c.w, 6, truncateStr(val, int(c.w/1.75)), "1", 0, c.align, fill, 0, "")
		}
		doc.Ln(-1)
	}

	// Render TOTAL AKUMULASI footer row summing all numeric columns.
	firstSumIdx := -1
	for idx, c := range spec.cols {
		if c.sumKind != "" {
			firstSumIdx = idx
			break
		}
	}
	if firstSumIdx >= 0 {
		if doc.GetY() > 186 {
			doc.AddPage()
			drawHeader()
		}
		labelW := noColW
		for idx := 0; idx < firstSumIdx; idx++ {
			labelW += spec.cols[idx].w
		}
		doc.SetFont("Arial", "B", 8)
		doc.SetFillColor(232, 240, 254)
		doc.SetTextColor(0, 0, 0)
		doc.CellFormat(labelW, 7, "TOTAL AKUMULASI :", "1", 0, "R", true, 0, "")
		for idx := firstSumIdx; idx < len(spec.cols); idx++ {
			c := spec.cols[idx]
			var txt string
			switch c.sumKind {
			case "int":
				txt = repository.FormatIDNumber(colSums[idx], 0) + c.sumUnit
			case "kg":
				txt = repository.FormatIDNumber(colSums[idx], 2) + c.sumUnit
			case "rp":
				txt = "Rp " + repository.FormatIDNumber(colSums[idx], 0)
			default:
				txt = ""
			}
			doc.CellFormat(c.w, 7, txt, "1", 0, c.align, true, 0, "")
		}
		doc.Ln(-1)
	}

	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return &BuiltReportPDF{
		Filename: fmt.Sprintf("%s_%s.pdf", spec.file, time.Now().Format("20060102")),
		Bytes:    buf.Bytes(),
	}, nil
}

func drawSummaryBox(doc *fpdf.Fpdf, totalW float64, items []summaryItem) {
	if len(items) == 0 {
		return
	}
	colW := totalW / float64(len(items))
	doc.SetFillColor(240, 244, 248)
	doc.SetDrawColor(180, 190, 200)
	doc.SetTextColor(55, 65, 81)
	doc.SetFont("Arial", "B", 8)
	for _, it := range items {
		doc.CellFormat(colW, 5.5, it.Label, "1", 0, "C", true, 0, "")
	}
	doc.Ln(-1)

	doc.SetFillColor(255, 255, 255)
	doc.SetTextColor(17, 24, 39)
	doc.SetFont("Arial", "B", 9.5)
	for _, it := range items {
		doc.CellFormat(colW, 6.5, it.Value, "1", 0, "C", true, 0, "")
	}
	doc.Ln(-1)
	doc.SetDrawColor(0, 0, 0)
	doc.Ln(3)
}

func buildFilterSubtitle(f repository.ReportFilter, rowCount int) string {
	parts := []string{
		fmt.Sprintf("Periode: %s s/d %s", fmtDateID(f.MinDate, "Awal"), fmtDateID(f.MaxDate, "Akhir")),
		"Kecamatan: " + nonEmptyLabel(f.Kecamatan),
	}
	if strings.TrimSpace(f.Kelurahan) != "" {
		parts = append(parts, "Kelurahan: "+strings.TrimSpace(f.Kelurahan))
	}
	if strings.TrimSpace(f.RW) != "" {
		parts = append(parts, "RW: "+strings.TrimSpace(f.RW))
	}
	if strings.TrimSpace(f.Status) != "" {
		st := "Tidak Aktif"
		if strings.TrimSpace(f.Status) == "1" {
			st = "Aktif"
		}
		parts = append(parts, "Status: "+st)
	}
	parts = append(parts, "Tanggal Cetak: "+time.Now().Format("02/01/2006"))
	parts = append(parts, fmt.Sprintf("Baris: %s", repository.FormatIDNumber(float64(rowCount), 0)))
	return strings.Join(parts, "  |  ")
}

func fmtDateID(iso, fallback string) string {
	iso = strings.TrimSpace(iso)
	if iso == "" {
		return fallback
	}
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return t.Format("02/01/2006")
	}
	return iso
}

// parseIDFloat parses both native Go numeric types and Indonesian-formatted strings ("1.234,50", "50.000", "Rp 15.000").
func parseIDFloat(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case uint64:
		return float64(x)
	case uint:
		return float64(x)
	case []byte:
		return parseIDFloatStr(string(x))
	case string:
		return parseIDFloatStr(x)
	default:
		return parseIDFloatStr(fmt.Sprintf("%v", v))
	}
}

func parseIDFloatStr(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return 0
	}
	s = strings.TrimPrefix(s, "Rp")
	s = strings.TrimSuffix(s, "Kg")
	s = strings.TrimSuffix(s, "kg")
	s = strings.TrimSpace(s)
	if strings.Contains(s, ",") {
		// Indonesian format: "." thousands separator, "," decimal separator
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	} else if strings.Count(s, ".") > 1 {
		// Multiple dots -> thousands separators (e.g. "1.250.000")
		s = strings.ReplaceAll(s, ".", "")
	} else if idx := strings.LastIndex(s, "."); idx >= 0 && len(s)-idx-1 == 3 {
		// Single dot followed by exactly 3 digits -> Indonesian thousands separator (e.g. "50.000")
		s = strings.ReplaceAll(s, ".", "")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

func truncateStr(s string, maxLen int) string {
	if maxLen < 4 {
		maxLen = 4
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-3]) + "..."
}

func nonEmptyLabel(s string) string {
	if strings.TrimSpace(s) == "" {
		return "Semua"
	}
	return strings.TrimSpace(s)
}
