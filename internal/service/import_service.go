package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/excel"
	"bsip-backend/internal/repository"

	"golang.org/x/crypto/bcrypt"
)

type PenyetoranImportInserter interface {
	InsertEvent(ctx context.Context, ev repository.ImportPenyetoranEvent) (int, error)
}

type ImportService struct {
	master   repository.MasterRepository
	laporan  repository.LaporanRepository
	harga    repository.HargaRepository
	users    repository.UserRepository
	rbac     repository.RBACRepository
	inserter PenyetoranImportInserter
	cache    cache.Store
}

func NewImportService(
	master repository.MasterRepository,
	laporan repository.LaporanRepository,
	harga repository.HargaRepository,
	users repository.UserRepository,
	rbac repository.RBACRepository,
	inserter PenyetoranImportInserter,
	cacheStore cache.Store,
) *ImportService {
	return &ImportService{
		master:   master,
		laporan:  laporan,
		harga:    harga,
		users:    users,
		rbac:     rbac,
		inserter: inserter,
		cache:    cacheStore,
	}
}

type BulkImportResult struct {
	SuccessCount int
	DetailCount  int
	SkipCount    int
	Errors       []string
}

type PreviewPenyetoranResult struct {
	Events []repository.ImportPenyetoranEvent `json:"events"`
	Gagal  []string                           `json:"gagal"`
}

func (s *ImportService) ParseAndGroupPenyetoran(ctx context.Context, filename string, data []byte) (*PreviewPenyetoranResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}

	lapaks, err := s.master.ListLapak(ctx)
	if err != nil {
		return nil, err
	}
	bsus, err := s.master.ListBSUWithPenimbangan(ctx)
	if err != nil {
		return nil, err
	}
	produks, err := s.laporan.ListAllProduk(ctx)
	if err != nil {
		return nil, err
	}

	lapakByName := make(map[string]domain.Lapak)
	for _, l := range lapaks {
		lapakByName[strings.ToLower(strings.TrimSpace(l.NamaLapak))] = l
	}
	bsuByName := make(map[string]domain.BSUDetail)
	for _, b := range bsus {
		bsuByName[strings.ToLower(strings.TrimSpace(b.NamaBSU))] = b
	}
	produkByName := make(map[string]domain.Produk)
	for _, p := range produks {
		produkByName[strings.ToLower(strings.TrimSpace(p.NamaSampah))] = p
	}

	var gagal []string
	groupOrder := make([]string, 0)
	groups := make(map[string]*repository.ImportPenyetoranEvent)
	var lastLapakName, lastBsuName, lastTglRaw string

	for i, row := range rows {
		if i == 0 {
			continue
		}
		lapakName := excel.Cell(row, 1)
		bsuName := excel.Cell(row, 4)
		tglRaw := excel.Cell(row, 6)
		prodName := excel.Cell(row, 10)
		if lapakName == "" && bsuName == "" && tglRaw == "" && prodName == "" {
			lastLapakName, lastBsuName, lastTglRaw = "", "", ""
			continue
		}
		if strings.HasPrefix(excel.Cell(row, 0), "***") {
			continue
		}
		// Continuation row: user left Lapak/BSU/Tanggal blank on item #2+ directly below a valid event row
		if lapakName == "" && bsuName == "" && tglRaw == "" && prodName != "" && lastLapakName != "" {
			lapakName = lastLapakName
			bsuName = lastBsuName
			tglRaw = lastTglRaw
		}

		baris := fmt.Sprintf("Baris %d", i+1)
		lapak, okL := lapakByName[strings.ToLower(lapakName)]
		if !okL {
			gagal = append(gagal, fmt.Sprintf("%s: Nama Lapak '%s' tidak ditemukan di tab REF_LAPAK.", baris, lapakName))
			continue
		}
		bsu, okB := bsuByName[strings.ToLower(bsuName)]
		if !okB {
			gagal = append(gagal, fmt.Sprintf("%s: Nama BSU '%s' tidak ditemukan di tab REF_BSU.", baris, bsuName))
			continue
		}

		kecL := strings.ToLower(strings.TrimSpace(lapak.Domisili))
		kecB := strings.ToLower(strings.TrimSpace(bsu.NamaKecamatan))
		if kecL != "" && kecB != "" && kecL != kecB {
			gagal = append(gagal, fmt.Sprintf("%s: Lapak '%s' tidak satu kecamatan dengan BSU '%s'.", baris, lapak.NamaLapak, bsu.NamaBSU))
			continue
		}

		tgl, okDate := excel.ParseExcelDate(tglRaw)
		if !okDate {
			gagal = append(gagal, fmt.Sprintf("%s: Format tanggal tidak valid. Gunakan YYYY-MM-DD.", baris))
			continue
		}

		prod, okP := produkByName[strings.ToLower(prodName)]
		if !okP {
			gagal = append(gagal, fmt.Sprintf("%s: Nama Produk '%s' tidak ditemukan di tab REF_PRODUK.", baris, prodName))
			continue
		}

		berat := excel.ParseNumber(excel.Cell(row, 12))
		if berat <= 0 {
			gagal = append(gagal, fmt.Sprintf("%s: Berat harus lebih dari 0.", baris))
			continue
		}
		hargaInput := excel.ParseRupiah(excel.Cell(row, 13))
		nasabah, _ := strconv.Atoi(excel.Cell(row, 7))
		lastLapakName, lastBsuName, lastTglRaw = lapakName, bsuName, tglRaw

		key := fmt.Sprintf("%d_%d_%s", lapak.ID, bsu.ID, tgl)
		ev, exists := groups[key]
		if !exists {
			kec := bsu.NamaKecamatan
			if kec == "" {
				kec = lapak.Domisili
			}
			ev = &repository.ImportPenyetoranEvent{
				IDLapak:   lapak.ID,
				IDBSU:     bsu.ID,
				NamaLapak: lapak.NamaLapak,
				NamaBSU:   bsu.NamaBSU,
				Kecamatan: kec,
				Tgl:       tgl,
			}
			groups[key] = ev
			groupOrder = append(groupOrder, key)
		}
		if nasabah > 0 && ev.Nasabah == 0 {
			ev.Nasabah = nasabah
		}
		ev.Items = append(ev.Items, repository.ImportPenyetoranEventItem{
			IDProduk:     prod.ID,
			NamaProduk:   prod.NamaSampah,
			Berat:        berat,
			HargaSaatIni: hargaInput,
		})
	}

	// Resolve effective prices from m_harga when hargaInput <= 0 and calculate totals.
	events := make([]repository.ImportPenyetoranEvent, 0, len(groupOrder))
	for _, key := range groupOrder {
		ev := groups[key]
		hargaMap, _ := s.harga.GetLatestPrices(ctx, ev.IDBSU, ev.Tgl)
		var totalBerat, totalTabungan float64
		for idx := range ev.Items {
			it := &ev.Items[idx]
			if it.HargaSaatIni <= 0 && hargaMap != nil {
				it.HargaSaatIni = float64(hargaMap[it.NamaProduk])
			}
			it.SubtotalHarga = it.Berat * it.HargaSaatIni
			totalBerat += it.Berat
			totalTabungan += it.SubtotalHarga
		}
		ev.TotalBerat = totalBerat
		ev.TotalTabungan = totalTabungan
		events = append(events, *ev)
	}

	return &PreviewPenyetoranResult{Events: events, Gagal: gagal}, nil
}

