package pdf

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
)

func extractPDFTextStreams(pdfBytes []byte) string {
	var out strings.Builder
	data := pdfBytes
	for {
		idx := bytes.Index(data, []byte("stream\n"))
		if idx < 0 {
			break
		}
		rest := data[idx+len("stream\n"):]
		end := bytes.Index(rest, []byte("endstream"))
		if end < 0 {
			break
		}
		chunk := rest[:end]
		if zr, err := zlib.NewReader(bytes.NewReader(chunk)); err == nil {
			if raw, err := io.ReadAll(zr); err == nil {
				out.Write(raw)
				out.WriteByte('\n')
			}
			_ = zr.Close()
		} else {
			out.Write(chunk)
			out.WriteByte('\n')
		}
		data = rest[end+len("endstream"):]
	}
	return out.String()
}

func TestParseIDFloatAndPDFReportCalculations(t *testing.T) {
	if got := parseIDFloat("1.234,50"); got != 1234.50 {
		t.Fatalf("parseIDFloat(1.234,50) = %v, want 1234.5", got)
	}
	if got := parseIDFloat("50.000"); got != 50000 {
		t.Fatalf("parseIDFloat(50.000) = %v, want 50000", got)
	}
	if got := parseIDFloat("Rp 1.250.000"); got != 1250000 {
		t.Fatalf("parseIDFloat(Rp 1.250.000) = %v, want 1250000", got)
	}

	f := repository.ReportFilter{
		MinDate:   "2026-07-01",
		MaxDate:   "2026-07-31",
		Kecamatan: "Bekasi Selatan",
		Kelurahan: "Kayuringin Jaya",
	}

	rows := []map[string]any{
		{
			"tgl_display": "01/07/2026", "tgl_penimbangan_fmt": "01 Jul 2026",
			"nama_bulan": "Juli", "tahun": 2026,
			"nama_bsu": "BSU Melati", "pic_bsu": "Budi", "koordinator": "Budi",
			"nama_lapak": "Lapak A", "nama_kecamatan": "Bekasi Selatan", "kecamatan": "Bekasi Selatan",
			"nama_kelurahan": "Kayuringin Jaya", "kelurahan": "Kayuringin Jaya", "nama_rw": "001",
			"is_active": 1, "jumlah_sesi": 3, "jumlah_setor": 3, "jumlah_bsu": 2, "jumlah_rw": 4,
			"jenis_sampah": "Anorganik", "tipe_sampah": "Plastik", "nama_sampah": "PET Bening",
			"total_berat_all": "10,50", "total_tabungan_all": "50.000",
			"total_kg": "10,50", "total_berat": "10,50", "total_tabungan": "50.000", "total_nilai": "50.000",
		},
		{
			"tgl_display": "02/07/2026", "tgl_penimbangan_fmt": "02 Jul 2026",
			"nama_bulan": "Juli", "tahun": 2026,
			"nama_bsu": "BSU Mawar", "pic_bsu": "Siti", "koordinator": "Siti",
			"nama_lapak": "Lapak B", "nama_kecamatan": "Bekasi Selatan", "kecamatan": "Bekasi Selatan",
			"nama_kelurahan": "Kayuringin Jaya", "kelurahan": "Kayuringin Jaya", "nama_rw": "002",
			"is_active": 0, "jumlah_sesi": 2, "jumlah_setor": 2, "jumlah_bsu": 1, "jumlah_rw": 2,
			"jenis_sampah": "Organik", "tipe_sampah": "Kompos", "nama_sampah": "Sisa Sayur",
			"total_berat_all": "25,00", "total_tabungan_all": "125.000",
			"total_kg": "25,00", "total_berat": "25,00", "total_tabungan": "125.000", "total_nilai": "125.000",
		},
	}

	for _, rType := range []string{"penyetoran", "rekap_bsu_list", "rekap_bsu", "rekap_item_sampah", "rekap_rw", "rekap_kecamatan"} {
		built, err := RenderTabularReportPDF(rType, f, rows)
		if err != nil {
			t.Fatalf("RenderTabularReportPDF(%s) failed: %v", rType, err)
		}
		txt := extractPDFTextStreams(built.Bytes)
		if !strings.Contains(txt, "TOTAL AKUMULASI") {
			t.Fatalf("PDF %s missing TOTAL AKUMULASI footer", rType)
		}
		if !strings.Contains(txt, "35,50 Kg") {
			t.Fatalf("PDF %s missing calculated weight total 35,50 Kg", rType)
		}
		if rType != "rekap_bsu_list" && !strings.Contains(txt, "Rp 175.000") {
			t.Fatalf("PDF %s missing calculated value total Rp 175.000", rType)
		}
	}
}

