package excel

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"bsip-backend/internal/domain"

	"github.com/xuri/excelize/v2"
)

var nonAlnumRe = regexp.MustCompile(`[^A-Za-z0-9]`)

func sanitizeRangeName(s string) string {
	return nonAlnumRe.ReplaceAllString(strings.TrimSpace(s), "_")
}

func makeHeaderStyle(f *excelize.File, bgRGB, fontRGB string, centered bool) int {
	align := "left"
	if centered {
		align = "center"
	}
	id, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: fontRGB},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{bgRGB}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: align, Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "BBBBBB", Style: 1},
			{Type: "right", Color: "BBBBBB", Style: 1},
			{Type: "top", Color: "BBBBBB", Style: 1},
			{Type: "bottom", Color: "BBBBBB", Style: 1},
		},
	})
	return id
}

func makeNoteStyle(f *excelize.File) int {
	id, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Italic: true, Color: "666666"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"FFF9C4"}, Pattern: 1},
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "center"},
	})
	return id
}

func buildSimpleTemplate(sheetTitle string, headers []string, example []any) (*excelize.File, error) {
	f := excelize.NewFile()
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetTitle)

	headerStyle := makeHeaderStyle(f, "2E75B6", "FFFFFF", true)
	noteStyle := makeNoteStyle(f)

	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		cell := fmt.Sprintf("%s1", col)
		_ = f.SetCellValue(sheetTitle, cell, h)
		_ = f.SetCellStyle(sheetTitle, cell, cell, headerStyle)
		w := float64(len(h) + 6)
		if w < 18 {
			w = 18
		}
		_ = f.SetColWidth(sheetTitle, col, col, w)
	}
	for i, v := range example {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheetTitle, fmt.Sprintf("%s2", col), v)
	}

	lastCol, _ := excelize.ColumnNumberToName(len(headers))
	_ = f.SetCellValue(sheetTitle, "A3", "*** Isi data mulai baris ke-2, hapus baris contoh di atas jika perlu. Baris ke-1 adalah header, jangan dihapus. ***")
	_ = f.SetCellStyle(sheetTitle, "A3", lastCol+"3", noteStyle)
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

// BuildTemplateBSU builds template_import_bsu.xlsx matching CI4 Import::templateBsu
// with REF_WILAYAH named ranges, Kecamatan dropdown (K2:K200), and dependent Kelurahan INDIRECT dropdown (L2:L200).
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
	refHeadStyle := makeHeaderStyle(f, "D0E4FF", "000000", false)
	for ci, kec := range kecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_WILAYAH", col+"1", kec)
		_ = f.SetCellStyle("REF_WILAYAH", col+"1", col+"1", refHeadStyle)
		_ = f.SetColWidth("REF_WILAYAH", col, col, 22)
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

	// Dropdown Kecamatan pada kolom K (baris 2-200) merujuk langsung ke REF_WILAYAH!$A$1:$<last>$1
	if len(kecamatanList) > 0 {
		lastKecCol, _ := excelize.ColumnNumberToName(len(kecamatanList))
		dvKec := excelize.NewDataValidation(true)
		dvKec.Sqref = "K2:K200"
		dvKec.SetSqrefDropList(fmt.Sprintf("REF_WILAYAH!$A$1:$%s$1", lastKecCol))
		dvKec.SetError(excelize.DataValidationErrorStyleStop, "Kecamatan tidak valid", "Pilih kecamatan dari daftar yang tersedia.")
		_ = f.AddDataValidation("Template BSU", dvKec)
	}

	// Dependent dropdown Kelurahan pada kolom L (baris 2-200): INDIRECT dari kolom K
	for row := 2; row <= 200; row++ {
		dvKel := excelize.NewDataValidation(true)
		dvKel.Sqref = fmt.Sprintf("L%d", row)
		dvKel.SetSqrefDropList(fmt.Sprintf(`INDIRECT(SUBSTITUTE(K%d," ","_"))`, row))
		dvKel.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Template BSU", dvKel)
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
		[]any{"198501012010011001", "Siti Rahmawati", "Koordinator Wilayah"})
	if err != nil {
		return nil, err
	}
	return fileToBytes(f)
}

