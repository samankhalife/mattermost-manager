package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/config"
	"github.com/samankhalife/mattermost-manager/internal/database"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/runtimehealth"
	"github.com/samankhalife/mattermost-manager/internal/service"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
)

type eventStore interface {
	ClaimMattermostEvents(context.Context, repository.ClaimOptions) ([]repository.MattermostEvent, error)
	FailMattermostEvent(context.Context, repository.MattermostEvent, error, repository.RetryOptions) error
}

type eventProcessor interface {
	Process(context.Context, service.MattermostInboxEvent) error
}

type processorConfig struct {
	Owner       string
	Concurrency int
	LeaseFor    time.Duration
	Poll        time.Duration
	Retry       repository.RetryOptions
}

type processorLoop struct {
	store     eventStore
	processor eventProcessor
	config    processorConfig
	logger    *slog.Logger
}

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
		logger.Error("determine processor hostname", "error", err)
		os.Exit(1)
	}
	instanceID := fmt.Sprintf("%s/%d", hostname, os.Getpid())
	reporter, err := runtimehealth.NewReporter(db, runtimehealth.Processor, instanceID, cfg.RuntimeHeartbeatInterval)
	if err != nil {
		logger.Error("create processor health reporter", "error", err)
		os.Exit(1)
	}
	if err = reporter.Register(ctx, map[string]any{"concurrency": intEnv("PROCESSOR_CONCURRENCY", cfg.WorkerConcurrency)}); err != nil {
		logger.Error("register processor health reporter", "error", err)
		os.Exit(1)
	}
	if cfg.SideEffectFence || cfg.ShadowReadsOnly {
		if err = reporter.SetDisabled(ctx, map[string]any{"reason": "side_effect_fence"}); err != nil {
			logger.Error("disable processor health reporter", "error", err)
		}
		logger.Info("mattermost event processor disabled by side-effect fence")
		return
	}
	reporterDone := make(chan error, 1)
	go func() { reporterDone <- reporter.Run(ctx) }()
	surveyService, err := surveys.New(db, nil)
	if err != nil {
		logger.Error("initialize survey processor", "error", err)
		os.Exit(1)
	}
	loop := processorLoop{
		store:     repository.New(db),
		processor: &service.MattermostEventProcessor{DB: db, Surveys: surveyService},
		config: processorConfig{
			Owner:       instanceID,
			Concurrency: intEnv("PROCESSOR_CONCURRENCY", cfg.WorkerConcurrency),
			LeaseFor:    durationEnv("PROCESSOR_LEASE", cfg.WorkerLease),
			Poll:        durationEnv("PROCESSOR_POLL", cfg.WorkerPoll),
			Retry: repository.RetryOptions{
				BaseDelay: durationEnv("PROCESSOR_RETRY_BASE", time.Second),
				MaxDelay:  durationEnv("PROCESSOR_RETRY_MAX", time.Minute),
			},
		},
		logger: logger,
	}
	if loop.config.Retry.MaxDelay < loop.config.Retry.BaseDelay {
		loop.config.Retry.MaxDelay = loop.config.Retry.BaseDelay
	}
	logger.Info("mattermost event processor starting", "owner", loop.config.Owner, "concurrency", loop.config.Concurrency)
	if err := loop.run(ctx); err != nil {
		logger.Error("mattermost event processor failed", "error", err)
		os.Exit(1)
	}
	logger.Info("mattermost event processor stopped")
	if reportErr := <-reporterDone; reportErr != nil {
		logger.Error("processor health reporter stopped", "error", reportErr)
	}
}

func (l processorLoop) run(ctx context.Context) error {
	for {
		if err := l.runBatch(ctx); err != nil && ctx.Err() == nil {
			l.logger.Error("claim mattermost event batch", "error", err)
		}
		if ctx.Err() != nil {
			return nil
		}
		if !waitForNextPoll(ctx, l.config.Poll) {
			return nil
		}
	}
}

func (l processorLoop) runBatch(ctx context.Context) error {
	events, err := l.store.ClaimMattermostEvents(ctx, repository.ClaimOptions{
		Owner: l.config.Owner, LeaseFor: l.config.LeaseFor, Limit: l.config.Concurrency,
	})
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	for _, event := range events {
		event := event
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A claimed event must be brought to a terminal/retryable state even when a
			// signal stops subsequent claims. The loop waits for these goroutines before
			// returning, which makes shutdown graceful.
			if err := l.processor.Process(context.Background(), service.MattermostInboxEvent{ID: event.ID, RawEvent: event.RawEvent}); err != nil {
				if failErr := l.store.FailMattermostEvent(context.Background(), event, err, l.config.Retry); failErr != nil {
					l.logger.Error("record mattermost event processing failure", "event_id", event.ID, "error", failErr)
					return
				}
				l.logger.Warn("mattermost event processing failed", "event_id", event.ID)
			}
		}()
	}
	wg.Wait()
	return nil
}

func waitForNextPoll(ctx context.Context, poll time.Duration) bool {
	if poll <= 0 {
		poll = time.Second
	}
	timer := time.NewTimer(poll)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return fallback
	}
	return duration
}

func intEnv(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}
