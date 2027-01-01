package service

import (
	"context"
	"errors"
	"regexp"

	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"
)

var (
	ErrCorrectionNotFound     = errors.New("not found")
	ErrCorrectionUnprocessable = errors.New("unprocessable")
	isoDateRe                 = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

type PenyetoranCorrectionService struct {
	repo    repository.PenyetoranCorrectionRepository
	storage storage.Service
}

func NewPenyetoranCorrectionService(repo repository.PenyetoranCorrectionRepository, store storage.Service) *PenyetoranCorrectionService {
	return &PenyetoranCorrectionService{repo: repo, storage: store}
}

func (s *PenyetoranCorrectionService) GetDetail(ctx context.Context, id int64) (*repository.PenyetoranCorrectionDetail, string, error) {
	det, err := s.repo.GetDetailPenyetoran(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if det == nil || det.Induk == nil {
		return nil, "", ErrCorrectionNotFound
	}
	buktiURL := ""
	if det.Induk.BuktiFoto != nil && *det.Induk.BuktiFoto != "" && s.storage != nil {
		buktiURL = s.storage.ResolveImageURL(ctx, "bukti", *det.Induk.BuktiFoto)
	}
	return det, buktiURL, nil
}

func (s *PenyetoranCorrectionService) ReadBuktiImage(ctx context.Context, filename string) []byte {
	if filename == "" || s.storage == nil {
		return nil
	}
	raw, err := s.storage.ReadPublicImage(ctx, "bukti", filename)
	if err != nil {
		return nil
	}
	return raw
}

func (s *PenyetoranCorrectionService) LapakByBSU(ctx context.Context, idBSU int64) ([]repository.LapakOption, error) {
	return s.repo.ListLapakSekecamatanBSU(ctx, idBSU)
}

func (s *PenyetoranCorrectionService) UpdateHeader(ctx context.Context, id int64, tgl string, idLapak int64) (string, error) {
	header, err := s.repo.FindHeaderByID(ctx, id)
	if err != nil {
		return "Terjadi kesalahan internal.", err
	}
	if header == nil {
		return "Data tidak ditemukan.", ErrCorrectionNotFound
	}
	if !isoDateRe.MatchString(tgl) {
		return "Tanggal tidak valid.", ErrCorrectionUnprocessable
	}

	var lapakPtr *int64
	if idLapak > 0 {
		validList, err := s.repo.ListLapakSekecamatanBSU(ctx, header.IDUser)
		if err != nil {
			return "Terjadi kesalahan internal.", err
		}
		matched := false
		for _, l := range validList {
			if l.ID == idLapak {
				matched = true
				break
			}
		}
		if !matched {
			return "Lapak tidak sesuai dengan wilayah BSU ini.", ErrCorrectionUnprocessable
		}
		v := idLapak
		lapakPtr = &v
	}

	if err := s.repo.UpdateHeader(ctx, id, tgl, lapakPtr); err != nil {
		return "Gagal memperbarui data.", err
	}
	return "Data berhasil diperbarui.", nil
}

func (s *PenyetoranCorrectionService) UpdateDetail(ctx context.Context, detailID int64, berat, harga float64) (string, error) {
	if berat < 0 || harga < 0 {
		return "Berat dan harga tidak boleh bernilai negatif.", ErrCorrectionUnprocessable
	}
	found, err := s.repo.UpdateDetailAndRecalcTx(ctx, detailID, berat, harga)
	if err != nil {
		return "Gagal memperbarui data, proses dibatalkan.", err
	}
	if !found {
		return "Item tidak ditemukan.", ErrCorrectionNotFound
	}
	return "Item berhasil diperbarui.", nil
}

func (s *PenyetoranCorrectionService) AddDetail(ctx context.Context, idPenimbangan, idProduk int64, berat, harga float64) (string, error) {
	header, err := s.repo.FindHeaderByID(ctx, idPenimbangan)
	if err != nil {
		return "Terjadi kesalahan internal.", err
	}
	if header == nil {
		return "Data penyetoran tidak ditemukan.", ErrCorrectionNotFound
	}
	exists, err := s.repo.ProdukExists(ctx, idProduk)
	if err != nil || !exists {
		return "Produk tidak ditemukan.", ErrCorrectionUnprocessable
	}
	dup, err := s.repo.DetailProdukExists(ctx, idPenimbangan, idProduk)
	if err != nil {
		return "Terjadi kesalahan internal.", err
	}
	if dup {
		return "Produk ini sudah ada di daftar, silakan edit baris yang sudah ada.", ErrCorrectionUnprocessable
	}
	if berat < 0 || harga < 0 {
		return "Berat dan harga tidak boleh bernilai negatif.", ErrCorrectionUnprocessable
	}
	if err := s.repo.AddDetailAndRecalcTx(ctx, idPenimbangan, idProduk, berat, harga); err != nil {
		return "Gagal menambahkan produk, proses dibatalkan.", err
	}
	return "Produk berhasil ditambahkan.", nil
}

func (s *PenyetoranCorrectionService) DeleteDetail(ctx context.Context, detailID int64) (string, error) {
	found, err := s.repo.DeleteDetailAndRecalcTx(ctx, detailID)
	if err != nil {
		return "Gagal menghapus item, proses dibatalkan.", err
	}
	if !found {
		return "Item tidak ditemukan.", ErrCorrectionNotFound
	}
	return "Item berhasil dihapus.", nil
}

func (s *PenyetoranCorrectionService) DeletePenyetoran(ctx context.Context, id int64) (string, error) {
	found, bukti, err := s.repo.DeletePenyetoranTx(ctx, id)
	if err != nil {
		return "Gagal menghapus data, proses dibatalkan.", err
	}
	if !found {
		return "Data tidak ditemukan.", ErrCorrectionNotFound
	}
	if bukti != "" && s.storage != nil {
		s.storage.DeleteStoredImage(ctx, "bukti", bukti)
	}
	return "Data berhasil dihapus.", nil
}
