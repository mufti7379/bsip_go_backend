package excel

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"bsip-backend/internal/domain"

	"github.com/xuri/excelize/v2"
)

var nonAlnumRe = regexp.MustCompile(`[^A-Za-z0-9]`)

func sanitizeRangeName(s string) string {
	return nonAlnumRe.ReplaceAllString(strings.TrimSpace(s), "_")
}

func buildSimpleTemplate(sheetTitle string, headers []string, example []any) (*excelize.File, error) {
	f := excelize.NewFile()
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetTitle)

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"2E75B6"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})

	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s1", col)
		_ = f.SetCellValue(sheetTitle, cell, h)
		_ = f.SetCellStyle(sheetTitle, cell, cell, headerStyle)
		_ = f.SetColWidth(sheetTitle, col, col, 22)
	}
	for i, v := range example {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheetTitle, fmt.Sprintf("%s2", col), v)
	}

	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	_ = f.SetCellValue(sheetTitle, "A3", "*** Isi data mulai baris ke-2, hapus baris contoh di atas jika perlu. Baris ke-1 adalah header, jangan dihapus. ***")
	_ = f.MergeCell(sheetTitle, "A3", lastCol+"3")
	return f, nil
}

func fileToBytes(f *excelize.File) ([]byte, error) {
	defer f.Close()
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func BuildTemplateBSU(kecamatanList []string, kelurahanByKec map[string][]string) ([]byte, error) {
	firstKec := ""
	firstKel := ""
	if len(kecamatanList) > 0 {
		firstKec = kecamatanList[0]
		if list := kelurahanByKec[firstKec]; len(list) > 0 {
			firstKel = list[0]
		}
	}

	headers := []string{
		"Nama BSU *", "Email BSU *", "Nama PIC", "Alamat",
		"Jumlah Nasabah", "Hari Buka", "Hari Tutup",
		"Jam Buka (HH:MM)", "Jam Tutup (HH:MM)", "Password *",
		"Kecamatan", "Kelurahan", "Nama RW (opsional)",
		"Latitude *", "Longitude *",
	}
	example := []any{
		"BSU Melati", "bsu.melati@email.com", "Budi Santoso",
		"Jl. Melati No. 1, Bekasi", 50, "Senin", "Sabtu",
		"08:00", "16:00", "rahasia123",
		firstKec, firstKel, "RW 05",
		-6.234900, 106.989600,
	}

	f, err := buildSimpleTemplate("Template BSU", headers, example)
	if err != nil {
		return nil, err
	}

	// Sheet 2: REF_WILAYAH + Named Ranges
	_, _ = f.NewSheet("REF_WILAYAH")
	for ci, kec := range kecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_WILAYAH", col+"1", kec)
		kelList := kelurahanByKec[kec]
		for ri, kel := range kelList {
			_ = f.SetCellValue("REF_WILAYAH", fmt.Sprintf("%s%d", col, ri+2), kel)
		}
		if len(kelList) > 0 {
			_ = f.SetDefinedName(&excelize.DefinedName{
				Name:     sanitizeRangeName(kec),
				RefersTo: fmt.Sprintf("REF_WILAYAH!$%s$2:$%s$%d", col, col, len(kelList)+1),
			})
		}
	}

	if len(kecamatanList) > 0 {
		dv := excelize.NewDataValidation(true)
		dv.Sqref = "K2:K200"
		_ = dv.SetDropList(kecamatanList)
		_ = f.AddDataValidation("Template BSU", dv)
	}
	f.SetActiveSheet(0)
	return fileToBytes(f)
}

func BuildTemplateKoorlap() ([]byte, error) {
	f, err := buildSimpleTemplate("Template Koorlap",
		[]string{"Nama Korlap *", "Nama Kecamatan", "Nama Kelurahan"},
		[]any{"Agus Budiman", "Bekasi Barat", "Jaka Sampurna"})
	if err != nil {
		return nil, err
	}
	return fileToBytes(f)
}

func BuildTemplatePengurus() ([]byte, error) {
	f, err := buildSimpleTemplate("Template Pengurus",
		[]string{"NIP", "Nama Pengurus *", "Jabatan"},
		[]any{"19850101", "Siti Rahmawati", "Koordinator Wilayah"})
	if err != nil {
		return nil, err
	}
	return fileToBytes(f)
}

func BuildTemplateLapak(kecamatanList []string) ([]byte, error) {
	f, err := buildSimpleTemplate("Template Lapak",
		[]string{"Nama Lapak *", "Alamat Lapak", "Domisili (Kecamatan) *", "Tipe *"},
		[]any{"Lapak Maju Jaya", "Jl. Melati No. 1", "Bekasi Barat", "BSIP"})
	if err != nil {
		return nil, err
	}
	if len(kecamatanList) > 0 {
		dv := excelize.NewDataValidation(true)
		dv.Sqref = "C2:C200"
		_ = dv.SetDropList(kecamatanList)
		_ = f.AddDataValidation("Template Lapak", dv)
	}
	dvTipe := excelize.NewDataValidation(true)
	dvTipe.Sqref = "D2:D200"
	_ = dvTipe.SetDropList([]string{"BSIP", "Non-BSIP"})
	_ = f.AddDataValidation("Template Lapak", dvTipe)
	return fileToBytes(f)
}