func (s *ImportService) PreviewPenyetoran(ctx context.Context, sessID, filename string, data []byte) (*PreviewPenyetoranResult, error) {
	res, err := s.ParseAndGroupPenyetoran(ctx, filename, data)
	if err != nil {
		return nil, err
	}
	if s.cache != nil && sessID != "" {
		raw, _ := json.Marshal(res.Events)
		_ = s.cache.Set(ctx, "preview_penyetoran:"+sessID, string(raw), 30*time.Minute)
	}
	return res, nil
}

func (s *ImportService) ConfirmPenyetoran(ctx context.Context, sessID string) (*BulkImportResult, bool, error) {
	if s.cache == nil || sessID == "" {
		return nil, false, nil
	}
	raw, ok, err := s.cache.Get(ctx, "preview_penyetoran:"+sessID)
	if err != nil || !ok || raw == "" {
		return nil, false, err
	}
	var events []repository.ImportPenyetoranEvent
	if err := json.Unmarshal([]byte(raw), &events); err != nil || len(events) == 0 {
		return nil, false, err
	}

	res := &BulkImportResult{}
	for _, ev := range events {
		n, err := s.inserter.InsertEvent(ctx, ev)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Event (%d_%d_%s): Gagal disimpan.", ev.IDLapak, ev.IDBSU, ev.Tgl))
			continue
		}
		res.SuccessCount++
		res.DetailCount += n
	}
	_ = s.cache.Delete(ctx, "preview_penyetoran:"+sessID)
	if res.SuccessCount > 0 {
		cache.InvalidatePublicLanding(ctx, s.cache)
	}
	return res, true, nil
}

func (s *ImportService) ImportPenyetoranDirect(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	parsed, err := s.ParseAndGroupPenyetoran(ctx, filename, data)
	if err != nil {
		return nil, err
	}
	res := &BulkImportResult{Errors: parsed.Gagal}
	for _, ev := range parsed.Events {
		n, err := s.inserter.InsertEvent(ctx, ev)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Event (%d_%d_%s): Gagal disimpan.", ev.IDLapak, ev.IDBSU, ev.Tgl))
			continue
		}
		res.SuccessCount++
		res.DetailCount += n
	}
	if res.SuccessCount > 0 {
		cache.InvalidatePublicLanding(ctx, s.cache)
	}
	return res, nil
}

