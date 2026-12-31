package pdf

import (
	"bytes"
	"fmt"
	"sort"

	"bsip-backend/internal/domain"

	"github.com/go-pdf/fpdf"
)

// RenderMobileLaporanPDF builds the A4 portrait PDF receipt for GET /api/laporan/:id/pdf
// using pure-Go fpdf (zero browser / Dompdf memory overhead).
func RenderMobileLaporanPDF(header *domain.PenimbanganHeader, detail *domain.MobileLaporanDetail) ([]byte, error) {
	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetMargins(14, 14, 14)
	doc.AddPage()

	DrawKopSurat(doc)

	// Title
	doc.SetFont("Arial", "B", 12.5)
	doc.CellFormat(0, 7, "BUKTI PENIMBANGAN SAMPAH", "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 9.5)
	doc.CellFormat(0, 5.5, fmt.Sprintf("No. Transaksi: #%d  |  Tanggal: %s", header.ID, header.TglPenimbangan), "", 1, "C", false, 0, "")
	doc.Ln(4)

	// Metadata block
	lapakName := "-"
	if header.NamaLapak != nil && *header.NamaLapak != "" {
		lapakName = *header.NamaLapak
	}
	writeMeta := func(label, val string) {
		doc.SetFont("Arial", "B", 9)
		doc.CellFormat(42, 6, label, "", 0, "L", false, 0, "")
		doc.SetFont("Arial", "", 9)
		doc.CellFormat(0, 6, ": "+val, "", 1, "L", false, 0, "")
	}
	writeMeta("Nama BSU", header.NamaBSU)
	writeMeta("Wilayah", fmt.Sprintf("%s, %s", header.NamaKelurahan, header.NamaKecamatan))
	writeMeta("Alamat", header.Alamat)
	writeMeta("Lapak Tujuan", lapakName)
	writeMeta("Nasabah Setor", fmt.Sprintf("%d orang", header.NasabahSetor))
	doc.Ln(3)

	// Table header
	doc.SetFillColor(31, 92, 153)
	doc.SetTextColor(255, 255, 255)
	doc.SetFont("Arial", "B", 9)
	doc.CellFormat(32, 7, "Kategori", "1", 0, "L", true, 0, "")
	doc.CellFormat(68, 7, "Nama Sampah", "1", 0, "L", true, 0, "")
	doc.CellFormat(24, 7, "Berat (kg)", "1", 0, "R", true, 0, "")
	doc.CellFormat(28, 7, "Harga (Rp)", "1", 0, "R", true, 0, "")
	doc.CellFormat(30, 7, "Subtotal (Rp)", "1", 1, "R", true, 0, "")

	doc.SetTextColor(0, 0, 0)
	doc.SetFont("Arial", "", 8.5)

	writeRow := func(cat, name string, berat, harga float64) {
		sub := berat * harga
		doc.CellFormat(32, 6, cat, "1", 0, "L", false, 0, "")
		doc.CellFormat(68, 6, name, "1", 0, "L", false, 0, "")
		doc.CellFormat(24, 6, fmt.Sprintf("%.2f", berat), "1", 0, "R", false, 0, "")
		doc.CellFormat(28, 6, fmt.Sprintf("%.0f", harga), "1", 0, "R", false, 0, "")
		doc.CellFormat(30, 6, fmt.Sprintf("%.0f", sub), "1", 1, "R", false, 0, "")
	}

	orgKeys := make([]string, 0, len(detail.Organik))
	for k := range detail.Organik {
		orgKeys = append(orgKeys, k)
	}
	sort.Strings(orgKeys)
	for _, k := range orgKeys {
		e := detail.Organik[k]
		writeRow("Organik", k, e.Berat, e.Harga)
	}

	anorgCats := make([]string, 0, len(detail.Anorganik))
	for c := range detail.Anorganik {
		anorgCats = append(anorgCats, c)
	}
	sort.Strings(anorgCats)
	for _, cat := range anorgCats {
		items := detail.Anorganik[cat]
		names := make([]string, 0, len(items))
		for n := range items {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			e := items[n]
			writeRow("Anorganik - "+cat, n, e.Berat, e.Harga)
		}
	}

	// Summary footer row
	doc.SetFont("Arial", "B", 9)
	doc.SetFillColor(235, 242, 250)
	doc.CellFormat(100, 7, "TOTAL", "1", 0, "R", true, 0, "")
	doc.CellFormat(24, 7, fmt.Sprintf("%.2f", detail.Total), "1", 0, "R", true, 0, "")
	doc.CellFormat(28, 7, "", "1", 0, "R", true, 0, "")
	doc.CellFormat(30, 7, fmt.Sprintf("%.0f", detail.TotalNilai), "1", 1, "R", true, 0, "")

	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
