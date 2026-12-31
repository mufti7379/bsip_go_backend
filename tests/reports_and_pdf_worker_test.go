package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"bsip-backend/internal/cache"
	"bsip-backend/internal/config"
	"bsip-backend/internal/domain"
	"bsip-backend/internal/pdf"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/worker"
)

type stubDashboardRepo struct {
	overviewCalls int
	events        []repository.CalendarEvent
}

func (s *stubDashboardRepo) GetOverviewCounts(context.Context) (repository.OverviewCounts, error) {
	s.overviewCalls++
	return repository.OverviewCounts{BSU: 150, Lapak: 12, Korlap: 54, Korwil: 12, Pengurus: 6}, nil
}
func (s *stubDashboardRepo) GetTotalBerat(context.Context) (float64, error) { return 45000.5, nil }
func (s *stubDashboardRepo) GetAktivitasCounts(context.Context) (repository.AktivitasCounts, error) {
	return repository.AktivitasCounts{Harian: 5, Mingguan: 20, Bulanan: 80}, nil
}
func (s *stubDashboardRepo) GetStatistikBulanan(context.Context) ([]repository.StatistikBulananItem, error) {
	return []repository.StatistikBulananItem{{YM: "2026-07", TotalKg: 1200}}, nil
}
func (s *stubDashboardRepo) GetPerbandinganBulan(context.Context) (repository.PerbandinganBulan, error) {
	return repository.PerbandinganBulan{Hari: 15, BeratIni: 600, BeratLalu: 500}, nil
}
func (s *stubDashboardRepo) GetAktivitasTerbaru(context.Context, int) ([]repository.AktivitasRow, error) {
	return []repository.AktivitasRow{{ID: 1, NamaBSU: "BSU Patriot"}}, nil
}
func (s *stubDashboardRepo) ListCalendarEvents(context.Context) ([]repository.CalendarEvent, error) {
	return s.events, nil
}
func (s *stubDashboardRepo) SaveCalendarEvent(_ context.Context, ev repository.CalendarEvent) error {
	s.events = append(s.events, ev)
	return nil
}
func (s *stubDashboardRepo) DeleteCalendarEvent(context.Context, int64) error { return nil }

type stubReportRepo struct {
	rowCount int
	rows     []map[string]any
}

func (s *stubReportRepo) CountReportRows(context.Context, string, repository.ReportFilter) (int, error) {
	return s.rowCount, nil
}
func (s *stubReportRepo) QueryDataTablePage(context.Context, string, repository.ReportFilter, bool) (int, int, []map[string]any, map[string]any, error) {
	return len(s.rows), len(s.rows), s.rows, nil, nil
}
func (s *stubReportRepo) ListJenisSampahRekap(context.Context, string, string) ([]repository.JenisSampahRow, error) {
	return []repository.JenisSampahRow{
		{ID: 1, JenisSampah: "Organik", TipeSampah: "Organik", NamaSampah: "Sisa Makanan", TotalBerat: 100.5, HargaBeliNasabah: 500, TotalNilai: 50250},
	}, nil
}

type memPDFQueueRepo struct {
	next int64
	jobs map[int64]*repository.PDFExportJob
}

func newMemPDFQueueRepo() *memPDFQueueRepo {
	return &memPDFQueueRepo{jobs: make(map[int64]*repository.PDFExportJob)}
}
func (r *memPDFQueueRepo) FindReusableDoneJob(_ context.Context, reportType, filtersJSON string, since time.Time) (*repository.PDFExportJob, error) {
	for _, j := range r.jobs {
		if j.ReportType == reportType && j.Filters == filtersJSON && j.Status == "done" && j.CreatedAt.After(since) {
			cp := *j
			return &cp, nil
		}
	}
	return nil, nil
}
func (r *memPDFQueueRepo) CreateJob(_ context.Context, reportType, filtersJSON, createdBy string) (int64, error) {
	r.next++
	r.jobs[r.next] = &repository.PDFExportJob{
		ID: r.next, ReportType: reportType, Filters: filtersJSON, Status: "pending", CreatedBy: createdBy, CreatedAt: time.Now(),
	}
	return r.next, nil
}
func (r *memPDFQueueRepo) FindJobByID(_ context.Context, id int64) (*repository.PDFExportJob, error) {
	if j, ok := r.jobs[id]; ok {
		cp := *j
		return &cp, nil
	}
	return nil, nil
}
func (r *memPDFQueueRepo) RecoverStaleProcessing(context.Context, time.Duration) (int64, error) {
	return 0, nil
}
func (r *memPDFQueueRepo) FetchPending(_ context.Context, limit int) ([]repository.PDFExportJob, error) {
	var out []repository.PDFExportJob
	for _, j := range r.jobs {
		if j.Status == "pending" && len(out) < limit {
			out = append(out, *j)
		}
	}
	return out, nil
}
func (r *memPDFQueueRepo) ClaimJob(_ context.Context, id int64) (bool, error) {
	j, ok := r.jobs[id]
	if !ok || j.Status != "pending" {
		return false, nil
	}
	j.Status = "processing"
	return true, nil
}
func (r *memPDFQueueRepo) CompleteJob(_ context.Context, id int64, filename string) error {
	r.jobs[id].Status = "done"
	r.jobs[id].ResultFilename = &filename
	return nil
}
func (r *memPDFQueueRepo) RecordFailure(_ context.Context, id int64, attempts int, permanent bool, errMsg string) error {
	r.jobs[id].Attempts = attempts
	r.jobs[id].ErrorMessage = &errMsg
	if permanent {
		r.jobs[id].Status = "failed"
	} else {
		r.jobs[id].Status = "pending"
	}
	return nil
}
func (r *memPDFQueueRepo) FindExpiredJobs(_ context.Context, cutoff time.Time) ([]repository.PDFExportJob, error) {
	var out []repository.PDFExportJob
	for _, j := range r.jobs {
		if j.CreatedAt.Before(cutoff) {
			out = append(out, *j)
		}
	}
	return out, nil
}
func (r *memPDFQueueRepo) DeleteJobsByIDs(_ context.Context, ids []int64) error {
	for _, id := range ids {
		delete(r.jobs, id)
	}
	return nil
}

