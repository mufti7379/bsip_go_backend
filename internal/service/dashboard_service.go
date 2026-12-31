package service

import (
	"context"
	"encoding/json"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/repository"
)

type DashboardPayload struct {
	Counts      repository.OverviewCounts         `json:"counts"`
	TotalBerat  float64                           `json:"total_berat"`
	Akt         repository.AktivitasCounts        `json:"akt"`
	Bulanan     []repository.StatistikBulananItem `json:"bulanan"`
	Banding     repository.PerbandinganBulan      `json:"banding"`
	Aktivitas   []repository.AktivitasRow         `json:"aktivitas"`
}

type DashboardService struct {
	repo  repository.DashboardRepository
	cache cache.Store
}

func NewDashboardService(repo repository.DashboardRepository, cacheStore cache.Store) *DashboardService {
	return &DashboardService{repo: repo, cache: cacheStore}
}

func (s *DashboardService) GetDashboard(ctx context.Context) (*DashboardPayload, error) {
	todayKey := time.Now().Format("2006-01-02")

	var counts repository.OverviewCounts
	if !s.readCache(ctx, "dashboard_overview_counts", &counts) {
		var err error
		if counts, err = s.repo.GetOverviewCounts(ctx); err != nil {
			return nil, err
		}
		s.writeCache(ctx, "dashboard_overview_counts", counts, 60*time.Second)
	}

	var totalBerat float64
	if !s.readCache(ctx, "dashboard_total_berat", &totalBerat) {
		var err error
		if totalBerat, err = s.repo.GetTotalBerat(ctx); err != nil {
			return nil, err
		}
		s.writeCache(ctx, "dashboard_total_berat", totalBerat, 60*time.Second)
	}

	var akt repository.AktivitasCounts
	if !s.readCache(ctx, "dashboard_aktivitas_counts", &akt) {
		var err error
		if akt, err = s.repo.GetAktivitasCounts(ctx); err != nil {
			return nil, err
		}
		s.writeCache(ctx, "dashboard_aktivitas_counts", akt, 60*time.Second)
	}

	var bulanan []repository.StatistikBulananItem
	if !s.readCache(ctx, "dashboard_bulanan_"+todayKey, &bulanan) {
		var err error
		if bulanan, err = s.repo.GetStatistikBulanan(ctx); err != nil {
			return nil, err
		}
		s.writeCache(ctx, "dashboard_bulanan_"+todayKey, bulanan, 120*time.Second)
	}

	var banding repository.PerbandinganBulan
	if !s.readCache(ctx, "dashboard_perbandingan_"+todayKey, &banding) {
		var err error
		if banding, err = s.repo.GetPerbandinganBulan(ctx); err != nil {
			return nil, err
		}
		s.writeCache(ctx, "dashboard_perbandingan_"+todayKey, banding, 60*time.Second)
	}

	aktivitas, err := s.repo.GetAktivitasTerbaru(ctx, 100)
	if err != nil {
		return nil, err
	}

	return &DashboardPayload{
		Counts:     counts,
		TotalBerat: totalBerat,
		Akt:        akt,
		Bulanan:    bulanan,
		Banding:    banding,
		Aktivitas:  aktivitas,
	}, nil
}

func (s *DashboardService) readCache(ctx context.Context, key string, dst any) bool {
	if s.cache == nil {
		return false
	}
	raw, ok, err := s.cache.Get(ctx, key)
	if err != nil || !ok || raw == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (s *DashboardService) writeCache(ctx context.Context, key string, val any, ttl time.Duration) {
	if s.cache == nil {
		return
	}
	if b, err := json.Marshal(val); err == nil {
		_ = s.cache.Set(ctx, key, string(b), ttl)
	}
}
