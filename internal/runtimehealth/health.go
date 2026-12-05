// Package runtimehealth aggregates process heartbeats and durable workload signals.
package runtimehealth

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Status is a machine-readable component health state.
type Status string

const (
	Healthy   Status = "healthy"
	Degraded  Status = "degraded"
	Unhealthy Status = "unhealthy"
	Unknown   Status = "unknown"
	Disabled  Status = "disabled"
)

// Thresholds control heartbeat and backlog freshness classification.
type Thresholds struct {
	StaleAfter      time.Duration
	DeadAfter       time.Duration
	BacklogOldAfter time.Duration
	QueryTimeout    time.Duration
}

// DefaultThresholds provide conservative defaults for five-second heartbeats.
func DefaultThresholds() Thresholds {
	return Thresholds{StaleAfter: 15 * time.Second, DeadAfter: 30 * time.Second, BacklogOldAfter: 5 * time.Minute, QueryTimeout: 2 * time.Second}
}

// Snapshot is the aggregate runtime diagnostic returned by the management API.
type Snapshot struct {
	Status     Status               `json:"status"`
	CheckedAt  time.Time            `json:"checked_at"`
	Components map[string]Component `json:"components"`
}

// Component describes one process family or infrastructure dependency.
type Reason struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Severity  string `json:"severity"`
	Current   *int64 `json:"current,omitempty"`
	Threshold *int64 `json:"threshold,omitempty"`
}

// Component describes one process family or infrastructure dependency.
type Component struct {
	Status              Status     `json:"status"`
	Summary             string     `json:"summary,omitempty"`
	Reasons             []Reason   `json:"reasons,omitempty"`
	ActiveInstances     int        `json:"active_instances,omitempty"`
	LastHeartbeatAt     *time.Time `json:"last_heartbeat_at,omitempty"`
	HeartbeatAgeSeconds *int64     `json:"heartbeat_age_seconds,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt         *time.Time `json:"last_error_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	LatencyMS           *int64     `json:"latency_ms,omitempty"`
	ConnectionStatus    string     `json:"connection_status,omitempty"`
	LastEventAt         *time.Time `json:"last_event_at,omitempty"`
	ReconnectCount      int64      `json:"reconnect_count,omitempty"`
	SelectedChannels    int64      `json:"selected_channels,omitempty"`
	Workload            *Workload  `json:"workload,omitempty"`
}

// Workload summarizes a durable queue without exposing payloads.
type Workload struct {
	Pending                 int64      `json:"pending"`
	Leased                  int64      `json:"leased"`
	Failed                  int64      `json:"failed"`
	ExpiredLeases           int64      `json:"expired_leases"`
	OldestPendingAt         *time.Time `json:"oldest_pending_at,omitempty"`
	OldestPendingAgeSeconds *int64     `json:"oldest_pending_age_seconds,omitempty"`
}

type instance struct {
	processType                       string
	heartbeatAt, lastSuccess, lastErr sql.NullTime
	lastError                         sql.NullString
	status                            string
}