func TestDashboardReportsPdfQueueAndPdfWorker(t *testing.T) {
	ctx := context.Background()

	// 1. Dashboard service caches overview counts across 2 calls
	dRepo := &stubDashboardRepo{}
	dSvc := service.NewDashboardService(dRepo, cache.NewMemoryStore())
	if _, err := dSvc.GetDashboard(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := dSvc.GetDashboard(ctx); err != nil {
		t.Fatal(err)
	}
	if dRepo.overviewCalls != 1 {
		t.Fatalf("expected dashboard overview cached (1 call), got %d", dRepo.overviewCalls)
	}

	// 2. FormatIDNumber matches Indonesian locale formatting
	if got := repository.FormatIDNumber(1234567.5, 2); got != "1.234.567,50" {
		t.Fatalf("expected 1.234.567,50, got %q", got)
	}

	// 3. Sync Jenis Sampah PDF renders valid PDF bytes
	builtSync, err := pdf.RenderJenisSampahPDF([]repository.JenisSampahRow{
		{ID: 1, JenisSampah: "Organik", TipeSampah: "Organik", NamaSampah: "Sisa Makanan", TotalBerat: 50.25, TotalNilai: 25125},
	}, "2026-07-01", "2026-07-31")
	if err != nil || !strings.HasPrefix(string(builtSync.Bytes), "%PDF-") {
		t.Fatalf("expected valid sync PDF, err=%v", err)
	}

	// 4. Async PDF Export Queue guards (kecamatan required, max 2000 rows, role check, 24h dedup) + Worker
	tmpDir := t.TempDir()
	cfg := &config.Config{WritableDir: tmpDir + "/writable", PublicUploadsDir: tmpDir + "/uploads"}
	store, _ := storage.NewHybridStorage(cfg)
	repRepo := &stubReportRepo{
		rowCount: 2500,
		rows: []map[string]any{
			{"kecamatan": "Bekasi Barat", "jumlah_bsu": 25, "jumlah_rw": 10, "jumlah_setor": 80, "total_berat": "1.200,50", "total_nilai": "3.500.000"},
		},
	}
	qRepo := newMemPDFQueueRepo()
	expSvc := service.NewPDFExportService(repRepo, qRepo)

	// Role 3 (User) cannot queue rekap_kecamatan -> forbidden
	if _, _, err := expSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleUser, "u@bsip.id", repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"}); err != service.ErrExportForbidden {
		t.Fatalf("expected forbidden for Role 3 on rekap_kecamatan, got %v", err)
	}
	// Missing kecamatan on penyetoran -> 422
	if _, _, err := expSvc.QueueExport(ctx, "penyetoran", domain.RoleAdmin, "a@bsip.id", repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"}); err != service.ErrExportUnprocessable {
		t.Fatalf("expected 422 missing kecamatan on penyetoran, got %v", err)
	}
	// > 2000 rows -> 422
	if _, _, err := expSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "a@bsip.id", repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"}); err != service.ErrExportUnprocessable {
		t.Fatalf("expected 422 over MAX_EXPORT_ROWS=2000, got %v", err)
	}

	// Valid enqueue -> worker processes -> 2nd identical enqueue deduplicates to same job_id!
	repRepo.rowCount = 10
	jobID1, _, err := expSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleAdmin, "a@bsip.id", repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"})
	if err != nil || jobID1 != 1 {
		t.Fatalf("expected jobID 1, got %d err=%v", jobID1, err)
	}

	pw := worker.NewPDFWorker(qRepo, repRepo, store)
	if n := pw.ProcessBatch(ctx); n != 1 || qRepo.jobs[1].Status != "done" {
		t.Fatalf("expected PDF worker to complete job 1, got n=%d status=%s", n, qRepo.jobs[1].Status)
	}
	pdfBytes, err := store.DownloadObject(ctx, "pdf_exports/1.pdf")
	if err != nil || !strings.HasPrefix(string(pdfBytes), "%PDF-") {
		t.Fatalf("expected stored PDF bytes, err=%v", err)
	}

	// Cross-user dedup within 24h returns jobID1
	jobID2, _, err := expSvc.QueueExport(ctx, "rekap_kecamatan", domain.RoleStakeholder, "s@bsip.id", repository.ReportFilter{MinDate: "2026-07-01", MaxDate: "2026-07-31"})
	if err != nil || jobID2 != jobID1 {
		t.Fatalf("expected 24h dedup to reuse job %d, got %d err=%v", jobID1, jobID2, err)
	}

	// Cleanup expires jobs older than 24h
	qRepo.jobs[1].CreatedAt = time.Now().Add(-25 * time.Hour)
	if cleaned := pw.CleanupOldJobs(ctx); cleaned != 1 {
		t.Fatalf("expected 1 expired pdf job cleaned, got %d", cleaned)
	}
}
