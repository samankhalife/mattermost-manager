// Command ingester is the sole long-lived Mattermost WebSocket consumer. It
// persists accepted events before any downstream processing is attempted.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/config"
	"github.com/samankhalife/mattermost-manager/internal/database"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
	"github.com/samankhalife/mattermost-manager/internal/runtimehealth"
)

type activeIngestion struct {
	serverURL  string
	token      string
	timeout    time.Duration
	retries    int
	channels   map[string]int64
	ownUserIDs map[string]struct{}
}

type rawPostEvent struct {
	Type       mattermost.PostEventType `json:"type"`
	Post       mattermost.Post          `json:"post"`
	ChannelID  string                   `json:"channel_id"`
	TeamID     string                   `json:"team_id"`
	SenderName string                   `json:"sender_name"`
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
	if err := migrations.Run(ctx, db); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(1)
	}
	hostname, err := os.Hostname()
	if err != nil {
		logger.Error("determine ingester hostname", "error", err)
		os.Exit(1)
	}
	reporter, err := runtimehealth.NewReporter(db, runtimehealth.Ingester, fmt.Sprintf("%s/%d", hostname, os.Getpid()), cfg.RuntimeHeartbeatInterval)
	if err != nil {
		logger.Error("create ingester health reporter", "error", err)
		os.Exit(1)
	}
	if err = reporter.Register(ctx, nil); err != nil {
		logger.Error("register ingester health reporter", "error", err)
		os.Exit(1)
	}
	if cfg.SideEffectFence || cfg.ShadowReadsOnly {
		if err = reporter.SetDisabled(ctx, map[string]any{"reason": "side_effect_fence"}); err != nil {
			logger.Error("disable ingester health reporter", "error", err)
		}
		logger.Info("ingester disabled by side-effect fence")
		return
	}
	reporterDone := make(chan error, 1)
	go func() { reporterDone <- reporter.Run(ctx) }()

	logger.Info("ingester supervisor starting")
	runSupervisor(ctx, db, logger)
	logger.Info("ingester stopped")
	if reportErr := <-reporterDone; reportErr != nil {
		logger.Error("ingester health reporter stopped", "error", reportErr)
	}
}

func runSupervisor(ctx context.Context, db *sql.DB, logger *slog.Logger) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var active activeIngestion
	var cancel context.CancelFunc
	var done <-chan error
	var lifecycle <-chan mattermost.ConnectionEvent
	stopClient := func() {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
		cancel, done, lifecycle = nil, nil, nil
	}
	defer stopClient()
	for {
		next, err := loadActiveIngestion(ctx, db)
		if err != nil && !errors.Is(err, errIngestionDisabled) {
			logger.Error("load active Mattermost ingestion configuration failed", "error", err)
			if statusErr := updateConnectionStatus(ctx, db, "error", err); statusErr != nil {
				logger.Error("persist Mattermost ingestion error status failed", "error", statusErr)
			}
		}
		if errors.Is(err, errIngestionDisabled) || err != nil {
			stopClient()
		} else if done == nil || !reflect.DeepEqual(active, next) {
			stopClient()
			active = next
			client, clientErr := mattermost.NewWebSocketClient(mattermost.Config{URL: next.serverURL, Token: next.token, Timeout: next.timeout, RetryCount: next.retries})
			if clientErr != nil {
				logger.Error("create Mattermost WebSocket client failed", "error", clientErr)
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "error", fmt.Errorf("initialize Mattermost WebSocket client: %w", clientErr)))
			} else {
				clientCtx, clientCancel := context.WithCancel(ctx)
				cancel = clientCancel
				result := make(chan error, 1)
				done = result
				lifecycleEvents := make(chan mattermost.ConnectionEvent, 16)
				lifecycle = lifecycleEvents
				client.SetConnectionHandler(func(event mattermost.ConnectionEvent) {
					select {
					case lifecycleEvents <- event:
					case <-clientCtx.Done():
					}
				})
				logger.Info("ingester connection starting", "enabled_channels", len(next.channels))
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "connecting", nil))
				go func(snapshot activeIngestion) {
					result <- client.Run(clientCtx, func(eventCtx context.Context, event mattermost.PostEvent) {
						if !shouldIngest(event, snapshot.channels, snapshot.ownUserIDs) {
							return
						}
						if err := enqueue(eventCtx, db, event); err != nil {
							logger.Error("persist Mattermost event failed", "error", err)
							return
						}
						if err := updateLastEventAt(eventCtx, db); err != nil {
							logger.Error("update Mattermost ingestion event timestamp failed", "error", err)
						}
					})
				}(next)
			}
		}
		select {
		case <-ctx.Done():
			return
		case event := <-lifecycle:
			switch event.Type {
			case mattermost.ConnectionConnected:
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "connected", nil))
			case mattermost.ConnectionDisconnected:
				logger.Warn("Mattermost WebSocket connection lost", "error", event.Error)
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "error", event.Error))
			}
		case runErr := <-done:
			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				logger.Error("Mattermost WebSocket client stopped", "error", runErr)
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "error", runErr))
			} else {
				logStatusUpdateError(logger, updateConnectionStatus(ctx, db, "disconnected", nil))
			}
			cancel, done, lifecycle = nil, nil, nil
		case <-ticker.C:
		}
	}
}

