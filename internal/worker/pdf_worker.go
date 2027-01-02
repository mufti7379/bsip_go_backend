package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"bsip-backend/internal/pdf"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"
)

const (
	PDFBatchSize       = 1
	PDFIdleSleep       = 2 * time.Second
	PDFMaxAttempts     = 2
	PDFLeaseTimeout    = 10 * time.Minute
	PDFRetentionWindow = 24 * time.Hour
	PDFCleanupInterval = time.Hour
)

type PDFWorker struct {
	queue   repository.PDFQueueRepository
	reports repository.ReportRepository
	storage storage.Service
}

func NewPDFWorker(queue repository.PDFQueueRepository, reports repository.ReportRepository, store storage.Service) *PDFWorker {
	return &PDFWorker{queue: queue, reports: reports, storage: store}
}

func (w *PDFWorker) Run(ctx context.Context) {
	slog.Info("pdf export worker started")
	lastRecover := time.Time{}
	lastCleanup := time.Time{}

	for {
		select {
		case <-ctx.Done():
			slog.Info("pdf export worker stopped")
			return
		default:
		}

		if time.Since(lastRecover) >= time.Minute {
			if n, err := w.queue.RecoverStaleProcessing(ctx, PDFLeaseTimeout); err == nil && n > 0 {
				slog.Warn("recovered stale pdf jobs", "count", n)
			}
			lastRecover = time.Now()
		}

		processed := w.ProcessBatch(ctx)

		if time.Since(lastCleanup) >= PDFCleanupInterval {
			w.CleanupOldJobs(ctx)
			lastCleanup = time.Now()
		}

		if processed == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(PDFIdleSleep):
			}
		}
	}
}

func (w *PDFWorker) ProcessBatch(ctx context.Context) int {
	jobs, err := w.queue.FetchPending(ctx, PDFBatchSize)
	if err != nil {
		slog.Error("fetch pending pdf jobs failed", "error", err)
		return 0
	}
	claimed := 0
	for _, job := range jobs {
		ok, err := w.queue.ClaimJob(ctx, job.ID)
		if err != nil || !ok {
			continue
		}
		claimed++
		w.ProcessOne(ctx, job)
	}
	return claimed
}

func (w *PDFWorker) ProcessOne(ctx context.Context, job repository.PDFExportJob) {
	var f repository.ReportFilter
	_ = json.Unmarshal([]byte(job.Filters), &f)
	f.Length = -1 // fetch all matching rows (already guarded <= 2000 on enqueue)

	canSeeFinance := true
	var filterMeta map[string]string
	if json.Unmarshal([]byte(job.Filters), &filterMeta) == nil && filterMeta["can_see_finance"] == "0" {
		canSeeFinance = false
	}

	var built *pdf.BuiltReportPDF
	var err error
	if job.ReportType == "jenis_sampah" {
		rows, qErr := w.reports.ListJenisSampahRekap(ctx, f.MinDate, f.MaxDate)
		if qErr != nil {
			w.fail(ctx, job, fmt.Errorf("query jenis sampah rows: %w", qErr))
			return
		}
		built, err = pdf.RenderJenisSampahPDFWithFinance(rows, f.MinDate, f.MaxDate, canSeeFinance)
	} else {
		_, _, rows, _, qErr := w.reports.QueryDataTablePage(ctx, job.ReportType, f, canSeeFinance)
		if qErr != nil {
			w.fail(ctx, job, fmt.Errorf("query report rows: %w", qErr))
			return
		}
		built, err = pdf.RenderTabularReportPDFWithFinance(job.ReportType, f, rows, canSeeFinance)
	}
	if err != nil {
		w.fail(ctx, job, fmt.Errorf("render pdf: %w", err))
		return
	}

	key := fmt.Sprintf("pdf_exports/%d.pdf", job.ID)
	if err := w.storage.UploadObject(ctx, key, built.Bytes, "application/pdf"); err != nil {
		w.fail(ctx, job, fmt.Errorf("upload pdf: %w", err))
		return
	}

	if err := w.queue.CompleteJob(ctx, job.ID, built.Filename); err != nil {
		w.fail(ctx, job, fmt.Errorf("mark pdf job done: %w", err))
		return
	}

	slog.Info("pdf export job completed", "job_id", job.ID, "type", job.ReportType, "file", built.Filename, "bytes", len(built.Bytes))
}

func (w *PDFWorker) CleanupOldJobs(ctx context.Context) int {
	old, err := w.queue.FindExpiredJobs(ctx, time.Now().Add(-PDFRetentionWindow))
	if err != nil || len(old) == 0 {
		return 0
	}
	ids := make([]int64, 0, len(old))
	for _, j := range old {
		_ = w.storage.DeleteObject(ctx, fmt.Sprintf("pdf_exports/%d.pdf", j.ID))
		ids = append(ids, j.ID)
	}
	_ = w.queue.DeleteJobsByIDs(ctx, ids)
	slog.Info("cleaned up expired pdf jobs", "count", len(ids))
	return len(ids)
}

func (w *PDFWorker) fail(ctx context.Context, job repository.PDFExportJob, err error) {
	attempts := job.Attempts + 1
	permanent := attempts >= PDFMaxAttempts
	_ = w.queue.RecordFailure(ctx, job.ID, attempts, permanent, err.Error())
	slog.Error("pdf export job failed", "job_id", job.ID, "type", job.ReportType, "attempts", attempts, "permanent", permanent, "error", err)
}
