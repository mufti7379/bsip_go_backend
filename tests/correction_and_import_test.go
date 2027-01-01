package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/excel"
	webHandler "bsip-backend/internal/handler/web"
	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/router"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

type memCorrectionRepo struct {
	headers map[int64]*domain.PenimbanganHeader
	details map[int64]*domain.PenimbanganDetailItem
	lapaks  map[int64][]repository.LapakOption
	produks map[int64]bool
	nextID  int64
}

func (r *memCorrectionRepo) GetDetailPenyetoran(_ context.Context, id int64) (*repository.PenyetoranCorrectionDetail, error) {
	h := r.headers[id]
	var dets []domain.PenimbanganDetailItem
	for _, d := range r.details {
		if d.IDPenimbangan == id {
			dets = append(dets, *d)
		}
	}
	return &repository.PenyetoranCorrectionDetail{Induk: h, Detail: dets}, nil
}
func (r *memCorrectionRepo) FindHeaderByID(_ context.Context, id int64) (*domain.PenimbanganHeader, error) {
	return r.headers[id], nil
}
func (r *memCorrectionRepo) ListLapakSekecamatanBSU(_ context.Context, idBSU int64) ([]repository.LapakOption, error) {
	return r.lapaks[idBSU], nil
}
func (r *memCorrectionRepo) UpdateHeader(_ context.Context, id int64, tgl string, idLapak *int64) error {
	r.headers[id].TglPenimbangan = tgl
	r.headers[id].IDLapak = idLapak
	return nil
}
func (r *memCorrectionRepo) recalc(idPen int64) {
	var tb, tn float64
	for _, d := range r.details {
		if d.IDPenimbangan == idPen {
			tb += d.Berat
			tn += d.SubtotalHarga
		}
	}
	r.headers[idPen].TotalBeratAll = tb
	r.headers[idPen].TotalTabunganAll = tn
}
func (r *memCorrectionRepo) UpdateDetailAndRecalcTx(_ context.Context, detailID int64, berat, harga float64) (bool, error) {
	d, ok := r.details[detailID]
	if !ok {
		return false, nil
	}
	d.Berat = berat
	d.HargaSaatIni = int(harga)
	d.SubtotalHarga = berat * harga
	r.recalc(d.IDPenimbangan)
	return true, nil
}
func (r *memCorrectionRepo) ProdukExists(_ context.Context, id int64) (bool, error) { return r.produks[id], nil }
func (r *memCorrectionRepo) DetailProdukExists(_ context.Context, idPen, idProd int64) (bool, error) {
	for _, d := range r.details {
		if d.IDPenimbangan == idPen && d.IDProduk == idProd {
			return true, nil
		}
	}
	return false, nil
}
func (r *memCorrectionRepo) AddDetailAndRecalcTx(_ context.Context, idPen, idProd int64, berat, harga float64) error {
	r.nextID++
	r.details[r.nextID] = &domain.PenimbanganDetailItem{
		ID: r.nextID, IDPenimbangan: idPen, IDProduk: idProd,
		Berat: berat, HargaSaatIni: int(harga), SubtotalHarga: berat * harga,
	}
	r.recalc(idPen)
	return nil
}
func (r *memCorrectionRepo) DeleteDetailAndRecalcTx(_ context.Context, detailID int64) (bool, error) {
	d, ok := r.details[detailID]
	if !ok {
		return false, nil
	}
	idPen := d.IDPenimbangan
	delete(r.details, detailID)
	r.recalc(idPen)
	return true, nil
}
func (r *memCorrectionRepo) DeletePenyetoranTx(_ context.Context, id int64) (bool, string, error) {
	if _, ok := r.headers[id]; !ok {
		return false, "", nil
	}
	delete(r.headers, id)
	for k, d := range r.details {
		if d.IDPenimbangan == id {
			delete(r.details, k)
		}
	}
	return true, "", nil
}

type memImportInserter struct {
	inserted []repository.ImportPenyetoranEvent
}

func (m *memImportInserter) InsertEvent(_ context.Context, ev repository.ImportPenyetoranEvent) (int, error) {
	m.inserted = append(m.inserted, ev)
	return len(ev.Items), nil
}

type masterRepoForImport struct {
	*memMasterRepo
	bsuDetails []domain.BSUDetail
}

func (m *masterRepoForImport) ListBSUWithPenimbangan(context.Context) ([]domain.BSUDetail, error) {
	return m.bsuDetails, nil
}