var errIngestionDisabled = errors.New("Mattermost realtime ingestion is disabled")

func loadActiveIngestion(ctx context.Context, db *sql.DB) (activeIngestion, error) {
	var result activeIngestion
	var enabled bool
	if err := db.QueryRowContext(ctx, `SELECT enabled FROM mattermost_realtime_ingestion_settings WHERE singleton=TRUE`).Scan(&enabled); err != nil {
		return activeIngestion{}, fmt.Errorf("query Mattermost ingestion switch: %w", err)
	}
	if !enabled {
		return activeIngestion{}, errIngestionDisabled
	}
	// api_token is read only into this process and is deliberately never logged.
	var rawSettings []byte
	err := db.QueryRowContext(ctx, `
		SELECT config.server_url, config.api_token, COALESCE(config.default_settings, '{}'::jsonb)
		FROM mattermost_realtime_ingestion_settings AS settings
		JOIN mattermost_configs AS config ON config.is_active = TRUE
		WHERE settings.singleton = TRUE AND settings.enabled = TRUE
		ORDER BY config.id DESC
		LIMIT 1`).Scan(&result.serverURL, &result.token, &rawSettings)
	if errors.Is(err, sql.ErrNoRows) {
		return activeIngestion{}, errors.New("no active Mattermost ingestion configuration")
	}
	if err != nil {
		return activeIngestion{}, fmt.Errorf("query active Mattermost ingestion configuration: %w", err)
	}
	if result.serverURL == "" || result.token == "" {
		return activeIngestion{}, errors.New("active Mattermost ingestion configuration is incomplete")
	}
	var defaults struct {
		RequestTimeoutSeconds int `json:"request_timeout_seconds"`
		RetryCount            int `json:"retry_count"`
	}
	if err := json.Unmarshal(rawSettings, &defaults); err != nil {
		return activeIngestion{}, fmt.Errorf("decode active Mattermost settings: %w", err)
	}
	if defaults.RequestTimeoutSeconds > 0 {
		result.timeout = time.Duration(defaults.RequestTimeoutSeconds) * time.Second
	}
	if result.timeout <= 0 {
		result.timeout = 10 * time.Second
	}
	if defaults.RetryCount >= 0 {
		result.retries = defaults.RetryCount
	}
	result.channels = make(map[string]int64)
	result.ownUserIDs = make(map[string]struct{})
	rows, err := db.QueryContext(ctx, `
		SELECT included.mattermost_channel_id, ''
		FROM mattermost_realtime_included_channels AS included
		WHERE included.enabled = TRUE`)
	if err != nil {
		return activeIngestion{}, fmt.Errorf("query enabled Mattermost ingestion channels: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var channelID, userID string
		if err := rows.Scan(&channelID, &userID); err != nil {
			return activeIngestion{}, fmt.Errorf("scan enabled Mattermost ingestion channel: %w", err)
		}
		if channelID != "" {
			result.channels[channelID] = 1
		}
		if userID != "" {
			result.ownUserIDs[userID] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return activeIngestion{}, fmt.Errorf("iterate enabled Mattermost ingestion channels: %w", err)
	}
	agentRows, err := db.QueryContext(ctx, `SELECT mattermost_user_id FROM agents WHERE status='active' AND mattermost_user_id IS NOT NULL AND mattermost_user_id<>''`)
	if err != nil {
		return activeIngestion{}, fmt.Errorf("query active managed Agent IDs: %w", err)
	}
	defer agentRows.Close()
	for agentRows.Next() {
		var userID string
		if err := agentRows.Scan(&userID); err != nil {
			return activeIngestion{}, fmt.Errorf("scan active managed Agent ID: %w", err)
		}
		result.ownUserIDs[userID] = struct{}{}
	}
	if err := agentRows.Err(); err != nil {
		return activeIngestion{}, fmt.Errorf("iterate active managed Agent IDs: %w", err)
	}
	return result, nil
}

func updateLastEventAt(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `UPDATE mattermost_realtime_ingestion_settings SET last_event_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`)
	if err != nil {
		return fmt.Errorf("update Mattermost ingestion event timestamp: %w", err)
	}
	return nil
}

func updateConnectionStatus(ctx context.Context, db *sql.DB, status string, runErr error) error {
	var message any
	if runErr != nil {
		message = runErr.Error()
	}
	_, err := db.ExecContext(ctx, `
		UPDATE mattermost_realtime_ingestion_settings
		SET connection_status=$1,
			connected_at=CASE WHEN $1='connected' THEN CURRENT_TIMESTAMP ELSE connected_at END,
			disconnected_at=CASE WHEN $1='connected' THEN NULL WHEN $1 IN ('disconnected','error') THEN CURRENT_TIMESTAMP ELSE disconnected_at END,
			last_error_at=CASE WHEN $1='error' THEN CURRENT_TIMESTAMP ELSE NULL END,
			last_error=CASE WHEN $1='error' THEN $2 ELSE NULL END,
			reconnect_count=reconnect_count+CASE WHEN $1='connected' AND connected_at IS NOT NULL THEN 1 ELSE 0 END,
			updated_at=CURRENT_TIMESTAMP
		WHERE singleton=TRUE AND enabled=TRUE`, status, message)
	if err != nil {
		return fmt.Errorf("update Mattermost ingestion connection status: %w", err)
	}
	return nil
}

func logStatusUpdateError(logger *slog.Logger, err error) {
	if err != nil {
		logger.Error("persist Mattermost ingestion connection status failed", "error", err)
	}
}

func shouldIngest(event mattermost.PostEvent, enabledChannels map[string]int64, _ map[string]struct{}) bool {
	if _, enabled := enabledChannels[event.ChannelID]; !enabled {
		return false
	}
	if event.Post.UserID == "" {
		return false
	}
	// Agent replies must enter the durable message stream so first-reply analytics
	// remains correct. The processor classifies them as non-customer messages.
	if isBroadcastPost(event.Post.Props) {
		return false
	}
	if isMembershipSystemPost(event.Post) {
		return false
	}
	return event.Post.ID != ""
}

func isBroadcastPost(props map[string]any) bool {
	value, ok := props["from_broadcast"]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func isMembershipSystemPost(post mattermost.Post) bool {
	kind := post.Type
	if kind == "" && post.Props != nil {
		kind, _ = post.Props["type"].(string)
	}
	kind = strings.ToLower(kind)
	if kind == "" {
		return false
	}
	for _, fragment := range []string{"join_channel", "leave_channel", "add_to_channel", "remove_from_channel", "join_team", "leave_team", "add_to_team", "remove_from_team"} {
		if strings.Contains(kind, fragment) {
			return true
		}
	}
	return false
}

func eventKey(event mattermost.PostEvent) string {
	return fmt.Sprintf("%s:%s:%s", event.Type, event.Post.ID, eventTimestamp(event))
}

func eventTimestamp(event mattermost.PostEvent) string {
	if event.Type == mattermost.PostEdited {
		if value, ok := event.Post.Props["update_at"]; ok {
			return fmt.Sprint(value)
		}
	}
	if event.Type == mattermost.PostDeleted {
		if value, ok := event.Post.Props["delete_at"]; ok {
			return fmt.Sprint(value)
		}
	}
	return fmt.Sprint(event.Post.CreateAt)
}

func enqueue(ctx context.Context, db *sql.DB, event mattermost.PostEvent) error {
	payload, err := json.Marshal(rawPostEvent{
		Type: event.Type, Post: event.Post, ChannelID: event.ChannelID,
		TeamID: event.TeamID, SenderName: event.SenderName,
	})
	if err != nil {
		return fmt.Errorf("encode Mattermost event: %w", err)
	}
	result, err := db.ExecContext(ctx, `
		INSERT INTO mattermost_events (
			idempotency_key, event_type, mattermost_post_id,
			mattermost_channel_id, occurred_at, raw_event
		) VALUES ($1, $2, $3, $4, to_timestamp($5::double precision / 1000), $6::jsonb)
		ON CONFLICT (idempotency_key) DO NOTHING`,
		eventKey(event), string(event.Type), event.Post.ID, event.ChannelID, event.Post.CreateAt, payload)
	if err != nil {
		return fmt.Errorf("insert Mattermost inbox event: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect Mattermost inbox insert result: %w", err)
	}
	if inserted == 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `UPDATE mattermost_realtime_ingestion_settings SET last_event_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`); err != nil {
		return fmt.Errorf("update Mattermost ingestion last event timestamp: %w", err)
	}
	return nil
}
