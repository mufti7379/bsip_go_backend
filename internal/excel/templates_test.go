package excel

import (
	"bytes"
	"strings"
	"testing"

	"bsip-backend/internal/domain"

	"github.com/xuri/excelize/v2"
)

func TestBuildTemplatePenyetoranAndBSUDropdowns(t *testing.T) {
	raw, err := BuildTemplatePenyetoran(PenyetoranTemplateData{
		KecamatanList:  []string{"Bekasi Barat", "Bekasi Selatan"},
		KelurahanByKec: map[string][]string{"Bekasi Barat": {"Jaka Sampurna"}, "Bekasi Selatan": {"Kayuringin Jaya"}},
		LapakList: []domain.Lapak{
			{ID: 1, NamaLapak: "Lapak Barat", TipeLapak: "BSIP", Domisili: "Bekasi Barat"},
			{ID: 2, NamaLapak: "Lapak Timur", TipeLapak: "Non-BSIP", Domisili: "Bekasi Timur"},
		},
		BSUList: []domain.BSUDetail{{BSU: domain.BSU{ID: 2, NamaBSU: "BSU Melati"}, NamaKecamatan: "Bekasi Barat", NamaKelurahan: "Jaka Sampurna"}},
		ProdukList: []domain.Produk{
			{ID: 5, JenisSampah: "Organik", TipeSampah: "Sisa Makanan", NamaSampah: "Sisa Makanan"},
			{ID: 8, JenisSampah: "Anorganik", TipeSampah: "Plastik", NamaSampah: "Botol Bersih"},
		},
	})
	if err != nil {
		t.Fatalf("BuildTemplatePenyetoran: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()

	if len(f.GetSheetList()) != 9 {
		t.Fatalf("expected 9 sheets, got %d: %v", len(f.GetSheetList()), f.GetSheetList())
	}
	// Verify every kecamatan column in REF_LAPAK_KEC contains ALL lapak names
	for _, col := range []string{"A", "B"} {
		v2, _ := f.GetCellValue("REF_LAPAK_KEC", col+"2")
		v3, _ := f.GetCellValue("REF_LAPAK_KEC", col+"3")
		if v2 == "" || v3 == "" {
			t.Fatalf("expected all lapaks populated in REF_LAPAK_KEC col %s, got %q, %q", col, v2, v3)
		}
	}
	for _, cell := range []string{"C2", "F2", "L2"} {
		formula, err := f.GetCellFormula("Data Setoran", cell)
		if err != nil || !strings.Contains(formula, "VLOOKUP") {
			t.Fatalf("expected VLOOKUP formula in %s, got %q (err=%v)", cell, formula, err)
		}
	}
	dvs, err := f.GetDataValidations("Data Setoran")
	if err != nil {
		t.Fatalf("GetDataValidations: %v", err)
	}
	found := map[string]bool{}
	for _, dv := range dvs {
		found[dv.Sqref+"="+dv.Formula1] = true
	}
	for _, want := range []string{
		`A2:A200=REF_KEL_KEC!$A$1:$B$1`,
		`B2:B200=REF_LAPAK!$A$2:$A$3`,
		`D2=INDIRECT(CONCATENATE("KEL_",SUBSTITUTE(A2," ","_")))`,
		`E2=INDIRECT(CONCATENATE("BSU_",SUBSTITUTE(A2," ","_"),"__",SUBSTITUTE(D2," ","_")))`,
		`I2:I200=REF_TIPE_JENIS!$A$1:$B$1`,
		`J2=INDIRECT(CONCATENATE("TIPE_",SUBSTITUTE(I2," ","_")))`,
		`K2=INDIRECT(CONCATENATE("PRODUK_",SUBSTITUTE(I2," ","_"),"__",SUBSTITUTE(J2," ","_")))`,
	} {
		if !found[want] {
			t.Fatalf("missing expected cascading dropdown %q", want)
		}
	}

	// Verify Template BSU dependent Kelurahan dropdown
	bsuRaw, err := BuildTemplateBSU([]string{"Bekasi Barat"}, map[string][]string{"Bekasi Barat": {"Jaka Sampurna"}})
	if err != nil {
		t.Fatalf("BuildTemplateBSU: %v", err)
	}
	fb, err := excelize.OpenReader(bytes.NewReader(bsuRaw))
	if err != nil {
		t.Fatalf("OpenReader BSU: %v", err)
	}
	defer fb.Close()
	bsuDVs, _ := fb.GetDataValidations("Template BSU")
	hasKec, hasKel := false, false
	for _, dv := range bsuDVs {
		if dv.Sqref == "K2:K200" && strings.Contains(dv.Formula1, "REF_WILAYAH!") {
			hasKec = true
		}
		if dv.Sqref == "L2" && dv.Formula1 == `INDIRECT(SUBSTITUTE(K2," ","_"))` {
			hasKel = true
		}
	}
	if !hasKec || !hasKel {
		t.Fatalf("Template BSU missing dropdowns: hasKec=%v hasKel=%v", hasKec, hasKel)
	}
}
