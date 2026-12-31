package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"bsip-backend/internal/config"
	"bsip-backend/internal/db"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/storage"
	"bsip-backend/internal/worker"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg := config.Load()

	sqlDB, err := db.OpenMySQL(cfg)
	if err != nil {
		slog.Error("failed initializing mysql", "error", err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	store, err := storage.NewHybridStorage(cfg)
	if err != nil {
		slog.Error("failed initializing storage", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	w := worker.NewPDFWorker(
		repository.NewMySQLPDFQueueRepo(sqlDB),
		repository.NewMySQLReportRepo(sqlDB),
		store,
	)
	w.Run(ctx)
}
