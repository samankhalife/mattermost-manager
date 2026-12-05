// Package jobs contains Phase 4 durable worker handlers.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/queue"
	"github.com/samankhalife/mattermost-manager/internal/repository"
)

// Handlers binds durable job types to their database and Mattermost dependencies.
type Handlers struct {
	DB            *sql.DB
	MM            mattermost.API
	Notifications repository.NotificationRepository
	Queue         *queue.Store
	Analytics     AnalyticsMaintenance
	Overlap       time.Duration
}

// AnalyticsMaintenance is the bounded worker-facing surface of the Analytics service.
type AnalyticsMaintenance interface {
	RefreshFacts(context.Context, int64, int) (int64, int, error)
	RebuildDaily(context.Context, time.Time) error
	CaptureOperationsSnapshot(context.Context, time.Time, string) error
}

// Map exposes the stable job-type names persisted in the outbox.
func (h Handlers) Map() map[string]queue.Handler {
	handlers := map[string]queue.Handler{"sync_notifications": h.SyncNotifications, "broadcast_team": h.BroadcastTeam, "survey_deliver": h.SurveyDeliver, "survey_close_confirmation": h.SurveyCloseConfirmation}
	if h.Analytics != nil {
		handlers["analytics_refresh_facts"] = h.RefreshAnalyticsFacts
		handlers["analytics_rebuild_daily"] = h.RebuildAnalyticsDaily
		handlers["analytics_rebuild_range"] = h.RebuildAnalyticsRange
		handlers["analytics_capture_operations_snapshot"] = h.CaptureOperationsSnapshot
	}
	return handlers
}

