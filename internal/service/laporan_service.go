package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"
)

var (
	ErrLaporanValidation    = errors.New("laporan validation")
	ErrLaporanForbidden     = errors.New("laporan forbidden")
	ErrLaporanNotFound      = errors.New("laporan not found")
	ErrLaporanUnprocessable = errors.New("laporan unprocessable")

	slugNonAlphaNum = regexp.MustCompile(`[^A-Za-z0-9]+`)
	slugMultiDash   = regexp.MustCompile(`-+`)
)

type LaporanService struct {
	repo    repository.LaporanRepository
	harga   repository.HargaRepository
	storage storage.Service
}

func NewLaporanService(repo repository.LaporanRepository, harga repository.HargaRepository, store storage.Service) *LaporanService {
	return &LaporanService{repo: repo, harga: harga, storage: store}
}

type rawLaporanPayload struct {
	IDUser       int64                         `json:"id_user"`
	IDLapak      int64                         `json:"id_lapak"`
	Tanggal      string                        `json:"tanggal"`
	Total        float64                       `json:"total"`
	Nasabah      *int                          `json:"nasabah"`
	NasabahSetor *int                          `json:"nasabah_setor"`
	Organik      map[string]any                `json:"organik"`
	Anorganik    map[string]map[string]any     `json:"anorganik"`
}