func (s *ImportService) ImportBSU(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}
	korlaps, _ := s.master.ListKorlap(ctx)
	existingBSUs, _ := s.master.ListAllBSU(ctx)
	seenNames := make(map[string]bool, len(existingBSUs))
	for _, b := range existingBSUs {
		seenNames[strings.ToLower(strings.TrimSpace(b.NamaBSU))] = true
	}

	res := &BulkImportResult{}
	for i, row := range rows {
		if i == 0 {
			continue
		}
		namaBSU := excel.Cell(row, 0)
		emailBSU := excel.Cell(row, 1)
		if namaBSU == "" && emailBSU == "" || strings.HasPrefix(namaBSU, "***") {
			continue
		}
		if namaBSU == "" || emailBSU == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d: Nama BSU dan Email wajib diisi.", i+1))
			continue
		}
		nameKey := strings.ToLower(namaBSU)
		if seenNames[nameKey] {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Nama BSU sudah terdaftar (duplikat).", i+1, namaBSU))
			continue
		}
		pwRaw := excel.Cell(row, 9)
		if len(pwRaw) < 8 {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Kolom password wajib diisi minimal 8 karakter.", i+1, namaBSU))
			continue
		}
		latRaw := excel.Cell(row, 13)
		lngRaw := excel.Cell(row, 14)
		if latRaw == "" || lngRaw == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Kolom Latitude dan Longitude wajib diisi.", i+1, namaBSU))
			continue
		}

		kec := excel.Cell(row, 10)
		kel := excel.Cell(row, 11)
		namaRW := excel.Cell(row, 12)
		var idRW *int64
		if kec != "" || kel != "" {
			var korlapID int64
			for _, k := range korlaps {
				if kec != "" && k.NamaKecamatan != kec {
					continue
				}
				if kel != "" && k.NamaKelurahan != kel {
					continue
				}
				korlapID = k.ID
				break
			}
			if korlapID == 0 {
				res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Kecamatan/Kelurahan '%s/%s' tidak ditemukan di data korlap.", i+1, namaBSU, kec, kel))
				continue
			}
			rwName := namaRW
			if rwName == "" {
				rwName = "-"
			}
			rwID, err := s.master.EnsureRW(ctx, korlapID, rwName)
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Gagal membuat RW.", i+1, namaBSU))
				continue
			}
			idRW = &rwID
		}

		hash, _ := bcrypt.GenerateFromPassword([]byte(pwRaw), bcrypt.DefaultCost)
		rb := make([]byte, 32)
		_, _ = rand.Read(rb)
		tok := hex.EncodeToString(rb)
		nasabah, _ := strconv.Atoi(excel.Cell(row, 4))

		if _, err := s.master.CreateBSU(ctx, &domain.BSU{
			IDUser:        0,
			IDRW:          idRW,
			EmailBSU:      emailBSU,
			Password:      string(hash),
			NamaBSU:       namaBSU,
			NamaPIC:       excel.Cell(row, 2),
			Alamat:        excel.Cell(row, 3),
			JumlahNasabah: nasabah,
			HariBuka:      excel.Cell(row, 5),
			HariTutup:     excel.Cell(row, 6),
			JamBuka:       excel.Cell(row, 7),
			JamTutup:      excel.Cell(row, 8),
			Latitude:      latRaw,
			Longitude:     lngRaw,
			IsActive:      1,
			Token:         &tok,
		}); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Data gagal disimpan.", i+1, namaBSU))
			continue
		}
		seenNames[nameKey] = true
		res.SuccessCount++
	}
	return res, nil
}

func (s *ImportService) ImportKoorlap(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}
	korwils, _ := s.master.ListKorwil(ctx)
	kwMap := make(map[string]domain.Korwil, len(korwils))
	for _, k := range korwils {
		kwMap[strings.ToLower(strings.TrimSpace(k.NamaKecamatan))] = k
	}

	res := &BulkImportResult{}
	for i, row := range rows {
		if i == 0 {
			continue
		}
		nama := excel.Cell(row, 0)
		if nama == "" || strings.HasPrefix(nama, "***") {
			continue
		}
		kecRaw := excel.Cell(row, 1)
		var kwID *int64
		var kecName string
		if kecRaw != "" {
			kw, ok := kwMap[strings.ToLower(kecRaw)]
			if !ok {
				res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Kecamatan '%s' tidak ditemukan di data Korwil.", i+1, nama, kecRaw))
				continue
			}
			id := kw.ID
			kwID = &id
			kecName = kw.NamaKecamatan
		}
		if err := s.master.SaveKorlap(ctx, &domain.Korlap{
			NamaKorlap:    nama,
			IDKorwil:      kwID,
			NamaKecamatan: kecName,
			NamaKelurahan: excel.Cell(row, 2),
		}); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Data gagal disimpan.", i+1, nama))
			continue
		}
		res.SuccessCount++
	}
	return res, nil
}

