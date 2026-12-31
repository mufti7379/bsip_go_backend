package pdf

import (
	"bytes"
	_ "embed"

	"github.com/go-pdf/fpdf"
)

//go:embed assets/logo_bsip.png
var logoBSIPPNG []byte

const (
	BSIPInstansi = "BANK SAMPAH INDUK PATRIOT"
	BSIPAlamat   = "Jl. Parpostel Raya Gg. H Bosan Jatiasih, Kec. Jatiasih, Kota Bekasi, Jawa Barat 17423"
	BSIPKontak   = "Telp: 0851-1981-1299  |  Email: sekretariatbsipatriot@gmail.com"
)

// DrawKopSurat renders the official BSIP letterhead (embedded logo + institution name +
// Bekasi address & contact + bottom separator line), matching CI4 PDF exports across
// both Portrait (A4) and Landscape (A4) layouts.
func DrawKopSurat(doc *fpdf.Fpdf) {
	leftM, _, rightM, _ := doc.GetMargins()
	pageW, _ := doc.GetPageSize()
	startY := doc.GetY()

	// Logo BSIP (812x307 aspect ratio -> ~38mm x 14.4mm)
	const logoH = 14.4
	const logoW = 38.0
	if len(logoBSIPPNG) > 0 {
		opt := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
		doc.RegisterImageOptionsReader("logo_bsip", opt, bytes.NewReader(logoBSIPPNG))
		doc.ImageOptions("logo_bsip", leftM, startY, logoW, logoH, false, opt, 0, "")
	}

	// Nama Instansi & Alamat di sebelah kanan logo
	textX := leftM + logoW + 4.0
	textW := pageW - rightM - textX

	doc.SetTextColor(20, 20, 20)
	doc.SetXY(textX, startY+0.8)
	doc.SetFont("Arial", "B", 13)
	doc.CellFormat(textW, 5.8, BSIPInstansi, "", 1, "L", false, 0, "")

	doc.SetTextColor(68, 68, 68)
	doc.SetX(textX)
	doc.SetFont("Arial", "", 8.2)
	doc.CellFormat(textW, 4.2, BSIPAlamat, "", 1, "L", false, 0, "")

	doc.SetX(textX)
	doc.CellFormat(textW, 4.2, BSIPKontak, "", 1, "L", false, 0, "")

	// Garis bawah kop surat (border-bottom: 2px solid #000 seperti CI4)
	lineY := startY + logoH + 2.5
	doc.SetDrawColor(0, 0, 0)
	doc.SetLineWidth(0.6)
	doc.Line(leftM, lineY, pageW-rightM, lineY)
	doc.SetLineWidth(0.2)

	doc.SetTextColor(0, 0, 0)
	doc.SetXY(leftM, lineY+4.0)
}