func (s *LaporanService) Create(ctx context.Context, authBsuID int64, rawJSON string, photoBytes []byte) (int64, string, error) {
	if strings.TrimSpace(rawJSON) == "" {
		return 0, `Parameter "data_laporan" berupa string JSON tidak ditemukan.`, ErrLaporanValidation
	}

	var p rawLaporanPayload
	if err := json.Unmarshal([]byte(rawJSON), &p); err != nil {
		return 0, `Format JSON pada "data_laporan" tidak valid: ` + err.Error(), ErrLaporanValidation
	}
	if p.IDUser <= 0 {
		return 0, "Parameter id_user wajib ada di dalam objek JSON.", ErrLaporanValidation
	}
	if p.IDLapak <= 0 {
		return 0, "Parameter id_lapak wajib ada di dalam objek JSON.", ErrLaporanValidation
	}
	if p.IDUser != authBsuID {
		return 0, "id_user tidak sesuai dengan akun yang sedang login.", ErrLaporanForbidden
	}

	bsu, err := s.repo.FindBSUWithWilayah(ctx, authBsuID)
	if err != nil {
		return 0, "Terjadi kesalahan internal.", err
	}
	if bsu == nil {
		return 0, fmt.Sprintf("Bank Sampah dengan ID '%d' belum terdaftar.", authBsuID), ErrLaporanNotFound
	}

	lapak, err := s.repo.FindLapakWithWilayah(ctx, p.IDLapak)
	if err != nil {
		return 0, "Terjadi kesalahan internal.", err
	}
	if lapak == nil {
		return 0, fmt.Sprintf("Lapak dengan ID '%d' tidak ditemukan.", p.IDLapak), ErrLaporanNotFound
	}
	if lapak.Domisili != bsu.NamaKecamatan {
		return 0, "Lapak tidak berada di kecamatan yang sama dengan BSU.", ErrLaporanUnprocessable
	}

	if p.Nasabah != nil && *p.Nasabah < 0 {
		return 0, "Jumlah nasabah tidak boleh bernilai negatif.", ErrLaporanValidation
	}
	nasabahSetor := 0
	if p.NasabahSetor != nil {
		if *p.NasabahSetor < 0 {
			return 0, "Jumlah nasabah setor tidak boleh bernilai negatif.", ErrLaporanValidation
		}
		nasabahSetor = *p.NasabahSetor
	}

	tgl := parseFlexibleDate(p.Tanggal)

	// Optional photo validation & pending upload BEFORE DB commit (mirrors CI4 Api\Laporan::create).
	var rawPhotoName *string
	if len(photoBytes) > 0 {
		info, err := storage.InspectImageBytes(photoBytes, storage.MaxBuktiFotoBytes, storage.MaxBuktiFotoPixels)
		if err != nil {
			return 0, err.Error(), ErrLaporanValidation
		}
		slug := strings.Trim(slugMultiDash.ReplaceAllString(slugNonAlphaNum.ReplaceAllString(bsu.NamaBSU, "-"), "-"), "-")
		rb := make([]byte, 3)
		_, _ = rand.Read(rb)
		fname := fmt.Sprintf("%s_%s_%s.%s", tgl, slug, hex.EncodeToString(rb), info.Ext)
		if s.storage != nil {
			if err := s.storage.UploadObject(ctx, "bukti/pending/"+fname, photoBytes, info.MIME); err != nil {
				return 0, "Gagal mengunggah bukti foto.", err
			}
		}
		rawPhotoName = &fname
	}

	// Use the latest of (tgl, serverToday) so mobile deposits always apply prices just updated via
	// POST /api/harga even when the server clock and mobile device clock differ.
	priceAsOf := tgl
	if serverToday := time.Now().Format("2006-01-02"); serverToday > priceAsOf {
		priceAsOf = serverToday
	}
	hargaLookup, err := s.harga.GetEffectivePricesWithFallback(ctx, authBsuID, priceAsOf)
	if err != nil {
		return 0, "Gagal memuat tarif BSU.", err
	}
	hargaByNorm := make(map[string]int, len(hargaLookup)*2)
	for k, v := range hargaLookup {
		hargaByNorm[repository.NormalizeProdukKey(k)] = v
		hargaByNorm[repository.NormalizeProdukCompact(k)] = v
	}
	allProduk, err := s.repo.ListAllProduk(ctx)
	if err != nil {
		return 0, "Gagal memuat katalog produk.", err
	}
	produkByName := make(map[string]domain.Produk, len(allProduk)*2)
	for _, pr := range allProduk {
		produkByName[repository.NormalizeProdukKey(pr.NamaSampah)] = pr
		produkByName[repository.NormalizeProdukCompact(pr.NamaSampah)] = pr
	}
	lookupProdukAndHarga := func(namaSampah string) (domain.Produk, int, bool) {
		for _, k := range repository.ProdukLookupKeys(namaSampah) {
			if pr, ok := produkByName[k]; ok {
				harga := hargaByNorm[repository.NormalizeProdukKey(pr.NamaSampah)]
				if harga == 0 {
					harga = hargaByNorm[repository.NormalizeProdukCompact(pr.NamaSampah)]
				}
				return pr, harga, true
			}
		}
		return domain.Produk{}, 0, false
	}

	var details []domain.PenimbanganDetailItem

	for namaSampah, info := range p.Organik {
		pr, harga, ok := lookupProdukAndHarga(namaSampah)
		if !ok {
			continue
		}
		berat, ok := extractBerat(info)
		if !ok || berat < 0 {
			return 0, "Berat sampah tidak boleh bernilai negatif.", ErrLaporanValidation
		}
		details = append(details, domain.PenimbanganDetailItem{
			IDProduk:      pr.ID,
			Berat:         berat,
			HargaSaatIni:  harga,
			SubtotalHarga: berat * float64(harga),
		})
	}

	for _, items := range p.Anorganik {
		for namaSampah, info := range items {
			pr, harga, ok := lookupProdukAndHarga(namaSampah)
			if !ok {
				continue
			}
			berat, ok := extractBerat(info)
			if !ok || berat < 0 {
				return 0, "Berat sampah tidak boleh bernilai negatif.", ErrLaporanValidation
			}
			details = append(details, domain.PenimbanganDetailItem{
				IDProduk:      pr.ID,
				Berat:         berat,
				HargaSaatIni:  harga,
				SubtotalHarga: berat * float64(harga),
			})
		}
	}

	id, err := s.repo.CreateLaporanTx(ctx, repository.CreateLaporanTxInput{
		IDUser:         authBsuID,
		IDLapak:        p.IDLapak,
		TglPenimbangan: tgl,
		NasabahSetor:   nasabahSetor,
		UpdateNasabah:  p.Nasabah,
		Details:        details,
		RawPhotoName:   rawPhotoName,
	})
	if err != nil {
		return 0, "Gagal memproses transaksi data penimbangan.", err
	}
	return id, "", nil
}

