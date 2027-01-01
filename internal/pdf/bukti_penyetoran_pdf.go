package pdf

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"github.com/go-pdf/fpdf"
)

// RenderBuktiPenyetoranPDF builds an A4 portrait PDF receipt for a single penyetoran event
// matching the exact official BSIP PDF styling used across all tabular & jenis sampah PDFs:
// DrawKopSurat letterhead, centered title & metadata subtitle, summary KPI box, structured
// info block, blue header table with striped rows, Indonesian number formatting, TOTAL
// AKUMULASI footer, and optional embedded bukti foto.
func RenderBuktiPenyetoranPDF(
	header *domain.PenimbanganHeader,
	items []domain.PenimbanganDetailItem,
	canSeeFinance bool,
	buktiPhotoBytes []byte,
) (*BuiltReportPDF, error) {
	if header == nil {
		return nil, fmt.Errorf("penyetoran header is nil")
	}

	doc := fpdf.New("P", "mm", "A4", "")
	doc.SetMargins(12, 12, 12)
	doc.SetAutoPageBreak(true, 14)
	doc.AddPage()

	DrawKopSurat(doc)

	const tableW = 186.0

	// Title & subtitle (consistent with RenderJenisSampahPDF & RenderTabularReportPDF)
	doc.SetFont("Arial", "B", 12)
	doc.CellFormat(0, 6.5, "BUKTI PENYETORAN SAMPAH", "", 1, "C", false, 0, "")
	doc.SetFont("Arial", "", 8.5)
	subtitle := fmt.Sprintf(
		"No. Transaksi: #%d  |  Tanggal Penimbangan: %s  |  Tanggal Cetak: %s",
		header.ID,
		fmtDateID(header.TglPenimbangan, "-"),
		time.Now().Format("02/01/2006"),
	)
	doc.CellFormat(0, 5, subtitle, "", 1, "C", false, 0, "")
	doc.Ln(2)

	// Calculate totals from detail items if present, falling back to header totals.
	var sumKg, sumNilai float64
	if len(items) > 0 {
		for _, it := range items {
			sumKg += it.Berat
			sub := it.SubtotalHarga
			if sub == 0 && it.Berat > 0 && it.HargaSaatIni > 0 {
				sub = it.Berat * float64(it.HargaSaatIni)
			}
			sumNilai += sub
		}
	} else {
		sumKg = header.TotalBeratAll
		sumNilai = header.TotalTabunganAll
	}

	summaryCards := []summaryItem{
		{Label: "Total Item Sampah", Value: repository.FormatIDNumber(float64(len(items)), 0) + " item"},
		{Label: "Nasabah Setor", Value: repository.FormatIDNumber(float64(header.NasabahSetor), 0) + " orang"},
		{Label: "Total Berat", Value: repository.FormatIDNumber(sumKg, 2) + " Kg"},
	}
	if canSeeFinance {
		summaryCards = append(summaryCards, summaryItem{
			Label: "Total Tabungan",
			Value: "Rp " + repository.FormatIDNumber(sumNilai, 0),
		})
	}
	drawSummaryBox(doc, tableW, summaryCards)

	// Structured metadata block (2 columns side-by-side + full-width Alamat)
	lapakName := "-"
	if header.NamaLapak != nil && strings.TrimSpace(*header.NamaLapak) != "" {
		lapakName = strings.TrimSpace(*header.NamaLapak)
	}
	wilayah := buildWilayahLabel(header.NamaKelurahan, header.NamaKecamatan)
	koordinator := nonEmptyDash(header.Koordinator)
	alamat := nonEmptyDash(header.Alamat)

	drawMetaPair := func(l1, v1, l2, v2 string) {
		doc.SetDrawColor(210, 218, 226)
		doc.SetFillColor(248, 250, 252)
		doc.SetTextColor(55, 65, 81)
		doc.SetFont("Arial", "B", 8)
		doc.CellFormat(30, 6, l1, "1", 0, "L", true, 0, "")
		doc.SetTextColor(17, 24, 39)
		doc.SetFont("Arial", "", 8)
		doc.CellFormat(63, 6, truncateStr(v1, 36), "1", 0, "L", false, 0, "")

		doc.SetTextColor(55, 65, 81)
		doc.SetFont("Arial", "B", 8)
		doc.CellFormat(30, 6, l2, "1", 0, "L", true, 0, "")
		doc.SetTextColor(17, 24, 39)
		doc.SetFont("Arial", "", 8)
		doc.CellFormat(63, 6, truncateStr(v2, 36), "1", 1, "L", false, 0, "")
	}
	drawMetaPair("Bank Sampah", nonEmptyDash(header.NamaBSU), "Lapak Tujuan", lapakName)
	drawMetaPair("Wilayah", wilayah, "PIC BSU", koordinator)

	// Full-width Alamat row
	doc.SetDrawColor(210, 218, 226)
	doc.SetFillColor(248, 250, 252)
	doc.SetTextColor(55, 65, 81)
	doc.SetFont("Arial", "B", 8)
	doc.CellFormat(30, 6, "Alamat BSU", "1", 0, "L", true, 0, "")
	doc.SetTextColor(17, 24, 39)
	doc.SetFont("Arial", "", 8)
	doc.CellFormat(156, 6, truncateStr(alamat, 94), "1", 1, "L", false, 0, "")
	doc.SetDrawColor(0, 0, 0)
	doc.Ln(3)

	// Detail items table (identical header & zebra style to RenderJenisSampahPDF)
	type colDef struct {
		title string
		w     float64
		align string
	}
	var cols []colDef
	if canSeeFinance {
		cols = []colDef{
			{"No", 10, "C"},
			{"Kategori / Tipe", 42, "L"},
			{"Nama Sampah", 54, "L"},
			{"Berat (Kg)", 24, "R"},
			{"Harga/Kg (Rp)", 26, "R"},
			{"Subtotal (Rp)", 30, "R"},
		}
	} else {
		cols = []colDef{
			{"No", 10, "C"},
			{"Kategori / Tipe", 58, "L"},
			{"Nama Sampah", 86, "L"},
			{"Berat (Kg)", 32, "R"},
		}
	}

	drawHeader := func() {
		doc.SetFillColor(31, 92, 153)
		doc.SetTextColor(255, 255, 255)
		doc.SetFont("Arial", "B", 8.5)
		for _, c := range cols {
			doc.CellFormat(c.w, 7, c.title, "1", 0, c.align, true, 0, "")
		}
		doc.Ln(-1)
		doc.SetTextColor(0, 0, 0)
		doc.SetFont("Arial", "", 8)
	}
	drawHeader()

	if len(items) == 0 {
		doc.SetTextColor(100, 110, 120)
		doc.CellFormat(tableW, 8, "Tidak ada rincian item sampah.", "1", 1, "C", false, 0, "")
		doc.SetTextColor(0, 0, 0)
	} else {
		for i, it := range items {
			if doc.GetY() > 268 {
				doc.AddPage()
				drawHeader()
			}
			fill := i%2 == 1
			if fill {
				doc.SetFillColor(248, 250, 252)
			}
			catLabel := formatKategoriTipe(it.JenisSampah, it.TipeSampah)
			sub := it.SubtotalHarga
			if sub == 0 && it.Berat > 0 && it.HargaSaatIni > 0 {
				sub = it.Berat * float64(it.HargaSaatIni)
			}

			doc.CellFormat(cols[0].w, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", fill, 0, "")
			doc.CellFormat(cols[1].w, 6, truncateStr(catLabel, int(cols[1].w/1.75)), "1", 0, "L", fill, 0, "")
			doc.CellFormat(cols[2].w, 6, truncateStr(nonEmptyDash(it.NamaSampah), int(cols[2].w/1.75)), "1", 0, "L", fill, 0, "")
			if canSeeFinance {
				doc.CellFormat(cols[3].w, 6, repository.FormatIDNumber(it.Berat, 2), "1", 0, "R", fill, 0, "")
				doc.CellFormat(cols[4].w, 6, "Rp "+repository.FormatIDNumber(float64(it.HargaSaatIni), 0), "1", 0, "R", fill, 0, "")
				doc.CellFormat(cols[5].w, 6, "Rp "+repository.FormatIDNumber(sub, 0), "1", 1, "R", fill, 0, "")
			} else {
				doc.CellFormat(cols[3].w, 6, repository.FormatIDNumber(it.Berat, 2), "1", 1, "R", fill, 0, "")
			}
		}
	}

	// TOTAL AKUMULASI footer row
	if doc.GetY() > 270 {
		doc.AddPage()
		drawHeader()
	}
	doc.SetFont("Arial", "B", 8.5)
	doc.SetFillColor(232, 240, 254)
	doc.SetTextColor(0, 0, 0)
	if canSeeFinance {
		doc.CellFormat(cols[0].w+cols[1].w+cols[2].w, 7, "TOTAL AKUMULASI :", "1", 0, "R", true, 0, "")
		doc.CellFormat(cols[3].w, 7, repository.FormatIDNumber(sumKg, 2)+" Kg", "1", 0, "R", true, 0, "")
		doc.CellFormat(cols[4].w, 7, "", "1", 0, "R", true, 0, "")
		doc.CellFormat(cols[5].w, 7, "Rp "+repository.FormatIDNumber(sumNilai, 0), "1", 1, "R", true, 0, "")
	} else {
		doc.CellFormat(cols[0].w+cols[1].w+cols[2].w, 7, "TOTAL AKUMULASI :", "1", 0, "R", true, 0, "")
		doc.CellFormat(cols[3].w, 7, repository.FormatIDNumber(sumKg, 2)+" Kg", "1", 1, "R", true, 0, "")
	}

	// Optional embedded Bukti Foto (safe decode & proportional scaling)
	embedBuktiPhoto(doc, buktiPhotoBytes, header.ID, tableW)

	// Electronic document footnote
	doc.Ln(4)
	if doc.GetY() > 278 {
		doc.AddPage()
	}
	doc.SetTextColor(110, 118, 128)
	doc.SetFont("Arial", "I", 7.5)
	doc.CellFormat(0, 4.5, "Dokumen ini dicetak secara elektronik melalui Sistem Bank Sampah Induk Patriot (BSIP).", "", 1, "L", false, 0, "")
	doc.SetTextColor(0, 0, 0)

	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, err
	}
	return &BuiltReportPDF{
		Filename: fmt.Sprintf("Bukti_Penyetoran_%d_%s.pdf", header.ID, time.Now().Format("20060102")),
		Bytes:    buf.Bytes(),
	}, nil
}

