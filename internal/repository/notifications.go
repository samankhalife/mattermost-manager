package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/samankhalife/mattermost-manager/internal/domain"
	"strings"
	"time"
)

type NotificationRepository interface {
	RecordCustomerMessage(context.Context, CustomerMessage) (*domain.ChannelNotification, bool, error)
	CloseConversation(context.Context, string, string, *int64) (*domain.ChannelNotification, error)
	LatestOpenInChannel(context.Context, string) (*domain.ChannelNotification, error)
	ActiveAgentByMattermostID(context.Context, string) (*domain.Agent, error)
	ListNotifications(context.Context, NotificationFilter) ([]domain.ChannelNotification, error)
	UnreadCount(context.Context) (int, error)
	MarkRead(context.Context, int64) error
	MarkAllRead(context.Context, *string, *string) (int64, error)
}
type CustomerMessage struct {
	PostID, RootID, ChannelID, TeamID, UserID, Username, SenderName, Message, ChannelName, TeamName string
	PostedAt                                                                                        time.Time
}
type NotificationFilter struct {
	UnreadOnly        bool
	ChannelID, TeamID string
	Limit             int
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const notificationCols = `id,mattermost_post_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,sender_username,sender_name,message,channel_name,team_name,is_read,acknowledged_by,acknowledged_at,is_archived,new_messages_count,closed_at,closed_by_agent_id,closed_by_mattermost_user_id,posted_at`

func scanNotification(r interface{ Scan(...any) error }) (*domain.ChannelNotification, error) {
	var n domain.ChannelNotification
	e := r.Scan(&n.ID, &n.MattermostPostID, &n.MattermostChannelID, &n.MattermostTeamID, &n.MattermostUserID, &n.SenderUsername, &n.SenderName, &n.Message, &n.ChannelName, &n.TeamName, &n.IsRead, &n.AcknowledgedBy, &n.AcknowledgedAt, &n.IsArchived, &n.NewMessagesCount, &n.ClosedAt, &n.ClosedByAgentID, &n.ClosedByMattermostUserID, &n.PostedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &n, e
}
func (s *SQL) ActiveAgentByMattermostID(ctx context.Context, id string) (*domain.Agent, error) {
	return scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentCols+` FROM agents WHERE mattermost_user_id=$1 AND status='active' LIMIT 1`, id))
}
func (s *SQL) RecordCustomerMessage(ctx context.Context, m CustomerMessage) (*domain.ChannelNotification, bool, error) {
	if m.RootID == "" {
		m.RootID = m.PostID
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, false, e
	}
	defer tx.Rollback()
	// The root key exists before a notification row does, so an advisory transaction lock
	// serializes both first-message creation and replies without holding a process-local mutex.
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "notifier:"+m.RootID); e != nil {
		return nil, false, e
	}
	var seen bool
	e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM processed_customer_posts WHERE mattermost_post_id=$1)`, m.PostID).Scan(&seen)
	if e != nil {
		return nil, false, e
	}
	if seen {
		return nil, false, nil
	}
	n, e := scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE mattermost_post_id=$1 FOR UPDATE`, m.RootID))
	newConversation := errors.Is(e, ErrNotFound)
	if e != nil && !newConversation {
		return nil, false, e
	}
	if n != nil && n.ClosedAt != nil {
		_, e = tx.ExecContext(ctx, `INSERT INTO processed_customer_posts (mattermost_post_id,channel_notification_id,posted_at,created_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP)`, m.PostID, n.ID, m.PostedAt)
		if e != nil {
			return nil, false, e
		}
		return nil, false, tx.Commit()
	}
	if newConversation {
		var id int64
		e = tx.QueryRowContext(ctx, `INSERT INTO channel_notifications (mattermost_post_id,latest_customer_post_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,sender_username,sender_name,message,channel_name,team_name,is_read,is_archived,new_messages_count,posted_at,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,FALSE,FALSE,1,$11,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, m.RootID, m.PostID, m.ChannelID, ptr(m.TeamID), ptr(m.UserID), ptr(m.Username), ptr(m.SenderName), m.Message, ptr(m.ChannelName), ptr(m.TeamName), m.PostedAt).Scan(&id)
		if e != nil {
			return nil, false, e
		}
		n, e = scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE id=$1`, id))
		if e != nil {
			return nil, false, e
		}
	} else {
		if n.AcknowledgedAt != nil && !m.PostedAt.After(*n.AcknowledgedAt) {
			_, e = tx.ExecContext(ctx, `INSERT INTO processed_customer_posts (mattermost_post_id,channel_notification_id,posted_at,created_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP)`, m.PostID, n.ID, m.PostedAt)
			if e != nil {
				return nil, false, e
			}
			return nil, false, tx.Commit()
		}
		_, e = tx.ExecContext(ctx, `UPDATE channel_notifications SET mattermost_channel_id=$1,mattermost_team_id=COALESCE($2,mattermost_team_id),mattermost_user_id=COALESCE($3,mattermost_user_id),sender_username=COALESCE($4,sender_username),sender_name=COALESCE($5,sender_name),message=$6,latest_customer_post_id=$7,channel_name=COALESCE($8,channel_name),team_name=COALESCE($9,team_name),posted_at=$10,new_messages_count=new_messages_count+1,is_read=FALSE,is_archived=FALSE,updated_at=CURRENT_TIMESTAMP WHERE id=$11`, m.ChannelID, ptr(m.TeamID), ptr(m.UserID), ptr(m.Username), ptr(m.SenderName), m.Message, m.PostID, ptr(m.ChannelName), ptr(m.TeamName), m.PostedAt, n.ID)
		if e != nil {
			return nil, false, e
		}
		n, e = scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE id=$1`, n.ID))
		if e != nil {
			return nil, false, e
		}
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO processed_customer_posts (mattermost_post_id,channel_notification_id,posted_at,created_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP)`, m.PostID, n.ID, m.PostedAt)
	if e != nil {
		return nil, false, e
	}
	if e = tx.Commit(); e != nil {
		return nil, false, e
	}
	return n, newConversation, nil
}
func (s *SQL) LatestOpenInChannel(ctx context.Context, c string) (*domain.ChannelNotification, error) {
	return scanNotification(s.db.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE mattermost_channel_id=$1 AND closed_at IS NULL AND is_archived=FALSE ORDER BY posted_at DESC LIMIT 1`, c))
}
func (s *SQL) CloseConversation(ctx context.Context, root, channel string, agent *int64) (*domain.ChannelNotification, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var n *domain.ChannelNotification
	if root != "" {
		n, e = scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE mattermost_post_id=$1 FOR UPDATE`, root))
	} else {
		n, e = scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE mattermost_channel_id=$1 AND closed_at IS NULL AND is_archived=FALSE ORDER BY posted_at DESC LIMIT 1 FOR UPDATE`, channel))
	}
	if e != nil {
		return nil, e
	}
	if n.ClosedAt != nil {
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return n, nil
	}
	{
		_, e = tx.ExecContext(ctx, `UPDATE channel_notifications SET closed_at=CURRENT_TIMESTAMP,closed_by_agent_id=$1,is_archived=TRUE,is_read=TRUE,new_messages_count=0,acknowledged_by=COALESCE(acknowledged_by,$2),acknowledged_at=CASE WHEN acknowledged_by IS NULL THEN CURRENT_TIMESTAMP ELSE acknowledged_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$3`, agent, agent, n.ID)
		if e != nil {
			return nil, e
		}
		n, e = scanNotification(tx.QueryRowContext(ctx, `SELECT `+notificationCols+` FROM channel_notifications WHERE id=$1`, n.ID))
		if e != nil {
			return nil, e
		}
	}
	return n, tx.Commit()
}
func (s *SQL) ListNotifications(ctx context.Context, f NotificationFilter) ([]domain.ChannelNotification, error) {
	q := `SELECT ` + notificationCols + ` FROM channel_notifications WHERE merged_into_notification_id IS NULL`
	a := []any{}
	if f.UnreadOnly {
		q += ` AND is_read=FALSE`
	}
	if f.ChannelID != "" {
		q += ` AND mattermost_channel_id=$1`
		a = append(a, f.ChannelID)
	}
	if f.TeamID != "" {
		q += ` AND mattermost_team_id=$1`
		a = append(a, f.TeamID)
	}
	q += ` ORDER BY posted_at DESC LIMIT $1`
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 50
	}
	a = append(a, f.Limit)
	rows, e := s.db.QueryContext(ctx, q, a...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []domain.ChannelNotification
	for rows.Next() {
		n, e := scanNotification(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}
func (s *SQL) UnreadCount(ctx context.Context) (int, error) {
	var n int
	e := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_read=FALSE`).Scan(&n)
	return n, e
}
func (s *SQL) MarkRead(ctx context.Context, id int64) error {
	r, e := s.db.ExecContext(ctx, `UPDATE channel_notifications SET is_read=TRUE,new_messages_count=0,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
	if e == nil {
		n, _ := r.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
	}
	return e
}
func (s *SQL) MarkAllRead(ctx context.Context, c, t *string) (int64, error) {
	q := `UPDATE channel_notifications SET is_read=TRUE,new_messages_count=0,updated_at=CURRENT_TIMESTAMP WHERE is_read=FALSE OR new_messages_count>0`
	a := []any{}
	if c != nil {
		q += ` AND mattermost_channel_id=$1`
		a = append(a, *c)
	}
	if t != nil {
		q += ` AND mattermost_team_id=$1`
		a = append(a, *t)
	}
	r, e := s.db.ExecContext(ctx, q, a...)
	if e != nil {
		return 0, fmt.Errorf("mark all read: %w", e)
	}
	return r.RowsAffected()
}

var _ = strings.Builder{}