// Inspect computes runtime health from process heartbeats and durable workloads.
func Inspect(ctx context.Context, db *sql.DB, now time.Time, thresholds Thresholds) (Snapshot, error) {
	if db == nil {
		return Snapshot{}, errors.New("database unavailable")
	}
	thresholds = normalize(thresholds)
	queryCtx, cancel := context.WithTimeout(ctx, thresholds.QueryTimeout)
	defer cancel()

	started := time.Now()
	if err := db.PingContext(queryCtx); err != nil {
		return Snapshot{}, errors.New("database unavailable")
	}
	latency := time.Since(started).Milliseconds()
	result := Snapshot{Status: Healthy, CheckedAt: now.UTC(), Components: map[string]Component{
		"database": {Status: Healthy, LatencyMS: &latency},
	}}

	instances, err := loadInstances(queryCtx, db)
	if err != nil {
		return Snapshot{}, errors.New("runtime health unavailable")
	}
	for _, processType := range []string{"api", "worker", "ingester", "processor"} {
		result.Components[processType] = classifyInstances(instances[processType], now, thresholds)
	}

	worker, err := loadWorkload(queryCtx, db, `SELECT COUNT(*) FILTER (WHERE status='pending'),COUNT(*) FILTER (WHERE status='leased'),COUNT(*) FILTER (WHERE status='failed'),COUNT(*) FILTER (WHERE status='leased' AND leased_until<CURRENT_TIMESTAMP),MIN(available_at) FILTER (WHERE status='pending') FROM go_outbox_jobs`)
	if err != nil {
		return Snapshot{}, errors.New("runtime health unavailable")
	}
	processor, err := loadWorkload(queryCtx, db, `SELECT COUNT(*) FILTER (WHERE status='pending'),COUNT(*) FILTER (WHERE status='leased'),COUNT(*) FILTER (WHERE status='failed'),COUNT(*) FILTER (WHERE status='leased' AND lease_expires_at<CURRENT_TIMESTAMP),MIN(available_at) FILTER (WHERE status='pending') FROM mattermost_events`)
	if err != nil {
		return Snapshot{}, errors.New("runtime health unavailable")
	}
	dispatcher, err := loadWorkload(queryCtx, db, `SELECT COUNT(*) FILTER (WHERE status='pending'),COUNT(*) FILTER (WHERE status='leased'),COUNT(*) FILTER (WHERE status='failed'),COUNT(*) FILTER (WHERE status='leased' AND lease_expires_at<CURRENT_TIMESTAMP),MIN(available_at) FILTER (WHERE status='pending') FROM notifier_realtime_events`)
	if err != nil {
		return Snapshot{}, errors.New("runtime health unavailable")
	}
	attachWorkload(result.Components, "worker", worker, now, thresholds)
	attachWorkload(result.Components, "processor", processor, now, thresholds)

	api := result.Components["api"]
	dispatchStatus := classifyWorkload(api.Status, dispatcher, now, thresholds)
	if api.Status == Unhealthy {
		dispatchStatus = Unhealthy
	}
	dispatchComponent := Component{Status: dispatchStatus, Workload: withAge(dispatcher, now), Reasons: workloadReasons(dispatcher, now, thresholds)}
	if dispatchStatus != Healthy {
		dispatchComponent.Summary = workloadSummary("realtime dispatcher", dispatchStatus, dispatcher)
	} else {
		dispatchComponent.Reasons = nil
	}
	result.Components["realtime_dispatcher"] = dispatchComponent

	if err := attachIngester(queryCtx, db, result.Components, now, thresholds); err != nil {
		return Snapshot{}, errors.New("runtime health unavailable")
	}
	result.Status = aggregate(result.Components)
	return result, nil
}

func normalize(value Thresholds) Thresholds {
	defaults := DefaultThresholds()
	if value.StaleAfter <= 0 {
		value.StaleAfter = defaults.StaleAfter
	}
	if value.DeadAfter <= value.StaleAfter {
		value.DeadAfter = defaults.DeadAfter
	}
	if value.BacklogOldAfter <= 0 {
		value.BacklogOldAfter = defaults.BacklogOldAfter
	}
	if value.QueryTimeout <= 0 {
		value.QueryTimeout = defaults.QueryTimeout
	}
	return value
}