func embedBuktiPhoto(doc *fpdf.Fpdf, raw []byte, txID int64, tableW float64) {
	if len(raw) == 0 {
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return
	}

	// Normalize to standard baseline JPEG so progressive JPEGs, CMYK, or interlaced PNGs
	// never trigger fpdf decode errors.
	var norm bytes.Buffer
	if err := jpeg.Encode(&norm, img, &jpeg.Options{Quality: 85}); err != nil {
		return
	}

	const maxW = 105.0
	const maxH = 66.0
	ratio := float64(w) / float64(h)
	drawW := maxW
	drawH := drawW / ratio
	if drawH > maxH {
		drawH = maxH
		drawW = drawH * ratio
	}

	// Ensure section heading + image fit cleanly on current page
	if doc.GetY()+drawH+16 > 278 {
		doc.AddPage()
	}

	doc.Ln(4)
	doc.SetFont("Arial", "B", 8.5)
	doc.SetTextColor(55, 65, 81)
	doc.CellFormat(0, 5.5, "Bukti Foto Penimbangan", "", 1, "L", false, 0, "")

	leftM, _, _, _ := doc.GetMargins()
	imgX := leftM + (tableW-drawW)/2
	imgY := doc.GetY() + 1.5

	key := fmt.Sprintf("bukti_foto_%d", txID)
	opt := fpdf.ImageOptions{ImageType: "JPG", ReadDpi: true}
	doc.RegisterImageOptionsReader(key, opt, bytes.NewReader(norm.Bytes()))
	doc.SetDrawColor(200, 208, 216)
	doc.Rect(imgX-1, imgY-1, drawW+2, drawH+2, "D")
	doc.ImageOptions(key, imgX, imgY, drawW, drawH, false, opt, 0, "")
	doc.SetDrawColor(0, 0, 0)
	doc.SetTextColor(0, 0, 0)
	doc.SetY(imgY + drawH + 3)
}

func formatKategoriTipe(jenis, tipe string) string {
	j := strings.TrimSpace(jenis)
	t := strings.TrimSpace(tipe)
	if j == "" && t == "" {
		return "-"
	}
	if strings.EqualFold(t, "Residu") || strings.EqualFold(t, "B3") {
		return t
	}
	if j == "" {
		return t
	}
	if t == "" || strings.EqualFold(j, t) {
		return j
	}
	return j + " - " + t
}

func buildWilayahLabel(kel, kec string) string {
	kel = strings.TrimSpace(kel)
	kec = strings.TrimSpace(kec)
	switch {
	case kel != "" && kec != "":
		return kel + ", " + kec
	case kel != "":
		return kel
	case kec != "":
		return kec
	default:
		return "-"
	}
}

func nonEmptyDash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	return s
}
