package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/analytics"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/config"
	"github.com/samankhalife/mattermost-manager/internal/database"
	"github.com/samankhalife/mattermost-manager/internal/httpapi"
	"github.com/samankhalife/mattermost-manager/internal/incidents"
	"github.com/samankhalife/mattermost-manager/internal/integrations"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
	"github.com/samankhalife/mattermost-manager/internal/queue"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/runtimehealth"
	"github.com/samankhalife/mattermost-manager/internal/service"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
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
	if !cfg.SideEffectFence && !cfg.ShadowReadsOnly {
		if err := migrations.Run(ctx, db); err != nil {
			logger.Error("migration failed", "error", err)
			os.Exit(1)
		}
	}
	if cfg.JWTActiveKID == "" || cfg.JWTPrivateKeyFile == "" || cfg.JWTPublicKeysDir == "" {
		logger.Error("JWT authentication configuration is required")
		os.Exit(1)
	}
	privateKey, publicKeys, err := auth.LoadEd25519Keys(cfg.JWTPrivateKeyFile, cfg.JWTPublicKeysDir, cfg.JWTActiveKID)
	if err != nil {
		logger.Error("load JWT keys", "error", err)
		os.Exit(1)
	}
	authService, err := auth.NewService(db, auth.Config{Issuer: cfg.JWTIssuer, Audience: cfg.JWTAudience, ActiveKID: cfg.JWTActiveKID, PrivateKey: privateKey, PublicKeys: publicKeys, AccessTTL: cfg.JWTAccessTTL, RefreshTTL: cfg.JWTRefreshTTL, ClockSkew: cfg.JWTClockSkew, WSTicketTTL: cfg.JWTWSTicketTTL})
	if err != nil {
		logger.Error("initialize JWT authentication", "error", err)
		os.Exit(1)
	}
	analyticsService, err := analytics.New(db)
	if err != nil {
		logger.Error("initialize analytics", "error", err)
		os.Exit(1)
	}
	surveyService, err := surveys.New(db, analyticsService)
	if err != nil {
		logger.Error("initialize surveys", "error", err)
		os.Exit(1)
	}
	repos := repository.New(db)
	provider := mattermost.NewProvider(repos)
	var mm mattermost.Client = provider
	realtimeHub := httpapi.NewRealtimeHub()
	hostname, err := os.Hostname()
	if err != nil {
		logger.Error("determine API hostname", "error", err)
		os.Exit(1)
	}
	instanceID := fmt.Sprintf("%s/%d", hostname, os.Getpid())
	reporter, err := runtimehealth.NewReporter(db, runtimehealth.API, instanceID, cfg.RuntimeHeartbeatInterval)
	if err != nil {
		logger.Error("create API health reporter", "error", err)
		os.Exit(1)
	}
	if err = reporter.Register(ctx, map[string]any{"http_addr": cfg.HTTPAddr, "side_effect_fence": cfg.SideEffectFence, "shadow_reads_only": cfg.ShadowReadsOnly}); err != nil {
		logger.Error("register API health reporter", "error", err)
		os.Exit(1)
	}
	reporterDone := make(chan error, 1)
	go func() { reporterDone <- reporter.Run(ctx) }()
	dispatcher := &httpapi.RealtimeDispatcher{
		Store:        repos,
		Publisher:    realtimeHub,
		Owner:        instanceID,
		BatchSize:    cfg.WorkerConcurrency,
		LeaseFor:     cfg.WorkerLease,
		PollInterval: cfg.WorkerPoll,
		Retry:        repository.RetryOptions{BaseDelay: time.Second, MaxDelay: time.Minute},
		Logger:       logger,
	}
	dispatcherDone := make(chan error, 1)
	go func() { dispatcherDone <- dispatcher.Run(ctx) }()
	// RealtimeHub is process-local; run exactly one API replica while this dispatcher is enabled.
	logger.Info("realtime outbox dispatcher starting", "owner", dispatcher.Owner, "replicas", 1)
	ingestionSelection := &service.IngestionSelectionService{Channels: repos, Discovery: provider}
	channelIngestion := &httpapi.ChannelIngestionAdapter{Selection: ingestionSelection, Channels: repos, Discovery: provider}
	mattermostReconciler := &service.MattermostReconciler{DB: db, MM: provider}
	incidentService := incidents.New(db)
	queueStore := queue.New(db)
	var integrationService *integrations.Service
	if len(cfg.IntegrationEncryptionKey) > 0 {
		encryptor, err := integrations.NewEncryptor(cfg.IntegrationEncryptionKey, cfg.IntegrationEncryptionKeyVersion)
		if err != nil {
			logger.Error("initialize integration encryption", "error", err)
			os.Exit(1)
		}
		integrationService, err = integrations.New(db, encryptor)
		if err != nil {
			logger.Error("initialize integrations", "error", err)
			os.Exit(1)
		}
	}
	h := httpapi.NewHandler(httpapi.Dependencies{
		Agents: &service.AgentService{Agents: repos, Tags: repos, MM: mm}, Teams: &service.TeamService{Teams: repos, Agents: repos, Tags: repos, MM: mm}, AgentsRepo: repos, TeamsRepo: repos, Notifications: repos, MM: mm, MMProvider: provider, DB: db, Auth: authService, Analytics: analyticsService, Queue: queueStore, Surveys: surveyService, Incidents: incidentService, Integrations: integrationService, SideEffectFence: cfg.SideEffectFence, ShadowReadsOnly: cfg.ShadowReadsOnly, WebhookSecret: cfg.WebhookSecret, WebhookSecretRequired: cfg.WebhookSecretRequired, Realtime: realtimeHub, ChannelIngestion: channelIngestion, MattermostReconciler: mattermostReconciler,
	})
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: requestLog(logger, h), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("HTTP server starting", "address", cfg.HTTPAddr, "environment", cfg.AppEnv)
		errCh <- server.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server failed", "error", err)
			stop()
			<-dispatcherDone
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}
	stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	select {
	case err := <-dispatcherDone:
		if err != nil {
			logger.Error("realtime outbox dispatcher shutdown failed", "error", err)
			os.Exit(1)
		}
	case <-shutdownCtx.Done():
		logger.Error("realtime outbox dispatcher shutdown timed out")
		os.Exit(1)
	}
	select {
	case err := <-reporterDone:
		if err != nil {
			logger.Error("API health reporter shutdown failed", "error", err)
		}
	case <-shutdownCtx.Done():
		logger.Error("API health reporter shutdown timed out")
	}
}
func requestLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = fmt.Sprintf("%d", time.Now().UnixNano())
		}
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' https://unpkg.com; style-src 'self'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
		logger.Info("request complete", "request_id", requestID, "method", r.Method, "path", r.URL.Path, "duration", time.Since(started).String())
	})
}
