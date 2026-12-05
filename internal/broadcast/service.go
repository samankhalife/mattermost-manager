// Package broadcast provides durable per-channel broadcast lifecycle operations.
package broadcast

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/queue"
)

// MaxTargets bounds fan-out so one broadcast cannot monopolize the durable queue.
const MaxTargets = 1000

const (
	TargetAllTeams = "all_teams"
	TargetAll      = "all" // Backward-compatible alias for the previous all-channels mode.
	TargetTeams    = "teams"
	TargetProducts = "products"
	TargetChannels = "channels"
	TargetLegacy   = "legacy"
)

// Delivery records one target's durable attempt to receive a broadcast.
type Delivery struct {
	BroadcastID         int64     `json:"broadcast_id"`
	TeamID              int64     `json:"team_id"`
	TeamName            string    `json:"team_name,omitempty"`
	ChannelID           *int64    `json:"channel_id,omitempty"`
	MattermostChannelID string    `json:"mattermost_channel_id,omitempty"`
	ChannelName         string    `json:"channel_name"`
	Status              string    `json:"status"`
	RemotePostID        string    `json:"remote_post_id,omitempty"`
	RootPostID          string    `json:"root_post_id,omitempty"`
	LastError           string    `json:"last_error,omitempty"`
	Attempts            int       `json:"attempts"`
	QueuedAt            time.Time `json:"queued_at"`
	StartedAt           time.Time `json:"started_at,omitempty"`
	CompletedAt         time.Time `json:"completed_at,omitempty"`
}

// Broadcast summarizes a snapshotted fan-out and its aggregate delivery state.
type Broadcast struct {
	ID           int64     `json:"id"`
	ChannelName  string    `json:"channel_name,omitempty"`
	Title        string    `json:"title,omitempty"`
	Message      string    `json:"message"`
	Status       string    `json:"status"`
	TargetMode   string    `json:"target_mode"`
	TargetCount  int       `json:"target_count"`
	TotalTeams   int       `json:"total_teams"`
	SentCount    int       `json:"sent_count"`
	SkippedCount int       `json:"skipped_count"`
	FailedCount  int       `json:"failed_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CreateInput selects a bounded, immutable target set for a new broadcast.
type CreateInput struct {
	ChannelName string
	Title       string
	Message     string
	TargetMode  string
	TeamIDs     []int64
	ProductIDs  []int64
	ChannelIDs  []int64
}

// IncidentPublicationInput creates the immutable root thread set for an incident.
type IncidentPublicationInput struct {
	ChannelName string
	Title       string
	Message     string
	ProductIDs  []int64
}

// IncidentUpdateInput publishes one synced incident update into existing root threads.
type IncidentUpdateInput struct {
	IncidentUpdateID int64
	Message          string
}

// IncidentCustomUpdateInput publishes an operator-authored reply exactly once per command key.
type IncidentCustomUpdateInput struct {
	CommandKey string
	Message    string
}

type target struct {
	ChannelID           int64  `json:"channel_id"`
	TeamID              int64  `json:"team_id"`
	ChannelName         string `json:"channel_name"`
	MattermostChannelID string `json:"mattermost_channel_id"`
	RootPostID          string `json:"root_post_id,omitempty"`
}

// Service persists broadcast state and schedules per-target delivery jobs.
type Service struct {
	DB    *sql.DB
	Queue *queue.Store
}

// Create preserves the original API: one channel name resolved independently in every active team.
func (s Service) Create(ctx context.Context, agentID int64, channel, title, message string) (*Broadcast, int, error) {
	return s.CreateTargeted(ctx, agentID, CreateInput{ChannelName: channel, Title: title, Message: message, TargetMode: TargetLegacy})
}

// CreateTargeted snapshots eligible targets before asynchronously queueing each delivery.
func (s Service) CreateTargeted(ctx context.Context, agentID int64, input CreateInput) (*Broadcast, int, error) {
	input.Message = strings.TrimSpace(input.Message)
	input.ChannelName = strings.TrimSpace(input.ChannelName)
	input.TargetMode = strings.TrimSpace(input.TargetMode)
	if input.Message == "" {
		return nil, 0, errors.New("message is required")
	}
	if input.TargetMode == "" {
		input.TargetMode = TargetLegacy
	}
	var targets []target
	var err error
	switch input.TargetMode {
	case TargetLegacy:
		if input.ChannelName == "" {
			return nil, 0, errors.New("channel and message are required")
		}
		targets, err = s.legacyTargets(ctx, input.ChannelName)
	case TargetAllTeams:
		if input.ChannelName == "" {
			return nil, 0, errors.New("channel_name is required")
		}
		targets, err = s.commonChannelTargets(ctx, nil, input.ChannelName)
	case TargetTeams:
		if input.ChannelName == "" {
			return nil, 0, errors.New("channel_name is required")
		}
		ids := uniquePositive(input.TeamIDs)
		if len(ids) == 0 {
			return nil, 0, errors.New("select at least one team")
		}
		targets, err = s.commonChannelTargets(ctx, ids, input.ChannelName)
	case TargetProducts:
		if input.ChannelName == "" {
			return nil, 0, errors.New("channel_name is required")
		}
		ids := uniquePositive(input.ProductIDs)
		if len(ids) == 0 {
			return nil, 0, errors.New("select at least one product")
		}
		targets, err = s.productChannelTargets(ctx, ids, input.ChannelName)
	case TargetAll:
		// Retain the old API contract for clients that explicitly requested all channels.
		targets, err = s.catalogTargets(ctx, nil, nil)
	case TargetChannels:
		ids := uniquePositive(input.ChannelIDs)
		if len(ids) == 0 {
			return nil, 0, errors.New("select at least one channel")
		}
		targets, err = s.catalogTargets(ctx, nil, ids)
	default:
		return nil, 0, errors.New("target_mode must be all_teams, teams, products, or channels")
	}
	if err != nil {
		return nil, 0, err
	}
	if len(targets) == 0 {
		return nil, 0, errors.New("no active broadcast targets found")
	}
	if len(targets) > MaxTargets {
		return nil, 0, fmt.Errorf("broadcast target limit is %d", MaxTargets)
	}
	// Persisting the resolved catalog prevents later reconciliation from changing an in-flight broadcast.
	snapshot, err := json.Marshal(targets)
	if err != nil {
		return nil, 0, err
	}
	channelName := input.ChannelName
	if channelName == "" && len(targets) == 1 {
		channelName = targets[0].ChannelName
	}
	var id int64
	err = s.DB.QueryRowContext(ctx, `INSERT INTO broadcasts(agent_id,channel_name,title,message,total_teams,status,target_mode,target_snapshot,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'queued',$6,$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, agentID, channelName, nullableTitle(input.Title), input.Message, len(targets), input.TargetMode, snapshot).Scan(&id)
	if err != nil {
		return nil, 0, err
	}
	queued := 0
	for _, item := range targets {
		if err := s.enqueueOne(ctx, id, item, false); err != nil {
			return nil, queued, err
		}
		queued++
	}
	item, err := s.ByID(ctx, id)
	return item, queued, err
}