func BuildTemplateUser(roles []domain.Role) ([]byte, error) {
	f, err := buildSimpleTemplate("Data User",
		[]string{
			"email *", "password *", "nama_lengkap", "jabatan",
			"role_id *", "is_active (1=aktif / 0=nonaktif)",
			"is_temp_password (1=ya / 0=tidak)",
			"temp_password_expired_at (YYYY-MM-DD HH:MM:SS, opsional)",
		},
		[]any{"user@email.com", "password123", "Budi Santoso", "Operator BSU", 2, 1, 0, ""})
	if err != nil {
		return nil, err
	}

	_, _ = f.NewSheet("REF_ROLE")
	_ = f.SetCellValue("REF_ROLE", "A1", "role_id")
	_ = f.SetCellValue("REF_ROLE", "B1", "Nama Role")
	for i, r := range roles {
		_ = f.SetCellValue("REF_ROLE", fmt.Sprintf("A%d", i+2), r.ID)
		_ = f.SetCellValue("REF_ROLE", fmt.Sprintf("B%d", i+2), r.Role)
	}
	f.SetActiveSheet(0)
	return fileToBytes(f)
}

type PenyetoranTemplateData struct {
	KecamatanList  []string
	KelurahanByKec map[string][]string
	LapakList      []domain.Lapak
	BSUList        []domain.BSUDetail
	ProdukList     []domain.Produk
}