func BuildTemplateLapak(kecamatanList []string) ([]byte, error) {
	firstKec := "Bekasi Barat"
	if len(kecamatanList) > 0 {
		firstKec = kecamatanList[0]
	}
	f, err := buildSimpleTemplate("Template Lapak",
		[]string{"Nama Lapak *", "Alamat Lapak", "Domisili (Kecamatan) *", "Tipe *"},
		[]any{"Lapak Maju Jaya", "Jl. Melati No. 1, RT 01/RW 02", firstKec, "BSIP"})
	if err != nil {
		return nil, err
	}
	if len(kecamatanList) > 0 {
		_, _ = f.NewSheet("REF_KECAMATAN")
		refHeadStyle := makeHeaderStyle(f, "D0E4FF", "000000", false)
		_ = f.SetCellValue("REF_KECAMATAN", "A1", "Kecamatan")
		_ = f.SetCellStyle("REF_KECAMATAN", "A1", "A1", refHeadStyle)
		_ = f.SetColWidth("REF_KECAMATAN", "A", "A", 24)
		for i, k := range kecamatanList {
			_ = f.SetCellValue("REF_KECAMATAN", fmt.Sprintf("A%d", i+2), k)
		}
		dv := excelize.NewDataValidation(false)
		dv.Sqref = "C2:C200"
		dv.SetSqrefDropList(fmt.Sprintf("REF_KECAMATAN!$A$2:$A$%d", len(kecamatanList)+1))
		dv.SetError(excelize.DataValidationErrorStyleStop, "Kecamatan tidak valid", "Pilih kecamatan dari daftar yang tersedia.")
		_ = f.AddDataValidation("Template Lapak", dv)
	}
	dvTipe := excelize.NewDataValidation(false)
	dvTipe.Sqref = "D2:D200"
	_ = dvTipe.SetDropList([]string{"BSIP", "Non-BSIP"})
	dvTipe.SetError(excelize.DataValidationErrorStyleStop, "Tipe tidak valid", "Pilih BSIP atau Non-BSIP.")
	_ = f.AddDataValidation("Template Lapak", dvTipe)
	f.SetActiveSheet(0)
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
	roleHead := makeHeaderStyle(f, "2E75B6", "FFFFFF", false)
	_ = f.SetCellValue("REF_ROLE", "A1", "role_id")
	_ = f.SetCellValue("REF_ROLE", "B1", "Nama Role")
	_ = f.SetCellStyle("REF_ROLE", "A1", "B1", roleHead)
	_ = f.SetColWidth("REF_ROLE", "A", "A", 14)
	_ = f.SetColWidth("REF_ROLE", "B", "B", 24)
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

// BuildTemplatePenyetoran creates the exact 9-sheet workbook matching CI4 Import::templatePenyetoran:
// Data Setoran, REF_LAPAK, REF_BSU, REF_PRODUK, REF_LAPAK_KEC, REF_KEL_KEC, REF_BSU_WIL, REF_TIPE_JENIS, REF_PRODUK_JT,
// complete with all 7 cascading dropdowns (A, B, D, E, I, J, K), VLOOKUP auto-ID formulas (C, F, L),
// 2 live example rows, grey auto-ID shading, and yellow instruction banner.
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
	colWidths := []float64{20, 24, 18, 22, 26, 18, 22, 20, 18, 20, 24, 18, 15, 22}
	headStyle := makeHeaderStyle(f, "1F5C99", "FFFFFF", true)
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue("Data Setoran", col+"1", h)
		_ = f.SetCellStyle("Data Setoran", col+"1", col+"1", headStyle)
		_ = f.SetColWidth("Data Setoran", col, col, colWidths[i])
	}

	// Kolom ID otomatis (C, F, L) abu-abu sebagai penanda "jangan diisi manual".
	autoIDStyle, _ := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"F2F2F2"}, Pattern: 1},
		Font: &excelize.Font{Color: "888888"},
	})
	for _, col := range []string{"C", "F", "L"} {
		_ = f.SetCellStyle("Data Setoran", col+"2", col+"200", autoIDStyle)
	}

	// Sheet 2: REF_LAPAK
	_, _ = f.NewSheet("REF_LAPAK")
	lapHead := makeHeaderStyle(f, "D5F5E3", "000000", false)
	_ = f.SetSheetRow("REF_LAPAK", "A1", &[]any{"Nama Lapak", "ID Lapak", "Tipe", "Kecamatan"})
	_ = f.SetCellStyle("REF_LAPAK", "A1", "D1", lapHead)
	_ = f.SetColWidth("REF_LAPAK", "A", "D", 22)
	lapakByKec := make(map[string][]string)
	allLapakNames := make([]string, 0, len(d.LapakList))
	allLapakSeen := make(map[string]bool, len(d.LapakList))
	for i, l := range d.LapakList {
		_ = f.SetSheetRow("REF_LAPAK", fmt.Sprintf("A%d", i+2), &[]any{l.NamaLapak, l.ID, l.TipeLapak, l.Domisili})
		name := strings.TrimSpace(l.NamaLapak)
		if name != "" && !allLapakSeen[name] {
			allLapakSeen[name] = true
			allLapakNames = append(allLapakNames, name)
		}
		if l.Domisili != "" && name != "" {
			lapakByKec[l.Domisili] = append(lapakByKec[l.Domisili], name)
		}
	}

	// Sheet 3: REF_BSU
	_, _ = f.NewSheet("REF_BSU")
	bsuHead := makeHeaderStyle(f, "D6E4F0", "000000", false)
	_ = f.SetSheetRow("REF_BSU", "A1", &[]any{"Nama BSU", "ID BSU", "Kelurahan", "Kecamatan"})
	_ = f.SetCellStyle("REF_BSU", "A1", "D1", bsuHead)
	_ = f.SetColWidth("REF_BSU", "A", "D", 24)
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
	prodHead := makeHeaderStyle(f, "FDE8D8", "000000", false)
	_ = f.SetSheetRow("REF_PRODUK", "A1", &[]any{"Nama Sampah", "ID Produk", "Jenis", "Tipe"})
	_ = f.SetCellStyle("REF_PRODUK", "A1", "D1", prodHead)
	_ = f.SetColWidth("REF_PRODUK", "A", "D", 22)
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

	// Sheet 5: REF_LAPAK_KEC (semua nama lapak tersedia di semua kecamatan; lapak domisili kecamatan tsb ditaruh di urutan teratas)
	_, _ = f.NewSheet("REF_LAPAK_KEC")
	for ci, kec := range d.KecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_LAPAK_KEC", col+"1", kec)
		_ = f.SetCellStyle("REF_LAPAK_KEC", col+"1", col+"1", lapHead)
		_ = f.SetColWidth("REF_LAPAK_KEC", col, col, 22)

		ordered := make([]string, 0, len(allLapakNames))
		added := make(map[string]bool, len(allLapakNames))
		for _, name := range lapakByKec[kec] {
			if !added[name] {
				added[name] = true
				ordered = append(ordered, name)
			}
		}
		for _, name := range allLapakNames {
			if !added[name] {
				added[name] = true
				ordered = append(ordered, name)
			}
		}
		for ri, name := range ordered {
			_ = f.SetCellValue("REF_LAPAK_KEC", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		if len(ordered) > 0 {
			_ = f.SetDefinedName(&excelize.DefinedName{
				Name:     "LAPAK_" + sanitizeRangeName(kec),
				RefersTo: fmt.Sprintf("REF_LAPAK_KEC!$%s$2:$%s$%d", col, col, len(ordered)+1),
			})
		}
	}

	// Sheet 6: REF_KEL_KEC
	_, _ = f.NewSheet("REF_KEL_KEC")
	kelHead := makeHeaderStyle(f, "D0E4FF", "000000", false)
	for ci, kec := range d.KecamatanList {
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_KEL_KEC", col+"1", kec)
		_ = f.SetCellStyle("REF_KEL_KEC", col+"1", col+"1", kelHead)
		_ = f.SetColWidth("REF_KEL_KEC", col, col, 22)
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

	// Sheet 7: REF_BSU_WIL (sorted keys for deterministic output)
	_, _ = f.NewSheet("REF_BSU_WIL")
	bsuWilKeys := make([]string, 0, len(bsuByKecKel))
	for k := range bsuByKecKel {
		bsuWilKeys = append(bsuWilKeys, k)
	}
	sort.Strings(bsuWilKeys)
	for ci, key := range bsuWilKeys {
		list := bsuByKecKel[key]
		parts := strings.SplitN(key, "||", 2)
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_BSU_WIL", col+"1", parts[0]+" - "+parts[1])
		_ = f.SetCellStyle("REF_BSU_WIL", col+"1", col+"1", prodHead)
		_ = f.SetColWidth("REF_BSU_WIL", col, col, 24)
		for ri, name := range list {
			_ = f.SetCellValue("REF_BSU_WIL", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		_ = f.SetDefinedName(&excelize.DefinedName{
			Name:     "BSU_" + sanitizeRangeName(parts[0]) + "__" + sanitizeRangeName(parts[1]),
			RefersTo: fmt.Sprintf("REF_BSU_WIL!$%s$2:$%s$%d", col, col, len(list)+1),
		})
	}

	// Sheet 8: REF_TIPE_JENIS
	_, _ = f.NewSheet("REF_TIPE_JENIS")
	for i, j := range jenisList {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue("REF_TIPE_JENIS", col+"1", j)
		_ = f.SetCellStyle("REF_TIPE_JENIS", col+"1", col+"1", bsuHead)
		_ = f.SetColWidth("REF_TIPE_JENIS", col, col, 22)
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

	// Sheet 9: REF_PRODUK_JT (sorted keys for deterministic output)
	_, _ = f.NewSheet("REF_PRODUK_JT")
	jtKeys := make([]string, 0, len(produkByJT))
	for k := range produkByJT {
		jtKeys = append(jtKeys, k)
	}
	sort.Strings(jtKeys)
	for ci, key := range jtKeys {
		list := produkByJT[key]
		parts := strings.SplitN(key, "||", 2)
		col, _ := excelize.ColumnNumberToName(ci + 1)
		_ = f.SetCellValue("REF_PRODUK_JT", col+"1", parts[0]+" - "+parts[1])
		_ = f.SetCellStyle("REF_PRODUK_JT", col+"1", col+"1", prodHead)
		_ = f.SetColWidth("REF_PRODUK_JT", col, col, 24)
		for ri, name := range list {
			_ = f.SetCellValue("REF_PRODUK_JT", fmt.Sprintf("%s%d", col, ri+2), name)
		}
		_ = f.SetDefinedName(&excelize.DefinedName{
			Name:     "PRODUK_" + sanitizeRangeName(parts[0]) + "__" + sanitizeRangeName(parts[1]),
			RefersTo: fmt.Sprintf("REF_PRODUK_JT!$%s$2:$%s$%d", col, col, len(list)+1),
		})
	}

	// Fixed-list dropdowns: Kecamatan (A2:A200), Nama Lapak semua kecamatan (B2:B200) & Jenis Sampah (I2:I200)
	if len(d.KecamatanList) > 0 {
		lastKecCol, _ := excelize.ColumnNumberToName(len(d.KecamatanList))
		dvKec := excelize.NewDataValidation(true)
		dvKec.Sqref = "A2:A200"
		dvKec.SetSqrefDropList(fmt.Sprintf("REF_KEL_KEC!$A$1:$%s$1", lastKecCol))
		dvKec.SetError(excelize.DataValidationErrorStyleStop, "Kecamatan tidak valid", "Pilih kecamatan dari daftar yang tersedia.")
		_ = f.AddDataValidation("Data Setoran", dvKec)
	}
	if len(d.LapakList) > 0 {
		dvLapakAll := excelize.NewDataValidation(true)
		dvLapakAll.Sqref = "B2:B200"
		dvLapakAll.SetSqrefDropList(fmt.Sprintf("REF_LAPAK!$A$2:$A$%d", len(d.LapakList)+1))
		dvLapakAll.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Data Setoran", dvLapakAll)
	}
	if len(jenisList) > 0 {
		lastJenisCol, _ := excelize.ColumnNumberToName(len(jenisList))
		dvJenis := excelize.NewDataValidation(true)
		dvJenis.Sqref = "I2:I200"
		dvJenis.SetSqrefDropList(fmt.Sprintf("REF_TIPE_JENIS!$A$1:$%s$1", lastJenisCol))
		dvJenis.SetError(excelize.DataValidationErrorStyleStop, "Jenis Sampah tidak valid", "Pilih jenis sampah dari daftar yang tersedia.")
		_ = f.AddDataValidation("Data Setoran", dvJenis)
	}

	// VLOOKUP auto-ID formulas (C, F, L) + 4 cascading dependent INDIRECT dropdowns (D, E, J, K) on rows 2..200
	for row := 2; row <= 200; row++ {
		_ = f.SetCellFormula("Data Setoran", fmt.Sprintf("C%d", row), fmt.Sprintf(`IFERROR(VLOOKUP(B%d,REF_LAPAK!$A:$B,2,FALSE),"")`, row))
		_ = f.SetCellFormula("Data Setoran", fmt.Sprintf("F%d", row), fmt.Sprintf(`IFERROR(VLOOKUP(E%d,REF_BSU!$A:$B,2,FALSE),"")`, row))
		_ = f.SetCellFormula("Data Setoran", fmt.Sprintf("L%d", row), fmt.Sprintf(`IFERROR(VLOOKUP(K%d,REF_PRODUK!$A:$B,2,FALSE),"")`, row))

		dvKel := excelize.NewDataValidation(true)
		dvKel.Sqref = fmt.Sprintf("D%d", row)
		dvKel.SetSqrefDropList(fmt.Sprintf(`INDIRECT(CONCATENATE("KEL_",SUBSTITUTE(A%d," ","_")))`, row))
		dvKel.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Data Setoran", dvKel)

		dvBsu := excelize.NewDataValidation(true)
		dvBsu.Sqref = fmt.Sprintf("E%d", row)
		dvBsu.SetSqrefDropList(fmt.Sprintf(`INDIRECT(CONCATENATE("BSU_",SUBSTITUTE(A%d," ","_"),"__",SUBSTITUTE(D%d," ","_")))`, row, row))
		dvBsu.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Data Setoran", dvBsu)

		dvTipe := excelize.NewDataValidation(true)
		dvTipe.Sqref = fmt.Sprintf("J%d", row)
		dvTipe.SetSqrefDropList(fmt.Sprintf(`INDIRECT(CONCATENATE("TIPE_",SUBSTITUTE(I%d," ","_")))`, row))
		dvTipe.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Data Setoran", dvTipe)

		dvProd := excelize.NewDataValidation(true)
		dvProd.Sqref = fmt.Sprintf("K%d", row)
		dvProd.SetSqrefDropList(fmt.Sprintf(`INDIRECT(CONCATENATE("PRODUK_",SUBSTITUTE(I%d," ","_"),"__",SUBSTITUTE(J%d," ","_")))`, row, row))
		dvProd.SetError(excelize.DataValidationErrorStyleInformation, "", "")
		_ = f.AddDataValidation("Data Setoran", dvProd)
	}

	// 2 baris contoh dari kombinasi nyata (prioritaskan Lapak satu kecamatan, fallback ke lapak pertama jika tidak ada)
	var exKec, exKel, exLapak, exBsu string
	for _, key := range bsuWilKeys {
		parts := strings.SplitN(key, "||", 2)
		if len(lapakByKec[parts[0]]) > 0 && len(bsuByKecKel[key]) > 0 {
			exKec = parts[0]
			exKel = parts[1]
			exLapak = lapakByKec[parts[0]][0]
			exBsu = bsuByKecKel[key][0]
			break
		}
	}
	if exKec == "" && len(bsuWilKeys) > 0 && len(allLapakNames) > 0 {
		parts := strings.SplitN(bsuWilKeys[0], "||", 2)
		exKec = parts[0]
		exKel = parts[1]
		exLapak = allLapakNames[0]
		exBsu = bsuByKecKel[bsuWilKeys[0]][0]
	}
	var exJenis1, exTipe1, exProd1, exJenis2, exTipe2, exProd2 string
	if len(jtKeys) > 0 {
		p1 := strings.SplitN(jtKeys[0], "||", 2)
		exJenis1, exTipe1, exProd1 = p1[0], p1[1], produkByJT[jtKeys[0]][0]
	}
	if len(jtKeys) > 1 {
		p2 := strings.SplitN(jtKeys[1], "||", 2)
		exJenis2, exTipe2, exProd2 = p2[0], p2[1], produkByJT[jtKeys[1]][0]
	} else {
		exJenis2, exTipe2, exProd2 = exJenis1, exTipe1, exProd1
	}

	_ = f.SetCellValue("Data Setoran", "A2", exKec)
	_ = f.SetCellValue("Data Setoran", "B2", exLapak)
	_ = f.SetCellValue("Data Setoran", "D2", exKel)
	_ = f.SetCellValue("Data Setoran", "E2", exBsu)
	_ = f.SetCellValue("Data Setoran", "G2", "2026-01-15")
	_ = f.SetCellValue("Data Setoran", "H2", 10)
	_ = f.SetCellValue("Data Setoran", "I2", exJenis1)
	_ = f.SetCellValue("Data Setoran", "J2", exTipe1)
	_ = f.SetCellValue("Data Setoran", "K2", exProd1)
	_ = f.SetCellValue("Data Setoran", "M2", 25.5)
	_ = f.SetCellValue("Data Setoran", "N2", 5000)

	_ = f.SetCellValue("Data Setoran", "A3", exKec)
	_ = f.SetCellValue("Data Setoran", "B3", exLapak)
	_ = f.SetCellValue("Data Setoran", "D3", exKel)
	_ = f.SetCellValue("Data Setoran", "E3", exBsu)
	_ = f.SetCellValue("Data Setoran", "G3", "2026-01-15")
	_ = f.SetCellValue("Data Setoran", "I3", exJenis2)
	_ = f.SetCellValue("Data Setoran", "J3", exTipe2)
	_ = f.SetCellValue("Data Setoran", "K3", exProd2)
	_ = f.SetCellValue("Data Setoran", "M3", 12.0)
	_ = f.SetCellValue("Data Setoran", "N3", 3000)

	// Catatan petunjuk kuning (baris 5)
	note := "*** Urutan isi per baris: 1) Kecamatan, 2) Nama Lapak (semua lapak tersedia untuk seluruh kecamatan), " +
		"3) Kelurahan (otomatis kefilter dari Kecamatan), 4) Nama BSU (otomatis kefilter dari Kecamatan+Kelurahan), " +
		"5) Jenis Sampah, 6) Tipe Sampah (otomatis kefilter dari Jenis), 7) Nama Produk (otomatis kefilter dari Jenis+Tipe). " +
		"Kolom ID abu-abu terisi OTOMATIS, jangan diisi manual. Tiap baris = 1 jenis sampah. " +
		"Lapak+BSU+Tanggal SAMA = 1 event setoran (digabung otomatis). " +
		"Isi Nasabah Setor hanya di baris pertama per event. Harga/Kg boleh kosong (otomatis dari tarif BSU). ***"
	_ = f.SetCellValue("Data Setoran", "A5", note)
	_ = f.SetCellStyle("Data Setoran", "A5", "N5", makeNoteStyle(f))
	_ = f.MergeCell("Data Setoran", "A5", "N5")
	_ = f.SetRowHeight("Data Setoran", 5, 36)

	f.SetActiveSheet(0)
	return fileToBytes(f)
}
