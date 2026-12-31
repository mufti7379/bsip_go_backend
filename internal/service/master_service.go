package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/mailer"
	"bsip-backend/internal/repository"

	"golang.org/x/crypto/bcrypt"
)

type MasterService struct {
	cfg    *config.Config
	repo   repository.MasterRepository
	mailer mailer.Mailer
}

func NewMasterService(cfg *config.Config, repo repository.MasterRepository, m mailer.Mailer) *MasterService {
	return &MasterService{cfg: cfg, repo: repo, mailer: m}
}

type SaveBSUInput struct {
	ID              int64
	NamaBSU         string
	SK              string
	EmailBSU        string
	NamaPIC         string
	Alamat          string
	JumlahNasabah   int
	HariBuka        []string
	JamBuka         string
	JamTutup        string
	Latitude        string
	Longitude       string
	IDKorlap        int64
	NamaRW          string
	Password        string
	ConfirmPassword string
}

func (s *MasterService) SaveBSU(ctx context.Context, in SaveBSUInput) (string, error) {
	if in.Password != "" && in.Password != in.ConfirmPassword {
		return "Password tidak cocok!", errors.New("password mismatch")
	}
	if (in.Password != "" || in.ID == 0) && len(in.Password) < 8 {
		return "Password minimal 8 karakter.", errors.New("password too short")
	}

	namaBSU := strings.TrimSpace(in.NamaBSU)
	if namaBSU != "" {
		dup, err := s.repo.ExistsBSUNameOtherThan(ctx, namaBSU, in.ID)
		if err != nil {
			return "Gagal memeriksa duplikasi nama BSU.", err
		}
		if dup {
			return fmt.Sprintf("Nama BSU '%s' sudah terdaftar.", namaBSU), errors.New("duplicate bsu name")
		}
	}

	var idRW *int64
	namaRW := strings.TrimSpace(in.NamaRW)
	if in.IDKorlap > 0 && namaRW != "" {
		rwID, err := s.repo.EnsureRW(ctx, in.IDKorlap, namaRW)
		if err != nil {
			return "Gagal memproses data RW.", err
		}
		idRW = &rwID
	}

	var pwHash string
	if in.Password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if err != nil {
			return "Gagal memproses password.", err
		}
		pwHash = string(h)
	}

	b := &domain.BSU{
		ID:            in.ID,
		IDUser:        0,
		IDRW:          idRW,
		EmailBSU:      strings.TrimSpace(in.EmailBSU),
		Password:      pwHash,
		NamaBSU:       namaBSU,
		SK:            strings.TrimSpace(in.SK),
		NamaPIC:       strings.TrimSpace(in.NamaPIC),
		Alamat:        strings.TrimSpace(in.Alamat),
		Latitude:      strings.TrimSpace(in.Latitude),
		Longitude:     strings.TrimSpace(in.Longitude),
		JumlahNasabah: in.JumlahNasabah,
		HariBuka:      strings.Join(in.HariBuka, ","),
		HariTutup:     "",
		JamBuka:       strings.TrimSpace(in.JamBuka),
		JamTutup:      strings.TrimSpace(in.JamTutup),
	}

	if in.ID > 0 {
		if err := s.repo.UpdateBSU(ctx, b, pwHash != ""); err != nil {
			return "Gagal memperbarui data BSU.", err
		}
		return "Data berhasil diupdate", nil
	}

	tokBytes := make([]byte, 32)
	_, _ = rand.Read(tokBytes)
	tok := hex.EncodeToString(tokBytes)
	b.IsActive = 0
	b.Token = &tok

	if _, err := s.repo.CreateBSU(ctx, b); err != nil {
		return "Gagal menyimpan data BSU.", err
	}

	verifyLink := fmt.Sprintf("%s/auth/verify/%s", s.cfg.BaseURL, tok)
	if s.mailer != nil && b.EmailBSU != "" {
		_ = s.mailer.SendHTML(
			b.EmailBSU,
			"Aktivasi Akun Bank Sampah",
			"Halo, silakan klik link berikut untuk mengaktifkan akun Anda: "+verifyLink,
		)
	}

	return "Data disimpan! Silakan minta BSU cek email untuk aktivasi.", nil
}

func (s *MasterService) ActivateByEmailToken(ctx context.Context, token string) (bool, error) {
	return s.repo.ActivateBSUByToken(ctx, token)
}

func (s *MasterService) SaveKorlap(ctx context.Context, id, idKorwil int64, namaKorlap, namaKelurahan string) (string, error) {
	if idKorwil <= 0 {
		return "Kecamatan wajib dipilih dari daftar yang tersedia.", errors.New("korwil required")
	}
	kw, err := s.repo.FindKorwilByID(ctx, idKorwil)
	if err != nil || kw == nil {
		return "Kecamatan wajib dipilih dari daftar yang tersedia.", errors.New("korwil not found")
	}
	kwID := kw.ID
	k := &domain.Korlap{
		ID:            id,
		NamaKorlap:    strings.TrimSpace(namaKorlap),
		IDKorwil:      &kwID,
		NamaKecamatan: kw.NamaKecamatan,
		NamaKelurahan: strings.TrimSpace(namaKelurahan),
	}
	if err := s.repo.SaveKorlap(ctx, k); err != nil {
		return "Gagal menyimpan data Koordinator.", err
	}
	if id > 0 {
		return "Data Koordinator berhasil diperbarui!", nil
	}
	return "Data Koordinator baru berhasil ditambahkan!", nil
}

func (s *MasterService) SaveLapak(ctx context.Context, id int64, namaLapak, alamatLapak string, idKorwil int64, tipeLapak string) (string, error) {
	if tipeLapak != "BSIP" && tipeLapak != "Non-BSIP" {
		tipeLapak = "Non-BSIP"
	}
	var kwPtr *int64
	if idKorwil > 0 {
		v := idKorwil
		kwPtr = &v
	}
	l := &domain.Lapak{
		ID:          id,
		NamaLapak:   strings.TrimSpace(namaLapak),
		AlamatLapak: strings.TrimSpace(alamatLapak),
		IDKorwil:    kwPtr,
		TipeLapak:   tipeLapak,
	}
	if err := s.repo.SaveLapak(ctx, l); err != nil {
		return "Gagal menyimpan data Lapak.", err
	}
	if id > 0 {
		return "Data Lapak berhasil diperbarui!", nil
	}
	return "Data Lapak baru berhasil ditambahkan!", nil
}

func (s *MasterService) ListMobileBSU(ctx context.Context) ([]domain.MobileBSUItem, error) {
	rows, err := s.repo.ListAllBSU(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.MobileBSUItem, 0, len(rows))
	for _, b := range rows {
		hari := "-"
		if strings.TrimSpace(b.HariBuka) != "" {
			hari = strings.ReplaceAll(b.HariBuka, ",", ", ")
		}
		jb := formatClockHHMM(b.JamBuka)
		if jb == "" {
			jb = "00:00"
		}
		jt := formatClockHHMM(b.JamTutup)
		if jt == "" {
			jt = "00:00"
		}
		lat, _ := strconv.ParseFloat(strings.TrimSpace(b.Latitude), 64)
		lng, _ := strconv.ParseFloat(strings.TrimSpace(b.Longitude), 64)

		out = append(out, domain.MobileBSUItem{
			ID:      b.ID,
			Nama:    b.NamaBSU,
			SK:      b.SK,
			Alamat:  b.Alamat,
			JamBuka: jb + " - " + jt,
			Hari:    hari,
			Koordinat: domain.MobileKoordinat{
				Lat: lat,
				Lng: lng,
			},
		})
	}
	return out, nil
}