func TestRenderBuktiPenyetoranPDFAndMobileAlignment(t *testing.T) {
	lapak := "Lapak Jaya"
	header := &domain.PenimbanganHeader{
		ID:               42,
		IDUser:           7,
		NamaBSU:          "BSU Melati",
		Koordinator:      "Budi Santoso",
		Alamat:           "Jl. Melati No. 12, Bekasi",
		NamaKecamatan:    "Bekasi Selatan",
		NamaKelurahan:    "Kayuringin Jaya",
		TglPenimbangan:   "2026-07-15",
		TotalBeratAll:    15.5,
		TotalTabunganAll: 72500,
		NasabahSetor:     8,
		NamaLapak:        &lapak,
	}
	items := []domain.PenimbanganDetailItem{
		{ID: 1, IDPenimbangan: 42, NamaSampah: "Botol Bersih (PET A)", JenisSampah: "Anorganik", TipeSampah: "Plastik", Berat: 10.5, HargaSaatIni: 5000, SubtotalHarga: 52500},
		{ID: 2, IDPenimbangan: 42, NamaSampah: "Kardus", JenisSampah: "Anorganik", TipeSampah: "Kertas", Berat: 5.0, HargaSaatIni: 4000, SubtotalHarga: 20000},
	}

	// Build a tiny valid PNG to test photo embedding
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	img.Set(1, 1, color.RGBA{R: 31, G: 92, B: 153, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	// 1. Full finance view + valid PNG photo
	built, err := RenderBuktiPenyetoranPDF(header, items, true, pngBuf.Bytes())
	if err != nil {
		t.Fatalf("RenderBuktiPenyetoranPDF(finance+photo) failed: %v", err)
	}
	if !bytes.HasPrefix(built.Bytes, []byte("%PDF-")) {
		t.Fatalf("expected valid PDF header")
	}
	txt := extractPDFTextStreams(built.Bytes)
	for _, want := range []string{
		"BANK SAMPAH INDUK PATRIOT",
		"BUKTI PENYETORAN SAMPAH",
		"No. Transaksi: #42",
		"15/07/2026",
		"BSU Melati",
		"Budi Santoso",
		"Lapak Jaya",
		"TOTAL AKUMULASI :",
		"15,50 Kg",
		"Rp 72.500",
		"Bukti Foto Penimbangan",
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("Bukti Penyetoran PDF missing %q", want)
		}
	}

	// 2. Non-finance view + corrupt photo bytes (must degrade gracefully without failing)
	builtNoFin, err := RenderBuktiPenyetoranPDF(header, items, false, []byte("not-a-valid-image"))
	if err != nil {
		t.Fatalf("RenderBuktiPenyetoranPDF(no-finance+corrupt-photo) failed: %v", err)
	}
	txtNoFin := extractPDFTextStreams(builtNoFin.Bytes)
	if !strings.Contains(txtNoFin, "15,50 Kg") {
		t.Fatalf("non-finance PDF missing weight total")
	}
	if strings.Contains(txtNoFin, "Rp 72.500") {
		t.Fatalf("non-finance PDF must not expose financial totals")
	}

	// 3. Mobile PDF receipt shares the unified format
	mobileDetail := &domain.MobileLaporanDetail{
		ID: 42, Total: 15.5, TotalNilai: 72500,
		Anorganik: map[string]map[string]domain.MobileItemEntry{
			"Plastik": {"Botol Bersih (PET A)": {Berat: 10.5, Harga: 5000}},
			"Kertas":  {"Kardus": {Berat: 5.0, Harga: 4000}},
		},
	}
	mobPDF, err := RenderMobileLaporanPDF(header, mobileDetail)
	if err != nil {
		t.Fatalf("RenderMobileLaporanPDF failed: %v", err)
	}
	mobTxt := extractPDFTextStreams(mobPDF)
	if !strings.Contains(mobTxt, "TOTAL AKUMULASI :") || !strings.Contains(mobTxt, "Rp 72.500") {
		t.Fatalf("mobile PDF missing unified BSIP format totals")
	}
}