// EnsureDelivery preserves a durable delivery row even when older producers omitted one.
func (h Handlers) EnsureDelivery(ctx context.Context, p broadcastPayload) error {
	if p.ChannelID > 0 {
		_, err := h.DB.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_id,mattermost_channel_id,channel_name) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (broadcast_id,channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET mattermost_channel_id=EXCLUDED.mattermost_channel_id,channel_name=EXCLUDED.channel_name`, p.BroadcastID, p.TeamID, p.ChannelID, p.MattermostChannelID, p.ChannelName)
		return err
	}
	_, err := h.DB.ExecContext(ctx, `INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_name) VALUES ($1,$2,$3) ON CONFLICT (broadcast_id,team_id) WHERE channel_id IS NULL DO UPDATE SET channel_name=EXCLUDED.channel_name`, p.BroadcastID, p.TeamID, p.ChannelName)
	return err
}

func (h Handlers) claimDelivery(ctx context.Context, p broadcastPayload) (bool, error) {
	if err := h.EnsureDelivery(ctx, p); err != nil {
		return false, err
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err = lockBroadcast(ctx, tx, p.BroadcastID); err != nil {
		return false, err
	}
	query := `UPDATE go_broadcast_deliveries SET status='sending', attempts=attempts+1, started_at=CURRENT_TIMESTAMP(6), completed_at=NULL, last_error=NULL, updated_at=CURRENT_TIMESTAMP(6) WHERE broadcast_id=$1 AND status IN ('pending','failed') AND `
	args := []any{p.BroadcastID}
	if p.ChannelID > 0 {
		query += `channel_id=$2`
		args = append(args, p.ChannelID)
	} else {
		query += `channel_id IS NULL AND team_id=$2`
		args = append(args, p.TeamID)
	}
	r, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return false, tx.Commit()
	}
	if err = recomputeBroadcast(ctx, tx, p.BroadcastID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (h Handlers) markDelivery(ctx context.Context, p broadcastPayload, status, postID string, cause error) error {
	if status != "sent" && status != "failed" && status != "skipped" {
		return fmt.Errorf("invalid broadcast outcome %q", status)
	}
	var message any
	if cause != nil {
		message = cause.Error()
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockBroadcast(ctx, tx, p.BroadcastID); err != nil {
		return err
	}
	var incident bool
	if err = tx.QueryRowContext(ctx, `SELECT kind='incident' FROM broadcasts WHERE id=$1`, p.BroadcastID).Scan(&incident); err != nil {
		return err
	}
	rootPostID := any(nil)
	if incident && strings.TrimSpace(postID) != "" {
		rootPostID = postID
	}
	query := `UPDATE go_broadcast_deliveries SET status=$1,remote_post_id=$2,root_post_id=COALESCE($3,root_post_id),last_error=$4,completed_at=CURRENT_TIMESTAMP(6),updated_at=CURRENT_TIMESTAMP(6) WHERE broadcast_id=$5 AND status='sending' AND `
	args := []any{status, nullIfEmpty(postID), rootPostID, message, p.BroadcastID}
	if p.ChannelID > 0 {
		query += `channel_id=$6`
		args = append(args, p.ChannelID)
	} else {
		query += `channel_id IS NULL AND team_id=$6`
		args = append(args, p.TeamID)
	}
	r, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return tx.Commit()
	}
	if err = recomputeBroadcast(ctx, tx, p.BroadcastID); err != nil {
		return err
	}
	return tx.Commit()
}

func (h Handlers) failDelivery(ctx context.Context, p broadcastPayload, job queue.Job, cause error) error {
	if cause == nil {
		return nil
	}
	if err := h.markDelivery(ctx, p, "failed", "", cause); err != nil {
		return errors.Join(cause, fmt.Errorf("record failed broadcast delivery: %w", err))
	}
	return cause
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// SyncNotifications takes a distributed lease, reads active legacy channels, and uses the
// notification repository's existing transactional duplicate protection for every post.
func (h Handlers) SyncNotifications(ctx context.Context, _ queue.Job) error {
	token, ok, err := h.Queue.AcquireLock(ctx, "sync_notifications", 30*time.Second)
	if err != nil || !ok {
		return err
	}
	defer h.Queue.ReleaseLock(context.Background(), "sync_notifications", token)
	overlap := h.Overlap
	if overlap <= 0 {
		overlap = 2 * time.Minute
	}
	rows, err := h.DB.QueryContext(ctx, `SELECT mattermost_channel_id, mattermost_team_id, name FROM mattermost_channels WHERE is_active=TRUE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var channel, team, name string
		if err := rows.Scan(&channel, &team, &name); err != nil {
			return err
		}
		var checkpoint int64
		err = h.DB.QueryRowContext(ctx, `SELECT last_post_at FROM go_notification_checkpoints WHERE mattermost_channel_id=$1`, channel).Scan(&checkpoint)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		// Re-read a short window because Mattermost timestamps are not a reliable exclusive cursor;
		// repository-level post deduplication makes the overlap safe.
		since := checkpoint - int64(overlap/time.Millisecond)
		if since < 0 {
			since = 0
		}
		posts, err := h.MM.PostsSince(ctx, channel, since)
		if err != nil {
			return err
		}
		var high int64 = checkpoint
		for _, p := range posts {
			if p.CreateAt > high {
				high = p.CreateAt
			}
			if p.Props != nil {
				if b, _ := p.Props["from_broadcast"].(bool); b {
					continue
				}
			}
			agent, e := h.Notifications.ActiveAgentByMattermostID(ctx, p.UserID)
			if e == nil && agent != nil {
				continue
			}
			if e != nil && !errors.Is(e, repository.ErrNotFound) {
				return e
			}
			if strings.TrimSpace(p.Message) == "/end" {
				_, e = h.Notifications.CloseConversation(ctx, p.RootID, p.ChannelID, nil)
				if errors.Is(e, repository.ErrNotFound) || errors.Is(e, repository.ErrConflict) {
					continue
				}
				if e != nil {
					return e
				}
				continue
			}
			user, e := h.MM.GetUser(ctx, p.UserID)
			if e != nil {
				return e
			}
			_, _, e = h.Notifications.RecordCustomerMessage(ctx, repository.CustomerMessage{PostID: p.ID, RootID: p.RootID, ChannelID: p.ChannelID, TeamID: team, UserID: p.UserID, Username: user.Username, SenderName: user.Username, Message: p.Message, ChannelName: name, PostedAt: time.UnixMilli(p.CreateAt).UTC()})
			if e != nil {
				return e
			}
		}
		if _, err = h.DB.ExecContext(ctx, `INSERT INTO go_notification_checkpoints (mattermost_channel_id,last_post_at) VALUES ($1,$2) ON CONFLICT (mattermost_channel_id) DO UPDATE SET last_post_at=GREATEST(go_notification_checkpoints.last_post_at,EXCLUDED.last_post_at)`, channel, high); err != nil {
			return err
		}
	}
	return rows.Err()
}

type broadcastPayload struct {
	BroadcastID         int64  `json:"broadcast_id"`
	TeamID              int64  `json:"team_id"`
	ChannelID           int64  `json:"channel_id"`
	MattermostChannelID string `json:"mattermost_channel_id"`
	ChannelName         string `json:"channel_name"`
	Message             string `json:"message"`
	RootPostID          string `json:"root_post_id,omitempty"`
}