func TestPenyetoranCorrectionAndExcelPreviewConfirm(t *testing.T) {
	ctx := context.Background()

	// 1. TestPenyetoranCorrection: lapak wilayah validation + transactional recalc
	corrRepo := &memCorrectionRepo{
		headers: map[int64]*domain.PenimbanganHeader{
			1: {ID: 1, IDUser: 10, TglPenimbangan: "2026-07-01"},
		},
		details: make(map[int64]*domain.PenimbanganDetailItem),
		lapaks:  map[int64][]repository.LapakOption{10: {{ID: 5, NamaLapak: "Lapak Barat"}}},
		produks: map[int64]bool{1: true, 2: true},
	}
	corrSvc := service.NewPenyetoranCorrectionService(corrRepo, nil)

	// Invalid lapak outside BSU korwil -> rejected 422
	if _, err := corrSvc.UpdateHeader(ctx, 1, "2026-07-02", 99); err != service.ErrCorrectionUnprocessable {
		t.Fatalf("expected unprocessable for wrong-wilayah lapak, got %v", err)
	}
	// Valid lapak + add detail -> header totals auto-recalculated
	if _, err := corrSvc.UpdateHeader(ctx, 1, "2026-07-02", 5); err != nil {
		t.Fatalf("UpdateHeader failed: %v", err)
	}
	if _, err := corrSvc.AddDetail(ctx, 1, 1, 10.0, 2000); err != nil {
		t.Fatalf("AddDetail failed: %v", err)
	}
	// Duplicate product on same penyetoran must be rejected
	if _, err := corrSvc.AddDetail(ctx, 1, 1, 5.0, 2000); err != service.ErrCorrectionUnprocessable {
		t.Fatalf("expected duplicate product rejection, got %v", err)
	}
	if corrRepo.headers[1].TotalBeratAll != 10.0 || corrRepo.headers[1].TotalTabunganAll != 20000 {
		t.Fatalf("unexpected totals after add: %+v", corrRepo.headers[1])
	}
	// Update detail -> recalc
	if _, err := corrSvc.UpdateDetail(ctx, 1, 12.5, 2000); err != nil {
		t.Fatalf("UpdateDetail failed: %v", err)
	}
	if corrRepo.headers[1].TotalBeratAll != 12.5 || corrRepo.headers[1].TotalTabunganAll != 25000 {
		t.Fatalf("unexpected totals after update: %+v", corrRepo.headers[1])
	}

	// 2. TestExcelTemplate: 9-sheet Penyetoran workbook builds cleanly
	tplBytes, err := excel.BuildTemplatePenyetoran(excel.PenyetoranTemplateData{
		KecamatanList:  []string{"Bekasi Barat"},
		KelurahanByKec: map[string][]string{"Bekasi Barat": {"Jaka Sampurna"}},
		LapakList:      []domain.Lapak{{ID: 5, NamaLapak: "Lapak Barat", TipeLapak: "BSIP", Domisili: "Bekasi Barat"}},
		BSUList:        []domain.BSUDetail{{BSU: domain.BSU{ID: 10, NamaBSU: "BSU Patriot"}, NamaKecamatan: "Bekasi Barat", NamaKelurahan: "Jaka Sampurna"}},
		ProdukList:     []domain.Produk{{ID: 1, NamaSampah: "Botol Bersih", JenisSampah: "Anorganik", TipeSampah: "Plastik"}},
	})
	if err != nil {
		t.Fatalf("BuildTemplatePenyetoran failed: %v", err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(tplBytes))
	if err != nil {
		t.Fatalf("re-open template xlsx failed: %v", err)
	}
	if wb.SheetCount != 9 {
		t.Fatalf("expected 9 sheets in Penyetoran template, got %d", wb.SheetCount)
	}
	_ = wb.Close()

	// 3. TestPreviewConfirmPenyetoran: CSV upload -> preview -> confirm inserts grouped event
	master := &masterRepoForImport{
		memMasterRepo: newMemMasterRepo(),
		bsuDetails:    []domain.BSUDetail{{BSU: domain.BSU{ID: 10, NamaBSU: "BSU Patriot"}, NamaKecamatan: "Bekasi Barat"}},
	}
	master.lapaks = []domain.Lapak{
		{ID: 5, NamaLapak: "Lapak Barat", Domisili: "Bekasi Barat"},
		{ID: 6, NamaLapak: "Lapak Timur", Domisili: "Bekasi Timur"},
	}
	lapRepo := &memLaporanRepo{
		produks: []domain.Produk{
			{ID: 1, NamaSampah: "Botol Bersih"},
			{ID: 2, NamaSampah: "Kardus"},
		},
	}
	hargaRepo := newMemHargaRepo()
	hargaRepo.prices[10] = map[string]int{"Botol Bersih": 3000, "Kardus": 1500}
	inserter := &memImportInserter{}
	impSvc := service.NewImportService(master, lapRepo, hargaRepo, newMemUserRepo(), &memRBACRepo{}, inserter, cache.NewMemoryStore())

	csvData := strings.Join([]string{
		"Kec,Lapak,IdL,Kel,BSU,IdB,Tanggal,Nasabah,Jenis,Tipe,Produk,IdP,Berat,Harga",
		"Bekasi Barat,Lapak Barat,,Jaka Sampurna,BSU Patriot,,2026-07-10,12,Anorganik,Plastik,Botol Bersih,,5.0,",
		"Bekasi Barat,Lapak Barat,,Jaka Sampurna,BSU Patriot,,2026-07-10,,Anorganik,Kertas,Kardus,,4.0,2000",
		"Bekasi Timur,Lapak Timur,,Jaka Sampurna,BSU Patriot,,2026-07-10,,Anorganik,Kertas,Kardus,,2.0,2000",
	}, "\n")

	prev, err := impSvc.PreviewPenyetoran(ctx, "sess-123", "setoran.csv", []byte(csvData))
	if err != nil {
		t.Fatalf("PreviewPenyetoran failed: %v", err)
	}
	// Row 1 & 2 merge into 1 event (same lapak+bsu+date); Row 3 fails cross-kecamatan validation!
	if len(prev.Events) != 1 || len(prev.Gagal) != 1 {
		t.Fatalf("expected 1 valid grouped event & 1 cross-kecamatan error, got events=%d gagal=%v", len(prev.Events), prev.Gagal)
	}
	// Botol Bersih fell back to m_harga (3000), Kardus used input (2000) -> 5*3000 + 4*2000 = 23000
	if prev.Events[0].TotalBerat != 9.0 || prev.Events[0].TotalTabungan != 23000 {
		t.Fatalf("unexpected grouped totals: %+v", prev.Events[0])
	}

	conf, found, err := impSvc.ConfirmPenyetoran(ctx, "sess-123")
	if err != nil || !found || conf.SuccessCount != 1 || conf.DetailCount != 2 || len(inserter.inserted) != 1 {
		t.Fatalf("ConfirmPenyetoran failed: found=%v res=%+v err=%v", found, conf, err)
	}

	// 4. TestXLSXRoundTripMultiItem: generated .xlsx with 2 items (including continuation row & Indonesian decimal comma)
	tpl2Bytes, err := excel.BuildTemplatePenyetoran(excel.PenyetoranTemplateData{
		KecamatanList:  []string{"Bekasi Barat"},
		KelurahanByKec: map[string][]string{"Bekasi Barat": {"Jaka Sampurna"}},
		LapakList:      []domain.Lapak{{ID: 5, NamaLapak: "Lapak Barat", TipeLapak: "BSIP", Domisili: "Bekasi Barat"}},
		BSUList:        []domain.BSUDetail{{BSU: domain.BSU{ID: 10, NamaBSU: "BSU Patriot"}, NamaKecamatan: "Bekasi Barat", NamaKelurahan: "Jaka Sampurna"}},
		ProdukList: []domain.Produk{
			{ID: 1, NamaSampah: "Botol Bersih", JenisSampah: "Anorganik", TipeSampah: "Plastik"},
			{ID: 2, NamaSampah: "Kardus", JenisSampah: "Anorganik", TipeSampah: "Kertas"},
		},
	})
	if err != nil {
		t.Fatalf("BuildTemplatePenyetoran (2 items) failed: %v", err)
	}
	prevXlsx, err := impSvc.PreviewPenyetoran(ctx, "sess-xlsx", "template.xlsx", tpl2Bytes)
	if err != nil {
		t.Fatalf("PreviewPenyetoran xlsx failed: %v", err)
	}
	if len(prevXlsx.Events) != 1 || len(prevXlsx.Events[0].Items) != 2 || len(prevXlsx.Gagal) != 0 {
		t.Fatalf("expected 1 event with 2 items & 0 errors from xlsx template, got events=%+v gagal=%v", prevXlsx.Events, prevXlsx.Gagal)
	}

	// Continuation row (blank Lapak/BSU/Tanggal on row 3) + comma decimal ("12,5")
	csvCont := strings.Join([]string{
		"Kec,Lapak,IdL,Kel,BSU,IdB,Tanggal,Nasabah,Jenis,Tipe,Produk,IdP,Berat,Harga",
		`Bekasi Barat,Lapak Barat,,Jaka Sampurna,BSU Patriot,,2026-12-01,10,Anorganik,Plastik,Botol Bersih,,"5,5",3000`,
		`,,,,,,,,Anorganik,Kertas,Kardus,,"12,5","2.000"`,
	}, "\n")
	prevCont, err := impSvc.PreviewPenyetoran(ctx, "sess-cont", "cont.csv", []byte(csvCont))
	if err != nil || len(prevCont.Events) != 1 || len(prevCont.Events[0].Items) != 2 || len(prevCont.Gagal) != 0 {
		t.Fatalf("continuation row failed: events=%+v gagal=%v err=%v", prevCont.Events, prevCont.Gagal, err)
	}
	if prevCont.Events[0].TotalBerat != 18.0 || prevCont.Events[0].TotalTabungan != 41500 {
		t.Fatalf("expected TotalBerat 18.0 & TotalTabungan 41500, got %+v", prevCont.Events[0])
	}
}

func TestTotalPenyetoranExcelUploadCSRFResilience(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	tpl, err := webtpl.NewRenderer()
	if err != nil {
		t.Fatalf("webtpl init: %v", err)
	}

	sessRepo := newMemLoginSessRepo()
	uid, _ := sessRepo.Register(context.Background(), 1, "Chrome", "127.0.0.1")

	master := &masterRepoForImport{
		memMasterRepo: newMemMasterRepo(),
		bsuDetails:    []domain.BSUDetail{{BSU: domain.BSU{ID: 10, NamaBSU: "BSU Patriot"}, NamaKecamatan: "Bekasi Barat", NamaKelurahan: "Jaka Sampurna"}},
	}
	master.lapaks = []domain.Lapak{{ID: 5, NamaLapak: "Lapak Barat", TipeLapak: "BSIP", Domisili: "Bekasi Barat"}}
	lapRepo := &memLaporanRepo{
		produks: []domain.Produk{{ID: 1, NamaSampah: "Botol Bersih", JenisSampah: "Anorganik", TipeSampah: "Plastik"}},
	}
	hargaRepo := newMemHargaRepo()
	hargaRepo.prices[10] = map[string]int{"Botol Bersih": 3000}
	inserter := &memImportInserter{}
	rbacRepo := &memRBACRepo{subMenuCount: 1}
	impSvc := service.NewImportService(master, lapRepo, hargaRepo, newMemUserRepo(), rbacRepo, inserter, cacheStore)

	engine := router.New(router.Dependencies{
		Cfg:           &config.Config{CookieSec: false},
		SessMgr:       sessMgr,
		LoginSessions: sessRepo,
		RBACRepo:      rbacRepo,
		WebRenderer:   tpl,
		WebReports:    webHandler.NewReportHandler(&stubReportRepo{}),
		WebImport:     webHandler.NewImportHandler(impSvc, master, lapRepo, rbacRepo, sessMgr),
	})

	// Seed admin session cookie
	wInit := httptest.NewRecorder()
	cInit, _ := gin.CreateTestContext(wInit)
	cInit.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	_, _ = sessMgr.Save(cInit, "", &domain.WebSessionData{
		UserID: 1, Email: "sa@bsip.id", NamaLengkap: "Super Admin", RoleID: domain.RoleSuperAdmin, DeviceUID: uid,
	})
	sessCookies := wInit.Result().Cookies()

	// Build a valid .xlsx payload
	xlsxBytes, err := excel.BuildTemplatePenyetoran(excel.PenyetoranTemplateData{
		KecamatanList:  []string{"Bekasi Barat"},
		KelurahanByKec: map[string][]string{"Bekasi Barat": {"Jaka Sampurna"}},
		LapakList:      master.lapaks,
		BSUList:        master.bsuDetails,
		ProdukList:     lapRepo.produks,
	})
	if err != nil {
		t.Fatalf("build xlsx: %v", err)
	}

	buildMultipart := func(csrfField string) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		if csrfField != "" {
			_ = mw.WriteField(middleware.CSRFFormField, csrfField)
		}
		fw, err := mw.CreateFormFile("file_excel", "penyetoran.xlsx")
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		_, _ = fw.Write(xlsxBytes)
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}

	// 1. Short/corrupted existing etos_csrf_cookie on GET /dashboard/laporan/totalpenyetoran:
	//    middleware must mint a fresh >=32 char cookie AND renderer must embed that NEW token in HTML.
	getReq := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/totalpenyetoran", nil)
	getReq.Header.Set("Accept", "text/html")
	for _, ck := range sessCookies {
		getReq.AddCookie(ck)
	}
	getReq.AddCookie(&http.Cookie{Name: middleware.CSRFCookieName, Value: "short"})
	getW := httptest.NewRecorder()
	engine.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("GET totalpenyetoran failed: %d", getW.Code)
	}
	var freshCSRF *http.Cookie
	for _, ck := range getW.Result().Cookies() {
		if ck.Name == middleware.CSRFCookieName {
			freshCSRF = ck
		}
	}
	if freshCSRF == nil || len(freshCSRF.Value) < 32 {
		t.Fatalf("expected fresh >=32 char CSRF cookie, got %+v", freshCSRF)
	}
	expectedMeta := `<meta name="csrf-token" content="` + freshCSRF.Value + `">`
	if !strings.Contains(getW.Body.String(), expectedMeta) {
		t.Fatalf("HTML meta csrf-token did not match freshly minted cookie %q", freshCSRF.Value)
	}

	// 2. Expired/missing CSRF cookie on POST /manage/import/preview/penyetoran:
	//    must return 403 JSON with csrf_hash matching Set-Cookie so client can sync & retry.
	buf1, ct1 := buildMultipart("stale-token-0123456789abcdef01234567")
	expReq := httptest.NewRequest(http.MethodPost, "/manage/import/preview/penyetoran", buf1)
	expReq.Header.Set("Content-Type", ct1)
	expReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	expReq.Header.Set(middleware.CSRFHeaderName, "stale-token-0123456789abcdef01234567")
	for _, ck := range sessCookies {
		expReq.AddCookie(ck)
	}
	expW := httptest.NewRecorder()
	engine.ServeHTTP(expW, expReq)
	if expW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF cookie, got %d: %s", expW.Code, expW.Body.String())
	}
	var errResp struct {
		Status   string `json:"status"`
		Message  string `json:"message"`
		CSRFHash string `json:"csrf_hash"`
	}
	if err := json.Unmarshal(expW.Body.Bytes(), &errResp); err != nil || errResp.CSRFHash == "" {
		t.Fatalf("expected JSON with csrf_hash on 403, got: %s", expW.Body.String())
	}
	var retriedCookie *http.Cookie
	for _, ck := range expW.Result().Cookies() {
		if ck.Name == middleware.CSRFCookieName {
			retriedCookie = ck
		}
	}
	if retriedCookie == nil || retriedCookie.Value != errResp.CSRFHash {
		t.Fatalf("expected 403 Set-Cookie (%+v) to match csrf_hash (%q)", retriedCookie, errResp.CSRFHash)
	}

	// 3. Retry POST /manage/import/preview/penyetoran with synced cookie + duplicate legacy cookie
	//    and stale header but valid multipart form field -> must succeed!
	buf2, ct2 := buildMultipart(retriedCookie.Value)
	prevReq := httptest.NewRequest(http.MethodPost, "/manage/import/preview/penyetoran", buf2)
	prevReq.Header.Set("Content-Type", ct2)
	prevReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	prevReq.Header.Set(middleware.CSRFHeaderName, "old-header-value-not-matching-cookie")
	for _, ck := range sessCookies {
		prevReq.AddCookie(ck)
	}
	prevReq.AddCookie(&http.Cookie{Name: middleware.CSRFCookieName, Value: "legacy00000000000000000000000000"})
	prevReq.AddCookie(retriedCookie)
	prevW := httptest.NewRecorder()
	engine.ServeHTTP(prevW, prevReq)
	if prevW.Code != http.StatusOK || !strings.Contains(prevW.Body.String(), `"status":"ok"`) {
		t.Fatalf("expected preview upload 200 ok, got %d: %s", prevW.Code, prevW.Body.String())
	}

	// 4. Confirm POST /manage/import/confirm/penyetoran using X-CSRF-TOKEN header -> must insert!
	confReq := httptest.NewRequest(http.MethodPost, "/manage/import/confirm/penyetoran", nil)
	confReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	confReq.Header.Set(middleware.CSRFHeaderName, retriedCookie.Value)
	for _, ck := range sessCookies {
		confReq.AddCookie(ck)
	}
	confReq.AddCookie(retriedCookie)
	confW := httptest.NewRecorder()
	engine.ServeHTTP(confW, confReq)
	if confW.Code != http.StatusOK || !strings.Contains(confW.Body.String(), `"status":"success"`) || len(inserter.inserted) != 1 {
		t.Fatalf("expected confirm 200 success & 1 inserted event, got %d body=%s inserted=%d", confW.Code, confW.Body.String(), len(inserter.inserted))
	}
}

func TestBuktiPenyetoranPDFPreviewEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lapak := "Lapak Utara"
	corrRepo := &memCorrectionRepo{
		headers: map[int64]*domain.PenimbanganHeader{
			12: {
				ID: 12, IDUser: 10, NamaBSU: "BSU Anggrek", Koordinator: "Ani",
				Alamat: "Jl. Anggrek 1", NamaKecamatan: "Jatiasih", NamaKelurahan: "Jatikramat",
				TglPenimbangan: "2026-08-10", TotalBeratAll: 12.5, TotalTabunganAll: 62500,
				NasabahSetor: 4, NamaLapak: &lapak,
			},
		},
		details: map[int64]*domain.PenimbanganDetailItem{
			1: {ID: 1, IDPenimbangan: 12, IDProduk: 1, NamaSampah: "Kardus", JenisSampah: "Anorganik", TipeSampah: "Kertas", Berat: 12.5, HargaSaatIni: 5000, SubtotalHarga: 62500},
		},
		lapaks:  map[int64][]repository.LapakOption{},
		produks: map[int64]bool{1: true},
	}
	corrSvc := service.NewPenyetoranCorrectionService(corrRepo, nil)

	cacheStore := cache.NewMemoryStore()
	sessMgr := session.NewManager(cacheStore, false)
	sessRepo := newMemLoginSessRepo()
	uid, _ := sessRepo.Register(context.Background(), 1, "Chrome", "127.0.0.1")

	engine := router.New(router.Dependencies{
		Cfg:                     &config.Config{CookieSec: false},
		SessMgr:                 sessMgr,
		LoginSessions:           sessRepo,
		WebPenyetoranCorrection: webHandler.NewPenyetoranCorrectionHandler(corrSvc),
	})

	// Helper to mint a session cookie for a given role
	mintCookie := func(roleID int, email string) []*http.Cookie {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		_, err := sessMgr.Save(c, "", &domain.WebSessionData{
			UserID: 1, RoleID: roleID, Email: email, NamaLengkap: email, DeviceUID: uid,
		})
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		return w.Result().Cookies()
	}

	// 1. Admin inline preview
	adminCookies := mintCookie(domain.RoleAdmin, "admin@bsip.local")
	req := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/bukti_penyetoran_pdf/12", nil)
	for _, ck := range adminCookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 inline PDF, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/pdf") {
		t.Fatalf("expected application/pdf, got %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") || !strings.Contains(cd, "Bukti_Penyetoran_12_") {
		t.Fatalf("unexpected inline Content-Disposition: %q", cd)
	}
	if !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("response body is not a valid PDF")
	}

	// 2. Download mode (?download=1)
	dlReq := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/bukti_penyetoran_pdf/12?download=1", nil)
	for _, ck := range adminCookies {
		dlReq.AddCookie(ck)
	}
	dlW := httptest.NewRecorder()
	engine.ServeHTTP(dlW, dlReq)
	if dlW.Code != http.StatusOK || !strings.HasPrefix(dlW.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected 200 attachment PDF, got %d cd=%q", dlW.Code, dlW.Header().Get("Content-Disposition"))
	}

	// 3. Missing ID -> 404
	nfReq := httptest.NewRequest(http.MethodGet, "/dashboard/laporan/bukti_penyetoran_pdf/999", nil)
	for _, ck := range adminCookies {
		nfReq.AddCookie(ck)
	}
	nfW := httptest.NewRecorder()
	engine.ServeHTTP(nfW, nfReq)
	if nfW.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown penyetoran ID, got %d", nfW.Code)
	}
}
