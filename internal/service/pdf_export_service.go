package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"
)

const (
	MaxPDFExportRows  = 2000
	PDFReuseWindow    = 24 * time.Hour
)

var (
	ErrExportUnknownType   = errors.New("unknown report type")
	ErrExportForbidden     = errors.New("forbidden")
	ErrExportUnprocessable = errors.New("unprocessable")
	ErrExportNotFound      = errors.New("not found")
)

var exportTypeRoles = map[string][]int{
	"penyetoran":        {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleUser, domain.RoleStakeholder},
	"jenis_sampah":      {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleUser, domain.RoleStakeholder},
	"rekap_bsu":         {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder},
	"rekap_bsu_list":    {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder},
	"rekap_item_sampah": {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder},
	"rekap_rw":          {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder},
	"rekap_kecamatan":   {domain.RoleSuperAdmin, domain.RoleAdmin, domain.RoleStakeholder},
}

var exportNoKecamatanRequired = map[string]bool{
	"jenis_sampah":    true,
	"rekap_kecamatan": true,
	"rekap_bsu_list":  true,
}

type PDFExportService struct {
	reports repository.ReportRepository
	queue   repository.PDFQueueRepository
}

func NewPDFExportService(reports repository.ReportRepository, queue repository.PDFQueueRepository) *PDFExportService {
	return &PDFExportService{reports: reports, queue: queue}
}

func (s *PDFExportService) CanAccessType(reportType string, roleID int) bool {
	roles, ok := exportTypeRoles[reportType]
	if !ok {
		return false
	}
	for _, r := range roles {
		if r == roleID {
			return true
		}
	}
	return false
}

func (s *PDFExportService) QueueExport(ctx context.Context, reportType string, roleID int, createdBy string, f repository.ReportFilter) (int64, string, error) {
	if _, ok := exportTypeRoles[reportType]; !ok {
		return 0, "Tipe laporan tidak dikenal.", ErrExportUnknownType
	}
	if !s.CanAccessType(reportType, roleID) {
		return 0, "Forbidden", ErrExportForbidden
	}

	if reportType == "jenis_sampah" {
		if (f.MinDate != "" && f.MaxDate == "") || (f.MinDate == "" && f.MaxDate != "") {
			return 0, "Lengkapi kedua rentang tanggal (Dari Tanggal dan Sampai Tanggal) atau kosongkan keduanya.", ErrExportUnprocessable
		}
		rows, err := s.reports.ListJenisSampahRekap(ctx, f.MinDate, f.MaxDate)
		if err != nil {
			return 0, "Gagal menghitung baris laporan.", err
		}
		if len(rows) == 0 {
			return 0, "Tidak ada data yang cocok dengan filter ini.", ErrExportUnprocessable
		}
	} else {
		needsKec := !exportNoKecamatanRequired[reportType]
		if f.MinDate == "" || f.MaxDate == "" || (needsKec && f.Kecamatan == "") {
			if needsKec {
				return 0, "Pilih Kecamatan spesifik (bukan 'Semua Kecamatan') dan rentang tanggal (Dari Tanggal dan Sampai Tanggal) dulu sebelum export PDF.", ErrExportUnprocessable
			}
			return 0, "Pilih rentang tanggal (Dari Tanggal dan Sampai Tanggal) dulu sebelum export PDF.", ErrExportUnprocessable
		}

		rowCount, err := s.reports.CountReportRows(ctx, reportType, f)
		if err != nil {
			return 0, "Gagal menghitung baris laporan.", err
		}
		if rowCount == 0 {
			return 0, "Tidak ada data yang cocok dengan filter ini.", ErrExportUnprocessable
		}
		if rowCount > MaxPDFExportRows {
			return 0, fmt.Sprintf("Data terlalu banyak untuk di-export (%s baris, maksimum %s). Persempit rentang tanggal atau tambahkan filter.",
				repository.FormatIDNumber(float64(rowCount), 0), repository.FormatIDNumber(MaxPDFExportRows, 0)), ErrExportUnprocessable
		}
	}

	canSeeFinance := "1"
	if roleID == domain.RoleUser {
		canSeeFinance = "0"
	}
	canonicalFilters := map[string]string{
		"min_date":        f.MinDate,
		"max_date":        f.MaxDate,
		"id_bsu":          f.IDBSU,
		"kecamatan":       f.Kecamatan,
		"kelurahan":       f.Kelurahan,
		"rw":              f.RW,
		"status":          f.Status,
		"can_see_finance": canSeeFinance,
	}
	filtersBytes, _ := json.Marshal(canonicalFilters)
	filtersJSON := string(filtersBytes)

	// 24h cross-user deduplication for identical reportType + filters
	if existing, err := s.queue.FindReusableDoneJob(ctx, reportType, filtersJSON, time.Now().Add(-PDFReuseWindow)); err == nil && existing != nil {
		return existing.ID, "", nil
	}

	id, err := s.queue.CreateJob(ctx, reportType, filtersJSON, createdBy)
	if err != nil {
		return 0, "Gagal membuat antrian export PDF.", err
	}
	return id, "", nil
}

func (s *PDFExportService) GetJobForRole(ctx context.Context, jobID int64, roleID int) (*repository.PDFExportJob, error) {
	job, err := s.queue.FindJobByID(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if job == nil || !s.CanAccessType(job.ReportType, roleID) {
		return nil, ErrExportNotFound
	}
	// Prevent RoleUser from downloading a cached/queued PDF rendered with financial columns.
	if roleID == domain.RoleUser {
		var meta map[string]string
		if json.Unmarshal([]byte(job.Filters), &meta) == nil && meta["can_see_finance"] != "0" {
			return nil, ErrExportNotFound
		}
	}
	return job, nil
}