// BuildTemplatePenyetoran creates the full 9-sheet workbook matching CI4 Import::templatePenyetoran:
// Data Setoran, REF_LAPAK, REF_BSU, REF_PRODUK, REF_LAPAK_KEC, REF_KEL_KEC, REF_BSU_WIL, REF_TIPE_JENIS, REF_PRODUK_JT.
func BuildTemplatePenyetoran(d PenyetoranTemplateData) ([]byte, error) {
	f := excelize.NewFile()
	_ = f.SetSheetName(f.GetSheetName(0), "Data Setoran")

	headers := []string{
		"Kecamatan *", "Nama Lapak *", "ID Lapak (otomatis)",
		"Kelurahan (BSU) *", "Nama BSU *", "ID BSU (otomatis)",
		"Tanggal * (YYYY-MM-DD)", "Nasabah Setor (orang)",
		"Jenis Sampah *", "Tipe Sampah *", "Nama Produk *", "ID Produk (otomatis)",
		"Berat (Kg) *", "Harga/Kg (Rp, opsional)",
	}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue("Data Setoran", col+"1", h)
		_ = f.SetColWidth("Data Setoran", col, col, 20)
	}

	// Sheet 2: REF_LAPAK
	_, _ = f.NewSheet("REF_LAPAK")
	_ = f.SetSheetRow("REF_LAPAK", "A1", &[]any{"Nama Lapak", "ID Lapak", "Tipe", "Kecamatan"})
	lapakByKec := make(map[string][]string)
	for i, l := range d.LapakList {
		_ = f.SetSheetRow("REF_LAPAK", fmt.Sprintf("A%d", i+2), &[]any{l.NamaLapak, l.ID, l.TipeLapak, l.Domisili})
		if l.Domisili != "" {
			lapakByKec[l.Domisili] = append(lapakByKec[l.Domisili], l.NamaLapak)
		}
	}

	// Sheet 3: REF_BSU
	_, _ = f.NewSheet("REF_BSU")
	_ = f.SetSheetRow("REF_BSU", "A1", &[]any{"Nama BSU", "ID BSU", "Kelurahan", "Kecamatan"})
	bsuByKecKel := make(map[string][]string)
	for i, b := range d.BSUList {
		_ = f.SetSheetRow("REF_BSU", fmt.Sprintf("A%d", i+2), &[]any{b.NamaBSU, b.ID, b.NamaKelurahan, b.NamaKecamatan})
		if b.NamaKecamatan != "" && b.NamaKelurahan != "" {
			key := b.NamaKecamatan + "||" + b.NamaKelurahan
			bsuByKecKel[key] = append(bsuByKecKel[key], b.NamaBSU)
		}
	}

	// Sheet 4: REF_PRODUK
	_, _ = f.NewSheet("REF_PRODUK")
	_ = f.SetSheetRow("REF_PRODUK", "A1", &[]any{"Nama Sampah", "ID Produk", "Jenis", "Tipe"})
	var jenisList []string
	jenisSeen := make(map[string]bool)
	tipeByJenis := make(map[string][]string)
	tipeSeen := make(map[string]bool)
	produkByJT := make(map[string][]string)
	for i, p := range d.ProdukList {
		_ = f.SetSheetRow("REF_PRODUK", fmt.Sprintf("A%d", i+2), &[]any{p.NamaSampah, p.ID, p.JenisSampah, p.TipeSampah})
		if p.JenisSampah != "" && !jenisSeen[p.JenisSampah] {
			jenisSeen[p.JenisSampah] = true
			jenisList = append(jenisList, p.JenisSampah)
		}
		if p.JenisSampah != "" && p.TipeSampah != "" {
			tk := p.JenisSampah + "||" + p.TipeSampah
			if !tipeSeen[tk] {
				tipeSeen[tk] = true
				tipeByJenis[p.JenisSampah] = append(tipeByJenis[p.JenisSampah], p.TipeSampah)
			}
			produkByJT[tk] = append(produkByJT[tk], p.NamaSampah)
		}
	}

	// Sheet 5: REF_LAPAK_KEC
	_, _ = f.NewSheet("REF_LAPAK_KEC")
	for ci, kec := range d.KecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_LAPAK_KEC", col+"1", kec)
		list := lapakByKec[kec]
		for ri, name := range list {
			_ = f.SetCellValue("REF_LAPAK_KEC", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		if len(list) > 0 {
			_ = f.SetDefinedName(&excelize.DefinedName{
				Name:     "LAPAK_" + sanitizeRangeName(kec),
				RefersTo: fmt.Sprintf("REF_LAPAK_KEC!$%s$2:$%s$%d", col, col, len(list)+1),
			})
		}
	}

	// Sheet 6: REF_KEL_KEC
	_, _ = f.NewSheet("REF_KEL_KEC")
	for ci, kec := range d.KecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_KEL_KEC", col+"1", kec)
		list := d.KelurahanByKec[kec]
		for ri, name := range list {
			_ = f.SetCellValue("REF_KEL_KEC", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		if len(list) > 0 {
			_ = f.SetDefinedName(&excelize.DefinedName{
				Name:     "KEL_" + sanitizeRangeName(kec),
				RefersTo: fmt.Sprintf("REF_KEL_KEC!$%s$2:$%s$%d", col, col, len(list)+1),
			})
		}
	}

	// Sheet 7: REF_BSU_WIL
	_, _ = f.NewSheet("REF_BSU_WIL")
	ci := 0
	for key, list := range bsuByKecKel {
		parts := strings.SplitN(key, "||", 2)
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_BSU_WIL", col+"1", parts[0]+" - "+parts[1])
		for ri, name := range list {
			_ = f.SetCellValue("REF_BSU_WIL", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		_ = f.SetDefinedName(&excelize.DefinedName{
			Name:     "BSU_" + sanitizeRangeName(parts[0]) + "__" + sanitizeRangeName(parts[1]),
			RefersTo: fmt.Sprintf("REF_BSU_WIL!$%s$2:$%s$%d", col, col, len(list)+1),
		})
		ci++
	}

	// Sheet 8: REF_TIPE_JENIS
	_, _ = f.NewSheet("REF_TIPE_JENIS")
	for i, j := range jenisList {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue("REF_TIPE_JENIS", col+"1", j)
		list := tipeByJenis[j]
		for ri, t := range list {
			_ = f.SetCellValue("REF_TIPE_JENIS", fmt.Sprintf("%s%d", col, ri+2), t)
		}
		if len(list) > 0 {
			_ = f.SetDefinedName(&excelize.DefinedName{
				Name:     "TIPE_" + sanitizeRangeName(j),
				RefersTo: fmt.Sprintf("REF_TIPE_JENIS!$%s$2:$%s$%d", col, col, len(list)+1),
			})
		}
	}

	// Sheet 9: REF_PRODUK_JT
	_, _ = f.NewSheet("REF_PRODUK_JT")
	ci = 0
	for key, list := range produkByJT {
		parts := strings.SplitN(key, "||", 2)
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_PRODUK_JT", col+"1", parts[0]+" - "+parts[1])
		for ri, name := range list {
			_ = f.SetCellValue("REF_PRODUK_JT", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		_ = f.SetDefinedName(&excelize.DefinedName{
			Name:     "PRODUK_" + sanitizeRangeName(parts[0]) + "__" + sanitizeRangeName(parts[1]),
			RefersTo: fmt.Sprintf("REF_PRODUK_JT!$%s$2:$%s$%d", col, col, len(list)+1),
		})
		ci++
	}

	if len(d.KecamatanList) > 0 {
		dv := excelize.NewDataValidation(true)
		dv.Sqref = "A2:A200"
		_ = dv.SetDropList(d.KecamatanList)
		_ = f.AddDataValidation("Data Setoran", dv)
	}
	if len(jenisList) > 0 {
		dv := excelize.NewDataValidation(true)
		dv.Sqref = "I2:I200"
		_ = dv.SetDropList(jenisList)
		_ = f.AddDataValidation("Data Setoran", dv)
	}

	f.SetActiveSheet(0)
	return fileToBytes(f)
}