func uniquePositive(values []int64) []int64 {
	seen := make(map[int64]struct{}, len(values))
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if value < 1 {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (s Service) legacyTargets(ctx context.Context, channel string) ([]target, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM mattermost_teams WHERE is_active=TRUE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []target{}
	for rows.Next() {
		var teamID int64
		if err := rows.Scan(&teamID); err != nil {
			return nil, err
		}
		out = append(out, target{TeamID: teamID, ChannelName: channel})
	}
	return out, rows.Err()
}

func placeholders(start, count int) string {
	items := make([]string, count)
	for i := range items {
		items[i] = fmt.Sprintf("$%d", start+i)
	}
	return strings.Join(items, ",")
}

func (s Service) commonChannelTargets(ctx context.Context, teamIDs []int64, channelName string) ([]target, error) {
	query := `SELECT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1`
	args := []any{channelName}
	if len(teamIDs) > 0 {
		query += ` AND c.mattermost_team_id IN (` + placeholders(len(args)+1, len(teamIDs)) + `)`
		for _, id := range teamIDs {
			args = append(args, id)
		}
	}
	// Fetch one past the limit so CreateTargeted can reject oversize fan-out without a count query.
	query += ` ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []target{}
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.ChannelID, &item.TeamID, &item.ChannelName, &item.MattermostChannelID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s Service) productChannelTargets(ctx context.Context, productIDs []int64, channelName string) ([]target, error) {
	query := `SELECT DISTINCT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id JOIN mattermost_team_product tp ON tp.mattermost_team_id=t.id JOIN products p ON p.id=tp.product_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND p.is_active=TRUE AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1 AND tp.product_id IN (` + placeholders(2, len(productIDs)) + `) ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	args := []any{channelName}
	for _, id := range productIDs {
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []target{}
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.ChannelID, &item.TeamID, &item.ChannelName, &item.MattermostChannelID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s Service) catalogTargets(ctx context.Context, teamIDs, channelIDs []int64) ([]target, error) {
	query := `SELECT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%'`
	args := []any{}
	if len(teamIDs) > 0 {
		query += ` AND c.mattermost_team_id IN (` + placeholders(len(args)+1, len(teamIDs)) + `)`
		for _, id := range teamIDs {
			args = append(args, id)
		}
	}
	if len(channelIDs) > 0 {
		query += ` AND c.id IN (` + placeholders(len(args)+1, len(channelIDs)) + `)`
		for _, id := range channelIDs {
			args = append(args, id)
		}
	}
	// Fetch one past the limit so CreateTargeted can reject oversize fan-out without a count query.
	query += ` ORDER BY c.id LIMIT 1001`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []target{}
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.ChannelID, &item.TeamID, &item.ChannelName, &item.MattermostChannelID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// List returns the most recent broadcasts for the bounded management view.
func (s Service) List(ctx context.Context) ([]Broadcast, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,channel_name,COALESCE(title,''),message,total_teams,sent_count,skipped_count,failed_count,status,COALESCE(target_mode,'legacy'),created_at,updated_at FROM broadcasts ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Broadcast{}
	for rows.Next() {
		var b Broadcast
		if rows.Scan(&b.ID, &b.ChannelName, &b.Title, &b.Message, &b.TotalTeams, &b.SentCount, &b.SkippedCount, &b.FailedCount, &b.Status, &b.TargetMode, &b.CreatedAt, &b.UpdatedAt) != nil {
			continue
		}
		b.TargetCount = b.TotalTeams
		out = append(out, b)
	}
	return out, rows.Err()
}

// ByID retrieves the persisted aggregate state for one broadcast.
func (s Service) ByID(ctx context.Context, id int64) (*Broadcast, error) {
	var b Broadcast
	err := s.DB.QueryRowContext(ctx, `SELECT id,channel_name,COALESCE(title,''),message,total_teams,sent_count,skipped_count,failed_count,status,COALESCE(target_mode,'legacy'),created_at,updated_at FROM broadcasts WHERE id=$1`, id).Scan(&b.ID, &b.ChannelName, &b.Title, &b.Message, &b.TotalTeams, &b.SentCount, &b.SkippedCount, &b.FailedCount, &b.Status, &b.TargetMode, &b.CreatedAt, &b.UpdatedAt)
	b.TargetCount = b.TotalTeams
	return &b, err
}
func nullableTitle(value string) any {
	return nullIfBlank(value)
}

func nullIfBlank(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

// Enqueue is retained for legacy broadcasts. New broadcasts are snapshotted and queued at creation.
func (s Service) Enqueue(ctx context.Context, broadcastID int64) (int, error) {
	if broadcastID < 1 {
		return 0, errors.New("broadcast ID must be positive")
	}
	var channel, mode string
	if err := s.DB.QueryRowContext(ctx, `SELECT channel_name,COALESCE(target_mode,'legacy') FROM broadcasts WHERE id=$1`, broadcastID).Scan(&channel, &mode); err != nil {
		return 0, err
	}
	if mode != TargetLegacy {
		return s.retry(ctx, broadcastID, "")
	}
	targets, err := s.legacyTargets(ctx, channel)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, item := range targets {
		if err := s.enqueueOne(ctx, broadcastID, item, false); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Replay reschedules recorded targets without reopening successful deliveries.
func (s Service) Replay(ctx context.Context, broadcastID int64) (int, error) {
	return s.retry(ctx, broadcastID, "")
}

// RetryFailed reschedules only targets currently marked failed.
func (s Service) RetryFailed(ctx context.Context, broadcastID int64) (int, error) {
	return s.retry(ctx, broadcastID, "failed")
}

func (s Service) retry(ctx context.Context, broadcastID int64, status string) (int, error) {
	query := `SELECT team_id,channel_id,COALESCE(mattermost_channel_id,''),channel_name FROM go_broadcast_deliveries WHERE broadcast_id=$1`
	args := []any{broadcastID}
	if status != "" {
		query += ` AND status=$2`
		args = append(args, status)
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var item target
		var channelID sql.NullInt64
		if err := rows.Scan(&item.TeamID, &channelID, &item.MattermostChannelID, &item.ChannelName); err != nil {
			return n, err
		}
		if channelID.Valid {
			item.ChannelID = channelID.Int64
		}
		if err := s.enqueueOne(ctx, broadcastID, item, true); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

type broadcastExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s Service) enqueueOne(ctx context.Context, broadcastID int64, item target, reset bool) error {
	return s.enqueueOneWith(ctx, s.DB, broadcastID, item, reset)
}

func (s Service) enqueueOneWith(ctx context.Context, executor broadcastExecutor, broadcastID int64, item target, reset bool) error {
	if strings.TrimSpace(item.ChannelName) == "" && strings.TrimSpace(item.MattermostChannelID) == "" {
		return errors.New("broadcast channel is required")
	}
	if reset {
		// Replay is an explicit operator recovery action. It must also reopen deliveries
		// stranded in sending after a worker interruption or lost terminal transition.
		query := `UPDATE go_broadcast_deliveries SET status='pending',last_error=NULL,started_at=NULL,completed_at=NULL,updated_at=CURRENT_TIMESTAMP(6) WHERE broadcast_id=$1 AND status IN ('failed','skipped','sending') AND `
		args := []any{broadcastID}
		if item.ChannelID > 0 {
			query += `channel_id=$2`
			args = append(args, item.ChannelID)
		} else {
			query += `channel_id IS NULL AND team_id=$2`
			args = append(args, item.TeamID)
		}
		if _, err := executor.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	if item.ChannelID > 0 {
		var err error
		if item.RootPostID == "" {
			_, err = executor.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_id,mattermost_channel_id,channel_name) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (broadcast_id,channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET mattermost_channel_id=EXCLUDED.mattermost_channel_id,channel_name=EXCLUDED.channel_name`, broadcastID, item.TeamID, item.ChannelID, item.MattermostChannelID, item.ChannelName)
		} else {
			_, err = executor.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_id,mattermost_channel_id,channel_name,root_post_id) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (broadcast_id,channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET mattermost_channel_id=EXCLUDED.mattermost_channel_id,channel_name=EXCLUDED.channel_name,root_post_id=COALESCE(go_broadcast_deliveries.root_post_id,EXCLUDED.root_post_id)`, broadcastID, item.TeamID, item.ChannelID, item.MattermostChannelID, item.ChannelName, nullIfBlank(item.RootPostID))
		}
		if err != nil {
			return err
		}
	} else if item.RootPostID == "" {
		if _, err := executor.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_name) VALUES ($1,$2,$3) ON CONFLICT (broadcast_id,team_id) WHERE channel_id IS NULL DO UPDATE SET channel_name=EXCLUDED.channel_name`, broadcastID, item.TeamID, item.ChannelName); err != nil {
			return err
		}
	} else if _, err := executor.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_name,root_post_id) VALUES ($1,$2,$3,$4) ON CONFLICT (broadcast_id,team_id) WHERE channel_id IS NULL DO UPDATE SET channel_name=EXCLUDED.channel_name,root_post_id=COALESCE(go_broadcast_deliveries.root_post_id,EXCLUDED.root_post_id)`, broadcastID, item.TeamID, item.ChannelName, nullIfBlank(item.RootPostID)); err != nil {
		return err
	}
	key := fmt.Sprintf("broadcast:%d:team:%d", broadcastID, item.TeamID)
	if item.ChannelID > 0 {
		key = fmt.Sprintf("broadcast:%d:channel:%d", broadcastID, item.ChannelID)
	}
	if reset {
		key += fmt.Sprintf(":retry:%d", time.Now().UTC().UnixNano())
	}
	return s.Queue.EnqueueWith(ctx, executor, "broadcast_team", key, map[string]any{"broadcast_id": broadcastID, "team_id": item.TeamID, "channel_id": item.ChannelID, "mattermost_channel_id": item.MattermostChannelID, "channel_name": item.ChannelName, "root_post_id": item.RootPostID}, 8)
}

// Deliveries returns per-target outcomes in stable order for operator inspection.
func (s Service) Deliveries(ctx context.Context, broadcastID int64) ([]Delivery, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.broadcast_id,d.team_id,COALESCE(t.name,''),d.channel_id,COALESCE(d.mattermost_channel_id,''),d.channel_name,d.status,d.attempts,COALESCE(d.remote_post_id,''),COALESCE(d.root_post_id,''),COALESCE(d.last_error,''),d.queued_at,COALESCE(d.started_at,'1000-01-01'::timestamp),COALESCE(d.completed_at,'1000-01-01'::timestamp) FROM go_broadcast_deliveries d LEFT JOIN mattermost_teams t ON t.id=d.team_id WHERE d.broadcast_id=$1 ORDER BY d.team_id,d.channel_id NULLS FIRST`, broadcastID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var channelID sql.NullInt64
		if err := rows.Scan(&d.BroadcastID, &d.TeamID, &d.TeamName, &channelID, &d.MattermostChannelID, &d.ChannelName, &d.Status, &d.Attempts, &d.RemotePostID, &d.RootPostID, &d.LastError, &d.QueuedAt, &d.StartedAt, &d.CompletedAt); err != nil {
			return nil, err
		}
		if channelID.Valid {
			d.ChannelID = &channelID.Int64
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
