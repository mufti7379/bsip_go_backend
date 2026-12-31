package pdf

import (
	"bytes"
	"fmt"
	"time"

	"bsip-backend/internal/repository"

	"github.com/go-pdf/fpdf"
)

type BuiltReportPDF struct {
	Filename string
	Bytes    []byte
}

// RenderJenisSampahPDF renders the synchronous portrait PDF for GET /dashboard/laporan/export_pdf_rekap_sampah.
func RenderJenisSampahPDF(rows []repository.JenisSampahRow, startDate, endDate string) (*BuiltReportPDF, error) {
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetMargins(12, 12, 12)
	doc.AddPage()

	DrawKopSurat(doc)

	doc.SetFont("Arial", "B", 12)
	doc.CellFormat(0, 6.5, "LAPORAN REKAP KATEGORI & JENIS SAMPAH", "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 8.5)
	period := "Semua Periode"
	if startDate != "" || endDate != "" {
		period = fmt.Sprintf("%s s.d. %s", startDate, endDate)
	}
	doc.CellFormat(0, 5, "Periode: "+period+"  |  Tanggal Cetak: "+time.Now().Format("02/01/2006"), "", 1, "C", false, 0, "")
	doc.Ln(3)

	headers := []struct {
		title string
		w     float64
		align string
	}{
		{"No", 10, "C"},
		{"Jenis", 28, "L"},
		{"Tipe", 28, "L"},
		{"Nama Sampah", 56, "L"},
		{"Berat (kg)", 28, "R"},
		{"Est. Nilai (Rp)", 36, "R"},
	}
	doc.SetFillColor(31, 92, 153)
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("Arial", "B", 8.5)
	for _, h := range headers {
		doc.CellFormat(h.w, 7, h.title, "1", 0, h.align, true, 0, "")
	}
	doc.Ln(-1)

	doc.SetTextColor(0, 0, 0)
	doc.SetFont("Arial", "", 8)
	var sumKg, sumNilai float64
	for i, r := range rows {
		sumKg += r.TotalBerat
		sumNilai += r.TotalNilai
		doc.CellFormat(10, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", false, 0, "")
		doc.CellFormat(28, 6, truncateStr(r.JenisSampah, 16), "1", 0, "L", false, 0, "")
		doc.CellFormat(28, 6, truncateStr(r.TipeSampah, 16), "1", 0, "L", false, 0, "")
		doc.CellFormat(56, 6, truncateStr(r.NamaSampah, 34), "1", 0, "L", false, 0, "")
		doc.CellFormat(28, 6, repository.FormatIDNumber(r.TotalBerat, 2), "1", 0, "R", false, 0, "")
		doc.CellFormat(36, 6, repository.FormatIDNumber(r.TotalNilai, 0), "1", 1, "R", false, 0, "")
	}

	doc.SetFont("Arial", "B", 8.5)
	doc.SetFillColor(235, 242, 250)
	doc.CellFormat(122, 7, "TOTAL", "1", 0, "R", true, 0, "")
	doc.CellFormat(28, 7, repository.FormatIDNumber(sumKg, 2), "1", 0, "R", true, 0, "")
	doc.CellFormat(36, 7, repository.FormatIDNumber(sumNilai, 0), "1", 1, "R", true, 0, "")

	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return &BuiltReportPDF{
		Filename: "Laporan_Rekap_Jenis_Sampah_" + time.Now().Format("20060102") + ".pdf",
		Bytes:    buf.Bytes(),
	}, nil
}

// RenderTabularReportPDF renders any of the 6 async queue report types in A4 Landscape pure-Go fpdf.
func RenderTabularReportPDF(reportType string, f repository.ReportFilter, rows []map[string]any) (*BuiltReportPDF, error) {
	type colSpec struct {
		key   string
		title string
		w     float64
		align string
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
				{"tgl_display", "Tanggal", 24, "C"},
				{"nama_bsu", "Nama BSU", 54, "L"},
				{"nama_lapak", "Lapak", 48, "L"},
				{"nama_kelurahan", "Kelurahan", 40, "L"},
				{"koordinator", "PIC", 38, "L"},
				{"total_berat_all", "Berat (kg)", 28, "R"},
				{"total_tabungan_all", "Nilai (Rp)", 34, "R"},
			},
		},
		"rekap_bsu_list": {
			title: "LAPORAN REKAP DAFTAR BSU",
			file:  "Laporan_Rekap_BSU",
			cols: []colSpec{
				{"nama_bsu", "Nama BSU", 62, "L"},
				{"nama_kecamatan", "Kecamatan", 42, "L"},
				{"nama_kelurahan", "Kelurahan", 42, "L"},
				{"nama_rw", "RW", 24, "C"},
				{"is_active", "Aktif", 18, "C"},
				{"jumlah_sesi", "Sesi", 24, "R"},
				{"total_kg", "Total (kg)", 36, "R"},
			},
		},
		"rekap_bsu": {
			title: "LAPORAN REKAP TOTAL BSU PER BULAN",
			file:  "Laporan_Rekap_BSU_Bulanan",
			cols: []colSpec{
				{"nama_bulan", "Bulan", 28, "C"},
				{"tahun", "Tahun", 18, "C"},
				{"nama_bsu", "Nama BSU", 62, "L"},
				{"nama_kelurahan", "Kelurahan", 44, "L"},
				{"jumlah_setor", "Setor", 22, "R"},
				{"total_berat", "Berat (kg)", 34, "R"},
				{"total_tabungan", "Nilai (Rp)", 42, "R"},
			},
		},
		"rekap_item_sampah": {
			title: "LAPORAN REKAP ITEM SAMPAH BSU PER BULAN",
			file:  "Laporan_Rekap_Item_Sampah",
			cols: []colSpec{
				{"nama_bulan", "Bulan", 24, "C"},
				{"nama_bsu", "Nama BSU", 54, "L"},
				{"jenis_sampah", "Jenis", 32, "L"},
				{"tipe_sampah", "Tipe", 32, "L"},
				{"nama_sampah", "Nama Sampah", 56, "L"},
				{"total_berat", "Berat (kg)", 30, "R"},
				{"total_nilai", "Nilai (Rp)", 38, "R"},
			},
		},
		"rekap_rw": {
			title: "LAPORAN REKAP PENYETORAN PER RW",
			file:  "Laporan_Rekap_RW",
			cols: []colSpec{
				{"tgl_penimbangan_fmt", "Tanggal", 28, "C"},
				{"kecamatan", "Kecamatan", 38, "L"},
				{"kelurahan", "Kelurahan", 38, "L"},
				{"nama_rw", "RW", 22, "C"},
				{"nama_bsu", "Nama BSU", 54, "L"},
				{"nama_lapak", "Lapak", 40, "L"},
				{"total_berat", "Berat (kg)", 24, "R"},
				{"total_nilai", "Nilai (Rp)", 28, "R"},
			},
		},
		"rekap_kecamatan": {
			title: "LAPORAN REKAP PERBANDINGAN ANTAR KECAMATAN",
			file:  "Laporan_Rekap_Kecamatan",
			cols: []colSpec{
				{"kecamatan", "Kecamatan", 72, "L"},
				{"jumlah_bsu", "Jumlah BSU", 32, "R"},
				{"jumlah_rw", "Jumlah RW", 32, "R"},
				{"jumlah_setor", "Total Setor", 34, "R"},
				{"total_berat", "Total Berat (kg)", 44, "R"},
				{"total_nilai", "Total Nilai (Rp)", 52, "R"},
			},
		},
	}

	spec, ok := specs[reportType]
	if !ok {
		return nil, fmt.Errorf("unsupported pdf report type: %s", reportType)
	}

	doc := fpdf.New("L", "mm", "A4", "")
	doc.SetMargins(12, 12, 12)
	doc.AddPage()

	DrawKopSurat(doc)

	doc.SetFont("Arial", "B", 12)
	doc.CellFormat(0, 6.5, spec.title, "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 8.5)
	doc.CellFormat(0, 5, fmt.Sprintf("Periode: %s s.d. %s  |  Kecamatan: %s  |  Tanggal Cetak: %s  |  Baris: %d",
		f.MinDate, f.MaxDate, nonEmptyLabel(f.Kecamatan), time.Now().Format("02/01/2006"), len(rows)), "", 1, "C", false, 0, "")
	doc.Ln(3)

	doc.SetFillColor(31, 92, 153)
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("Arial", "B", 8)
	for _, c := range spec.cols {
		doc.CellFormat(c.w, 7, c.title, "1", 0, c.align, true, 0, "")
	}
	doc.Ln(-1)

	doc.SetTextColor(0, 0, 0)
	doc.SetFont("Arial", "", 7.5)
	for _, row := range rows {
		for _, c := range spec.cols {
			val := fmt.Sprintf("%v", row[c.key])
			if row[c.key] == nil {
				val = "-"
			}
			doc.CellFormat(c.w, 6, truncateStr(val, int(c.w/1.7)), "1", 0, c.align, false, 0, "")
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
	if s == "" {
		return "Semua"
	}
	return s
}