func (s *LaporanService) ListForBSU(ctx context.Context, reqUserID, authBsuID int64) ([]domain.MobileLaporanListItem, string, error) {
	if reqUserID <= 0 {
		return nil, "Query parameter id_user wajib disertakan.", ErrLaporanValidation
	}
	if reqUserID != authBsuID {
		return nil, "id_user tidak sesuai dengan akun yang sedang login.", ErrLaporanForbidden
	}
	exists, err := s.repo.BSUExists(ctx, authBsuID)
	if err != nil {
		return nil, "Terjadi kesalahan internal.", err
	}
	if !exists {
		return nil, "Data Bank Sampah dengan ID tersebut tidak ditemukan.", ErrLaporanNotFound
	}

	rows, err := s.repo.ListLaporanByBSU(ctx, authBsuID)
	if err != nil {
		return nil, "Gagal memuat riwayat laporan.", err
	}

	out := make([]domain.MobileLaporanListItem, 0, len(rows))
	for _, r := range rows {
		wilayah := r.Alamat
		if strings.TrimSpace(wilayah) == "" {
			wilayah = "-"
		}
		var buktiURL *string
		if r.BuktiFoto != nil && *r.BuktiFoto != "" && s.storage != nil {
			if u := s.storage.ResolveImageURL(ctx, "bukti", *r.BuktiFoto); u != "" {
				buktiURL = &u
			}
		}
		out = append(out, domain.MobileLaporanListItem{
			ID:           r.ID,
			IDLapak:      r.IDLapak,
			Nama:         r.NamaBSU,
			Wilayah:      wilayah,
			Tanggal:      formatDateJN_Y(r.TglPenimbangan),
			Total:        r.TotalBeratAll,
			Nasabah:      r.JumlahNasabah,
			NasabahSetor: r.NasabahSetor,
			NamaLapak:    r.NamaLapak,
			Bukti:        buktiURL,
		})
	}
	return out, "", nil
}

// BuildBreakdown creates the full product breakdown (including 0-weight master items)
// matching Api\Laporan::buildProdukBreakdown() for both GET /api/laporan/:id and PDF.
func (s *LaporanService) BuildDetail(ctx context.Context, id, authBsuID int64) (*domain.PenimbanganHeader, *domain.MobileLaporanDetail, error) {
	header, err := s.repo.FindLaporanForBSU(ctx, id, authBsuID)
	if err != nil {
		return nil, nil, err
	}
	if header == nil {
		return nil, nil, ErrLaporanNotFound
	}

	allProduk, err := s.repo.ListAllProduk(ctx)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.repo.ListDetailsByPenimbangan(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	organik := make(map[string]domain.MobileItemEntry)
	anorganik := make(map[string]map[string]domain.MobileItemEntry)

	for _, p := range allProduk {
		if strings.EqualFold(p.JenisSampah, "organik") {
			organik[p.NamaSampah] = domain.MobileItemEntry{}
		} else {
			tipe := ucfirstLower(p.TipeSampah)
			if anorganik[tipe] == nil {
				anorganik[tipe] = make(map[string]domain.MobileItemEntry)
			}
			anorganik[tipe][p.NamaSampah] = domain.MobileItemEntry{}
		}
	}

	var totalNilai float64
	for _, it := range items {
		entry := domain.MobileItemEntry{Berat: it.Berat, Harga: float64(it.HargaSaatIni)}
		totalNilai += it.Berat * float64(it.HargaSaatIni)
		if strings.EqualFold(it.JenisSampah, "organik") {
			organik[it.NamaSampah] = entry
		} else {
			tipe := ucfirstLower(it.TipeSampah)
			if anorganik[tipe] == nil {
				anorganik[tipe] = make(map[string]domain.MobileItemEntry)
			}
			anorganik[tipe][it.NamaSampah] = entry
		}
	}

	wilayah := header.Alamat
	if strings.TrimSpace(wilayah) == "" {
		wilayah = "-"
	}
	var buktiURL *string
	if header.BuktiFoto != nil && *header.BuktiFoto != "" && s.storage != nil {
		if u := s.storage.ResolveImageURL(ctx, "bukti", *header.BuktiFoto); u != "" {
			buktiURL = &u
		}
	}

	detail := &domain.MobileLaporanDetail{
		ID:           header.ID,
		IDLapak:      header.IDLapak,
		Nama:         header.NamaBSU,
		Wilayah:      wilayah,
		Tanggal:      formatDateJN_Y(header.TglPenimbangan),
		Total:        header.TotalBeratAll,
		TotalNilai:   totalNilai,
		Nasabah:      header.JumlahNasabah,
		NasabahSetor: header.NasabahSetor,
		NamaLapak:    header.NamaLapak,
		Bukti:        buktiURL,
		Organik:      organik,
		Anorganik:    anorganik,
	}
	return header, detail, nil
}

func extractBerat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case map[string]any:
		b, ok := v["berat"]
		if !ok {
			return 0, true
		}
		if f, ok := b.(float64); ok {
			return f, true
		}
		return 0, false
	default:
		return 0, false
	}
}

func parseFlexibleDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Now().Format("2006-01-02")
	}
	for _, layout := range []string{"2006-01-02", "2-1-2006", "02-01-2006", "02/01/2006", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return time.Now().Format("2006-01-02")
}

func formatDateJN_Y(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("2-1-2006")
}

func ucfirstLower(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Lainnya"
	}
	r := []rune(strings.ToLower(s))
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