func loadInstances(ctx context.Context, db *sql.DB) (map[string][]instance, error) {
	rows, err := db.QueryContext(ctx, `SELECT process_type,status,heartbeat_at,last_success_at,last_error_at,last_error FROM runtime_process_instances WHERE stopped_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][]instance{}
	for rows.Next() {
		var item instance
		if err := rows.Scan(&item.processType, &item.status, &item.heartbeatAt, &item.lastSuccess, &item.lastErr, &item.lastError); err != nil {
			return nil, err
		}
		result[item.processType] = append(result[item.processType], item)
	}
	return result, rows.Err()
}

func classifyInstances(items []instance, now time.Time, thresholds Thresholds) Component {
	component := Component{Status: Unknown}
	var freshest *instance
	for i := range items {
		item := &items[i]
		if item.status == "disabled" {
			continue
		}
		if freshest == nil || item.heartbeatAt.Time.After(freshest.heartbeatAt.Time) {
			freshest = item
		}
		if item.heartbeatAt.Valid && now.Sub(item.heartbeatAt.Time) <= thresholds.DeadAfter {
			component.ActiveInstances++
		}
	}
	if freshest == nil {
		for i := range items {
			if items[i].status == "disabled" {
				component.Status = Disabled
				return component
			}
		}
		component.Summary = "No active process is reporting health"
		component.Reasons = []Reason{{Code: "process_missing", Message: "No active process health record was found", Severity: "warning"}}
		return component
	}
	heartbeat := freshest.heartbeatAt.Time.UTC()
	age := maxSeconds(now.Sub(heartbeat))
	component.LastHeartbeatAt = &heartbeat
	component.HeartbeatAgeSeconds = &age
	if freshest.lastSuccess.Valid {
		value := freshest.lastSuccess.Time.UTC()
		component.LastSuccessAt = &value
	}
	if freshest.lastErr.Valid {
		value := freshest.lastErr.Time.UTC()
		component.LastErrorAt = &value
	}
	if freshest.lastError.Valid {
		component.LastError = sanitize(freshest.lastError.String)
	}
	ageDuration := now.Sub(heartbeat)
	switch {
	case ageDuration > thresholds.DeadAfter:
		component.Status = Unhealthy
		component.Summary = "Process heartbeat is missing"
		component.Reasons = append(component.Reasons, durationReason("heartbeat_dead", "Heartbeat is older than the unhealthy threshold", "critical", ageDuration, thresholds.DeadAfter))
	case ageDuration > thresholds.StaleAfter:
		component.Status = Degraded
		component.Summary = "Process heartbeat is delayed"
		component.Reasons = append(component.Reasons, durationReason("heartbeat_stale", "Heartbeat is older than the degraded threshold", "warning", ageDuration, thresholds.StaleAfter))
	default:
		component.Status = Healthy
	}
	if component.Status != Healthy && component.LastError != "" {
		component.Reasons = append(component.Reasons, Reason{Code: "last_error", Message: component.LastError, Severity: severity(component.Status)})
	}
	return component
}

func loadWorkload(ctx context.Context, db *sql.DB, query string) (Workload, error) {
	var result Workload
	var oldest sql.NullTime
	err := db.QueryRowContext(ctx, query).Scan(&result.Pending, &result.Leased, &result.Failed, &result.ExpiredLeases, &oldest)
	if oldest.Valid {
		value := oldest.Time.UTC()
		result.OldestPendingAt = &value
	}
	return result, err
}

func attachWorkload(components map[string]Component, name string, workload Workload, now time.Time, thresholds Thresholds) {
	component := components[name]
	component.Workload = withAge(workload, now)
	component.Status = classifyWorkload(component.Status, workload, now, thresholds)
	component.Reasons = append(component.Reasons, workloadReasons(workload, now, thresholds)...)
	if component.Status == Healthy {
		component.Reasons = nil
		component.Summary = ""
	} else if component.Summary == "" {
		component.Summary = workloadSummary(name, component.Status, workload)
	}
	components[name] = component
}

func withAge(workload Workload, now time.Time) *Workload {
	if workload.OldestPendingAt != nil {
		age := maxSeconds(now.Sub(*workload.OldestPendingAt))
		workload.OldestPendingAgeSeconds = &age
	}
	return &workload
}

func classifyWorkload(process Status, workload Workload, now time.Time, thresholds Thresholds) Status {
	if process == Disabled {
		return Disabled
	}
	if process == Unknown {
		if workload.Pending > 0 || workload.Leased > 0 {
			return Unhealthy
		}
		return Degraded
	}
	if process == Unhealthy {
		return Unhealthy
	}
	if workload.ExpiredLeases > 0 || workload.Failed > 0 || workload.OldestPendingAt != nil && now.Sub(*workload.OldestPendingAt) > thresholds.BacklogOldAfter {
		return Degraded
	}
	return process
}

func workloadReasons(workload Workload, now time.Time, thresholds Thresholds) []Reason {
	var reasons []Reason
	zero := int64(0)
	if workload.Failed > 0 {
		value := workload.Failed
		reasons = append(reasons, Reason{Code: "failed_workload", Message: "Failed workload items require attention", Severity: "warning", Current: &value, Threshold: &zero})
	}
	if workload.ExpiredLeases > 0 {
		value := workload.ExpiredLeases
		reasons = append(reasons, Reason{Code: "expired_leases", Message: "Expired workload leases require recovery", Severity: "warning", Current: &value, Threshold: &zero})
	}
	if workload.OldestPendingAt != nil {
		age := maxSeconds(now.Sub(*workload.OldestPendingAt))
		threshold := int64(thresholds.BacklogOldAfter / time.Second)
		if age > threshold {
			reasons = append(reasons, Reason{Code: "oldest_pending", Message: "Oldest pending item exceeded the backlog age threshold", Severity: "warning", Current: &age, Threshold: &threshold})
		}
	}
	return reasons
}

func workloadSummary(name string, status Status, workload Workload) string {
	if status == Unhealthy && (workload.Pending > 0 || workload.Leased > 0) {
		return "Work is queued but no healthy process is available"
	}
	if status == Degraded {
		return strings.Title(name) + " workload requires attention"
	}
	return "Component health requires attention"
}

func durationReason(code, message, level string, current, threshold time.Duration) Reason {
	currentSeconds := int64(current / time.Second)
	thresholdSeconds := int64(threshold / time.Second)
	return Reason{Code: code, Message: message, Severity: level, Current: &currentSeconds, Threshold: &thresholdSeconds}
}

func severity(status Status) string {
	if status == Unhealthy {
		return "critical"
	}
	return "warning"
}

func attachIngester(ctx context.Context, db *sql.DB, components map[string]Component, now time.Time, thresholds Thresholds) error {
	var enabled bool
	var connection string
	var lastEvent sql.NullTime
	var reconnects int64
	var selected int64
	if err := db.QueryRowContext(ctx, `SELECT s.enabled,s.connection_status,s.last_event_at,s.reconnect_count,(SELECT COUNT(*) FROM mattermost_realtime_included_channels c WHERE c.enabled=TRUE AND c.sync_status='active') FROM mattermost_realtime_ingestion_settings s WHERE s.singleton=TRUE`).Scan(&enabled, &connection, &lastEvent, &reconnects, &selected); err != nil {
		return err
	}
	component := components["ingester"]
	component.ConnectionStatus = connection
	component.ReconnectCount = reconnects
	component.SelectedChannels = selected
	if lastEvent.Valid {
		value := lastEvent.Time.UTC()
		component.LastEventAt = &value
	}
	if !enabled {
		component.Status = Disabled
	} else if connection != "connected" && component.Status != Unhealthy {
		component.Status = Unhealthy
		component.Summary = "Realtime connection is unavailable"
		component.Reasons = append(component.Reasons, Reason{Code: "connection_unavailable", Message: "Realtime ingestion is not connected", Severity: "critical"})
	}
	components["ingester"] = component
	return nil
}

func aggregate(components map[string]Component) Status {
	result := Healthy
	for _, component := range components {
		switch component.Status {
		case Unhealthy:
			return Unhealthy
		case Degraded, Unknown:
			result = Degraded
		}
	}
	return result
}

func maxSeconds(value time.Duration) int64 {
	if value < 0 {
		return 0
	}
	return int64(value / time.Second)
}

var sensitive = regexp.MustCompile(`(?i)(token|password|secret|authorization)(\s*[:=]\s*)[^\s,;]+`)

func sanitize(value string) string {
	value = sensitive.ReplaceAllString(value, "$1$2[redacted]")
	value = strings.TrimSpace(value)
	if len(value) > 512 {
		value = value[:512]
	}
	return value
}