func (s *ImportService) ImportPengurus(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}
	res := &BulkImportResult{}
	for i, row := range rows {
		if i == 0 {
			continue
		}
		nama := excel.Cell(row, 1)
		if nama == "" || strings.HasPrefix(excel.Cell(row, 0), "***") {
			continue
		}
		if err := s.master.SavePengurus(ctx, &domain.Pengurus{
			NIP:          excel.Cell(row, 0),
			NamaPengurus: nama,
			Jabatan:      excel.Cell(row, 2),
		}); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Data gagal disimpan.", i+1, nama))
			continue
		}
		res.SuccessCount++
	}
	return res, nil
}

func (s *ImportService) ImportLapak(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}
	korwils, _ := s.master.ListKorwil(ctx)
	kwMap := make(map[string]int64, len(korwils))
	for _, k := range korwils {
		kwMap[strings.ToLower(strings.TrimSpace(k.NamaKecamatan))] = k.ID
	}

	res := &BulkImportResult{}
	for i, row := range rows {
		if i == 0 {
			continue
		}
		nama := excel.Cell(row, 0)
		if nama == "" || strings.HasPrefix(nama, "***") {
			continue
		}
		kecRaw := excel.Cell(row, 2)
		kwID, ok := kwMap[strings.ToLower(kecRaw)]
		if !ok {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Kecamatan '%s' tidak ditemukan.", i+1, nama, kecRaw))
			continue
		}
		tipe := excel.Cell(row, 3)
		if tipe != "BSIP" && tipe != "Non-BSIP" {
			tipe = "Non-BSIP"
		}
		idCopy := kwID
		if err := s.master.SaveLapak(ctx, &domain.Lapak{
			NamaLapak:   nama,
			AlamatLapak: excel.Cell(row, 1),
			IDKorwil:    &idCopy,
			TipeLapak:   tipe,
		}); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Data gagal disimpan.", i+1, nama))
			continue
		}
		res.SuccessCount++
	}
	return res, nil
}

func (s *ImportService) ImportUser(ctx context.Context, filename string, data []byte) (*BulkImportResult, error) {
	rows, err := excel.ReadTableRows(filename, data)
	if err != nil {
		return nil, err
	}
	roles, _ := s.rbac.ListRoles(ctx)
	validRoles := make(map[int]bool, len(roles))
	for _, r := range roles {
		validRoles[r.ID] = true
	}
	existingUsers, _ := s.users.ListAll(ctx)
	seenEmails := make(map[string]bool, len(existingUsers))
	for _, u := range existingUsers {
		seenEmails[strings.ToLower(strings.TrimSpace(u.Email))] = true
	}

	res := &BulkImportResult{}
	for i, row := range rows {
		if i == 0 {
			continue
		}
		email := excel.Cell(row, 0)
		pw := excel.Cell(row, 1)
		if (email == "" && pw == "") || strings.HasPrefix(email, "***") {
			continue
		}
		if _, err := mail.ParseAddress(email); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d: Email '%s' tidak valid.", i+1, email))
			continue
		}
		if len(pw) < 8 {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Password wajib diisi minimal 8 karakter.", i+1, email))
			continue
		}
		roleID, _ := strconv.Atoi(excel.Cell(row, 4))
		if !validRoles[roleID] {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): role_id %d tidak valid.", i+1, email, roleID))
			continue
		}
		key := strings.ToLower(email)
		if seenEmails[key] {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Email sudah terdaftar, dilewati.", i+1, email))
			res.SkipCount++
			continue
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		isActive := 1
		if raw := excel.Cell(row, 5); raw == "0" {
			isActive = 0
		}
		isTemp := 0
		if excel.Cell(row, 6) == "1" {
			isTemp = 1
		}
		var tempExp *time.Time
		if raw := excel.Cell(row, 7); raw != "" {
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local); err == nil {
				tempExp = &t
			}
		}

		if _, err := s.users.Create(ctx, &domain.User{
			Email:                 email,
			Password:              string(hash),
			NamaLengkap:           excel.Cell(row, 2),
			Jabatan:               excel.Cell(row, 3),
			RoleID:                roleID,
			IsActive:              isActive,
			IsTempPassword:        isTemp,
			TempPasswordExpiredAt: tempExp,
		}); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d (%s): Gagal disimpan.", i+1, email))
			continue
		}
		seenEmails[key] = true
		res.SuccessCount++
	}
	return res, nil
}
