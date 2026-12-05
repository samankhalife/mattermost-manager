package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/analytics"
	"github.com/samankhalife/mattermost-manager/internal/config"
	"github.com/samankhalife/mattermost-manager/internal/database"
	"github.com/samankhalife/mattermost-manager/internal/jobs"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
	"github.com/samankhalife/mattermost-manager/internal/queue"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/runtimehealth"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		logger.Error("database startup failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if err = migrations.Run(ctx, db); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(1)
	}
	hostname, err := os.Hostname()
	if err != nil {
		logger.Error("determine worker hostname", "error", err)
		os.Exit(1)
	}
	reporter, err := runtimehealth.NewReporter(db, runtimehealth.Worker, fmt.Sprintf("%s/%d", hostname, os.Getpid()), cfg.RuntimeHeartbeatInterval)
	if err != nil {
		logger.Error("create worker health reporter", "error", err)
		os.Exit(1)
	}
	if err = reporter.Register(ctx, map[string]any{"concurrency": cfg.WorkerConcurrency}); err != nil {
		logger.Error("register worker health reporter", "error", err)
		os.Exit(1)
	}
	if cfg.SideEffectFence || cfg.ShadowReadsOnly {
		if err = reporter.SetDisabled(ctx, map[string]any{"reason": "side_effect_fence"}); err != nil {
			logger.Error("disable worker health reporter", "error", err)
		}
		logger.Info("worker disabled by side-effect fence")
		return
	}
	reporterDone := make(chan error, 1)
	go func() { reporterDone <- reporter.Run(ctx) }()
	repos := repository.New(db)
	var mm mattermost.API = mattermost.NewProvider(repos)
	store := queue.New(db)
	analyticsService, err := analytics.New(db)
	if err != nil {
		logger.Error("initialize analytics worker", "error", err)
		os.Exit(1)
	}
	handlers := jobs.Handlers{DB: db, MM: mm, Notifications: repos, Queue: store, Analytics: analyticsService}
	if err = handlers.SeedAnalyticsMaintenance(ctx, time.Now()); err != nil {
		logger.Error("seed analytics maintenance", "error", err)
		os.Exit(1)
	}
	logger.Info("worker starting", "concurrency", cfg.WorkerConcurrency)
	if err = (&queue.Worker{Store: store, Handlers: handlers.Map(), Concurrency: cfg.WorkerConcurrency, LeaseFor: cfg.WorkerLease, PollInterval: cfg.WorkerPoll, Logger: logger}).Run(ctx); err != nil {
		logger.Error("worker failed", "error", err)
		os.Exit(1)
	}
	logger.Info("worker stopped")
	if reportErr := <-reporterDone; reportErr != nil {
		logger.Error("worker health reporter stopped", "error", reportErr)
	}
}
