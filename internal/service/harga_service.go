package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"bsip-backend/internal/repository"
)

var (
	ErrHargaValidation = errors.New("harga validation")
	ErrHargaForbidden  = errors.New("harga forbidden")
)

type HargaService struct {
	repo repository.HargaRepository
}

func NewHargaService(repo repository.HargaRepository) *HargaService {
	return &HargaService{repo: repo}
}

func (s *HargaService) GetLatest(ctx context.Context, reqBsuID, authBsuID int64) (map[string]int, string, error) {
	if reqBsuID <= 0 {
		return nil, "Parameter id_bsu wajib disertakan.", ErrHargaValidation
	}
	if reqBsuID != authBsuID {
		return nil, "id_bsu tidak sesuai dengan akun yang sedang login.", ErrHargaForbidden
	}
	today := time.Now().Format("2006-01-02")
	res, err := s.repo.GetLatestPrices(ctx, authBsuID, today)
	if err != nil {
		return nil, "Gagal memuat harga.", err
	}
	if res == nil {
		res = make(map[string]int)
	}
	return res, "", nil
}

func (s *HargaService) SaveToday(ctx context.Context, reqBsuID, authBsuID int64, prices map[string]int) (string, error) {
	if reqBsuID <= 0 || len(prices) == 0 {
		return "Parameter id_bsu dan harga wajib disertakan.", ErrHargaValidation
	}
	if reqBsuID != authBsuID {
		return "id_bsu tidak sesuai dengan akun yang sedang login.", ErrHargaForbidden
	}
	for _, v := range prices {
		if v < 0 {
			return "Nilai harga harus berupa angka tidak negatif.", ErrHargaValidation
		}
	}
	today := time.Now().Format("2006-01-02")
	if err := s.repo.UpsertTodayPrices(ctx, authBsuID, today, prices); err != nil {
		var unmatchedErr *repository.UnmatchedProdukError
		if errors.As(err, &unmatchedErr) {
			sample := unmatchedErr.Names
			if len(sample) > 5 {
				sample = sample[:5]
			}
			return "Jenis sampah belum terdaftar di master produk: " + strings.Join(sample, ", "), ErrHargaValidation
		}
		return "Gagal menyimpan data harga.", err
	}
	return "", nil
}