// BroadcastTeam resolves the target channel for one team. Its idempotency key must be
// broadcast:<broadcast_id>:team:<team_id>; the queue's terminal transition prevents retries
// from incrementing the legacy aggregate more than once.
func (h Handlers) BroadcastTeam(ctx context.Context, j queue.Job) error {
	var p broadcastPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	if p.BroadcastID < 1 || p.TeamID < 1 || (strings.TrimSpace(p.ChannelName) == "" && strings.TrimSpace(p.MattermostChannelID) == "") {
		return errors.New("broadcast_id, team_id, and a channel target are required")
	}
	claimed, err := h.claimDelivery(ctx, p)
	if err != nil {
		return err
	}
	if !claimed {
		var status string
		query := `SELECT status FROM go_broadcast_deliveries WHERE broadcast_id=$1 AND `
		args := []any{p.BroadcastID}
		if p.ChannelID > 0 {
			query += `channel_id=$2`
			args = append(args, p.ChannelID)
		} else {
			query += `channel_id IS NULL AND team_id=$2`
			args = append(args, p.TeamID)
		}
		if err = h.DB.QueryRowContext(ctx, query, args...).Scan(&status); err != nil {
			return err
		}
		if status == "sent" || status == "skipped" || status == "failed" {
			return nil
		}
		return fmt.Errorf("broadcast delivery is not claimable in status %q", status)
	}

	var remoteTeamID string
	if err := h.DB.QueryRowContext(ctx, `SELECT mattermost_team_id FROM mattermost_teams WHERE id=$1`, p.TeamID).Scan(&remoteTeamID); errors.Is(err, sql.ErrNoRows) {
		return h.markDelivery(ctx, p, "skipped", "", nil)
	} else if err != nil {
		return h.failDelivery(ctx, p, j, err)
	}

	channelID := strings.TrimSpace(p.MattermostChannelID)
	if channelID == "" {
		err = h.DB.QueryRowContext(ctx, `SELECT mattermost_channel_id FROM mattermost_channels WHERE mattermost_team_id=$1 AND name=$2 AND is_active=TRUE AND mattermost_channel_id IS NOT NULL AND mattermost_channel_id NOT LIKE 'temp_%' LIMIT 1`, remoteTeamID, p.ChannelName).Scan(&channelID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		// Mattermost is authoritative; cache a remotely discovered channel for later broadcasts.
		channel, lookupErr := h.MM.GetChannelByName(ctx, remoteTeamID, p.ChannelName)
		if lookupErr != nil {
			var apiErr *mattermost.APIError
			if errors.As(lookupErr, &apiErr) && apiErr.StatusCode == 404 {
				return h.markDelivery(ctx, p, "skipped", "", nil)
			}
			return h.failDelivery(ctx, p, j, lookupErr)
		}
		channelID = channel.ID
		if channelID == "" {
			return h.failDelivery(ctx, p, j, errors.New("Mattermost returned a channel without an ID"))
		}
		if _, err := h.DB.ExecContext(ctx, `UPDATE mattermost_channels SET mattermost_channel_id=$1, display_name=$2, updated_at=CURRENT_TIMESTAMP WHERE mattermost_team_id=$3 AND name=$4`, channelID, channel.DisplayName, remoteTeamID, p.ChannelName); err != nil {
			return h.failDelivery(ctx, p, j, err)
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h.failDelivery(ctx, p, j, err)
	}

	var kind, title, storedMessage string
	if err := h.DB.QueryRowContext(ctx, `SELECT kind,COALESCE(title,''),message FROM broadcasts WHERE id=$1`, p.BroadcastID).Scan(&kind, &title, &storedMessage); err != nil {
		return h.failDelivery(ctx, p, j, err)
	}
	message := renderBroadcastMessage(kind, title, storedMessage)
	post, err := h.MM.CreatePost(ctx, mattermost.Post{ChannelID: channelID, RootID: p.RootPostID, Message: message, Props: map[string]any{"from_broadcast": true, "go_delivery_key": j.IdempotencyKey}})
	if err != nil {
		return h.failDelivery(ctx, p, j, err)
	}
	if strings.TrimSpace(post.ID) == "" {
		return h.failDelivery(ctx, p, j, errors.New("Mattermost created a post without returning its ID"))
	}
	return h.markDelivery(ctx, p, "sent", post.ID, nil)
}

func renderBroadcastMessage(kind, title, message string) string {
	message = strings.TrimSpace(message)
	if strings.TrimSpace(kind) != "general" {
		return message
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return message
	}
	return "## " + title + "\n\n" + message
}

type broadcastAggregateExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type broadcastLocker interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// lockBroadcast serializes aggregate recomputation across concurrent target deliveries.
func lockBroadcast(ctx context.Context, q broadcastLocker, id int64) error {
	var lockedID int64
	return q.QueryRowContext(ctx, `SELECT id FROM broadcasts WHERE id=$1 FOR UPDATE`, id).Scan(&lockedID)
}

// recomputeBroadcast derives the aggregate exclusively from durable delivery rows.
func recomputeBroadcast(ctx context.Context, q broadcastAggregateExecer, id int64) error {
	_, err := q.ExecContext(ctx, `UPDATE broadcasts b SET sent_count=summary.sent_count, skipped_count=summary.skipped_count, failed_count=summary.failed_count, status=CASE WHEN summary.total_count < b.total_teams OR summary.active_count > 0 THEN 'queued' WHEN summary.failed_count > 0 OR summary.skipped_count > 0 THEN 'completed_with_errors' ELSE 'completed' END, updated_at=CURRENT_TIMESTAMP FROM (SELECT COUNT(*) AS total_count,COUNT(*) FILTER (WHERE status IN ('pending','sending')) AS active_count,COUNT(*) FILTER (WHERE status='sent') AS sent_count,COUNT(*) FILTER (WHERE status='skipped') AS skipped_count,COUNT(*) FILTER (WHERE status='failed') AS failed_count FROM go_broadcast_deliveries WHERE broadcast_id=$1) summary WHERE b.id=$1`, id)
	return err
}
