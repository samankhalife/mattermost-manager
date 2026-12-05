package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/surveys"
)

// MattermostEventProcessor applies one already-durable Mattermost inbox event.
// It deliberately owns its transaction: message persistence, notification state,
// realtime outbox entries, and the inbox success marker either all commit or none do.
type MattermostEventProcessor struct {
	DB      *sql.DB
	Surveys *surveys.Service
}

// MattermostInboxEvent is the narrow contract required from the durable inbox.
type MattermostInboxEvent struct {
	ID       int64
	RawEvent json.RawMessage
}

type mattermostRawEvent struct {
	Type       string          `json:"type"`
	Event      string          `json:"event"`
	Post       json.RawMessage `json:"post"`
	ChannelID  string          `json:"channel_id"`
	TeamID     string          `json:"team_id"`
	SenderName string          `json:"sender_name"`
	Data       struct {
		Post       json.RawMessage `json:"post"`
		ChannelID  string          `json:"channel_id"`
		TeamID     string          `json:"team_id"`
		SenderName string          `json:"sender_name"`
	} `json:"data"`
}
type mattermostPost struct {
	ID         string         `json:"id"`
	ChannelID  string         `json:"channel_id"`
	RootID     string         `json:"root_id"`
	UserID     string         `json:"user_id"`
	Message    string         `json:"message"`
	CreateAt   int64          `json:"create_at"`
	UpdateAt   int64          `json:"update_at"`
	DeleteAt   int64          `json:"delete_at"`
	OriginalID string         `json:"original_id"`
	PendingID  string         `json:"pending_post_id"`
	Type       string         `json:"type"`
	Props      map[string]any `json:"props"`
	Pinned     bool           `json:"is_pinned"`
	ReplyCount int            `json:"reply_count"`
}
type parsedMattermostEvent struct {
	Type, ChannelID, TeamID, SenderName string
	Post                                mattermostPost
	RawPost                             json.RawMessage
}

// Process parses and atomically applies event. The caller supplies an event row that has been leased/claimed.
func (p *MattermostEventProcessor) Process(ctx context.Context, event MattermostInboxEvent) error {
	if p == nil || p.DB == nil {
		return errors.New("Mattermost event processor requires a database")
	}
	parsed, err := parseMattermostEvent(event.RawEvent)
	if err != nil {
		return err
	}
	if event.ID <= 0 {
		return errors.New("Mattermost event processor requires a positive inbox event ID")
	}
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var succeeded bool
	if err = tx.QueryRowContext(ctx, `SELECT status = 'succeeded' FROM mattermost_events WHERE id=$1 FOR UPDATE`, event.ID).Scan(&succeeded); err != nil {
		return fmt.Errorf("lock Mattermost inbox event: %w", err)
	}
	if succeeded {
		// Leased events can be redelivered after a worker timeout; the locked terminal marker makes replay a no-op.
		return tx.Commit()
	}
	post := parsed.Post
	if isBroadcastProps(post.Props) || mattermostPropBool(post.Props, "from_survey") {
		if _, err = tx.ExecContext(ctx, `UPDATE mattermost_events SET status='succeeded',succeeded_at=CURRENT_TIMESTAMP,last_error=NULL,lease_owner=NULL,leased_at=NULL,lease_expires_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, event.ID); err != nil {
			return fmt.Errorf("mark broadcast Mattermost inbox event succeeded: %w", err)
		}
		return tx.Commit()
	}
	if post.ChannelID == "" {
		post.ChannelID = parsed.ChannelID
	}
	if post.ID == "" || post.ChannelID == "" {
		return errors.New("Mattermost event has no post ID or channel ID")
	}
	if post.RootID == "" {
		post.RootID = post.ID
	}
	if parsed.Type == "" {
		parsed.Type = "posted"
	}
	if parsed.Type == "posted" && strings.TrimSpace(post.Message) == "/end" {
		if p.Surveys == nil {
			return errors.New("survey service is unavailable")
		}
		settings, settingsErr := p.Surveys.Settings(ctx)
		if settingsErr != nil {
			return settingsErr
		}
		if !settings.CentralEndEnabled {
			return errors.New("survey /end command is disabled")
		}
		if strings.TrimSpace(post.RootID) == "" || post.RootID == post.ID {
			return surveys.ErrThreadRequired
		}
		_, err = p.Surveys.HandleEndCommandTx(ctx, tx, surveys.EndCommand{InboxEventID: event.ID, MattermostPostID: post.ID, RootPostID: post.RootID, ChannelID: post.ChannelID, MattermostUserID: post.UserID, OccurredAt: mattermostEventTime(post.CreateAt)})
		if err != nil {
			if errors.Is(err, surveys.ErrConversationClosed) {
				return markMattermostEventSucceeded(ctx, tx, event.ID)
			}
			return err
		}
		return markMattermostEventSucceeded(ctx, tx, event.ID)
	}
	props, err := json.Marshal(post.Props)
	if err != nil {
		return fmt.Errorf("marshal Mattermost post props: %w", err)
	}
	if len(props) == 0 || string(props) == "null" {
		props = []byte(`{}`)
	}
	// An edit/delete updates the durable message, but is not a new customer
	// arrival and must not reopen or increment a notification.
	var messageAlreadyPersisted bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notifier_messages WHERE mattermost_post_id=$1 FOR UPDATE)`, post.ID).Scan(&messageAlreadyPersisted); err != nil {
		return fmt.Errorf("check existing notifier message: %w", err)
	}
	var messageID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO notifier_messages (mattermost_post_id,last_mattermost_event_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,root_post_id,original_post_id,pending_post_id,post_type,message,props,raw_post,create_at_ms,update_at_ms,delete_at_ms,is_pinned,reply_count,is_deleted,deleted_at,sender_username,sender_name) VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),NULLIF($9,''),$10,$11::jsonb,$12::jsonb,$13,$14,$15,$16,$17,$15::bigint>0,CASE WHEN $15::bigint>0 THEN to_timestamp($15::double precision/1000) ELSE NULL END,NULLIF($18,''),NULLIF($18,'')) ON CONFLICT (mattermost_post_id) DO UPDATE SET last_mattermost_event_id=EXCLUDED.last_mattermost_event_id,mattermost_channel_id=EXCLUDED.mattermost_channel_id,mattermost_team_id=EXCLUDED.mattermost_team_id,mattermost_user_id=EXCLUDED.mattermost_user_id,root_post_id=EXCLUDED.root_post_id,original_post_id=EXCLUDED.original_post_id,pending_post_id=EXCLUDED.pending_post_id,post_type=EXCLUDED.post_type,message=EXCLUDED.message,props=EXCLUDED.props,raw_post=EXCLUDED.raw_post,create_at_ms=EXCLUDED.create_at_ms,update_at_ms=EXCLUDED.update_at_ms,delete_at_ms=EXCLUDED.delete_at_ms,is_deleted=(EXCLUDED.delete_at_ms>0),deleted_at=CASE WHEN EXCLUDED.delete_at_ms>0 THEN to_timestamp(EXCLUDED.delete_at_ms::double precision/1000) ELSE NULL END,is_pinned=EXCLUDED.is_pinned,reply_count=EXCLUDED.reply_count,sender_username=COALESCE(EXCLUDED.sender_username,notifier_messages.sender_username),sender_name=COALESCE(EXCLUDED.sender_name,notifier_messages.sender_name),updated_at=CURRENT_TIMESTAMP RETURNING id`, post.ID, event.ID, post.ChannelID, parsed.TeamID, post.UserID, post.RootID, post.OriginalID, post.PendingID, post.Type, post.Message, props, parsed.RawPost, post.CreateAt, post.UpdateAt, post.DeleteAt, post.Pinned, post.ReplyCount, parsed.SenderName).Scan(&messageID)
	if err != nil {
		return fmt.Errorf("persist notifier message: %w", err)
	}
	customer, err := isCustomer(ctx, tx, post.UserID, post.Type, post.Props)
	if err != nil {
		return err
	}
	if customer {
		if err = recomputeNotification(ctx, tx, post.RootID, post.ChannelID, parsed.TeamID, !messageAlreadyPersisted && parsed.Type == "posted"); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(map[string]any{"mattermost_event_id": event.ID, "notifier_message_id": messageID, "mattermost_post_id": post.ID, "root_post_id": post.RootID, "event_type": parsed.Type})
	if err != nil {
		return err
	}
	if customer {
		for _, topic := range []string{"notifier", fmt.Sprintf("notifier:%d", messageID)} {
			if _, err = tx.ExecContext(ctx, `INSERT INTO notifier_realtime_events (notifier_message_id,idempotency_key,topic,event_type,payload) VALUES ($1,$2,$3,$4,$5::jsonb) ON CONFLICT (idempotency_key) DO NOTHING`, messageID, fmt.Sprintf("mattermost-event:%d:%s", event.ID, topic), topic, parsed.Type, payload); err != nil {
				return fmt.Errorf("write notifier realtime outbox: %w", err)
			}
		}
	} else if parsed.Type == "posted" {
		// Agent replies refresh open conversation views without emitting the
		// audible customer notification associated with posted events.
		if _, err = tx.ExecContext(ctx, `INSERT INTO notifier_realtime_events (notifier_message_id,idempotency_key,topic,event_type,payload) VALUES ($1,$2,'notifier','message.updated',$3::jsonb) ON CONFLICT (idempotency_key) DO NOTHING`, messageID, fmt.Sprintf("mattermost-event:%d:agent-message-updated", event.ID), payload); err != nil {
			return fmt.Errorf("write Agent reply realtime update: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mattermost_events SET status='succeeded',succeeded_at=CURRENT_TIMESTAMP,last_error=NULL,lease_owner=NULL,leased_at=NULL,lease_expires_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, event.ID); err != nil {
		return fmt.Errorf("mark Mattermost inbox event succeeded: %w", err)
	}
	return tx.Commit()
}

func markMattermostEventSucceeded(ctx context.Context, tx *sql.Tx, eventID int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE mattermost_events SET status='succeeded',succeeded_at=CURRENT_TIMESTAMP,last_error=NULL,lease_owner=NULL,leased_at=NULL,lease_expires_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, eventID); err != nil {
		return fmt.Errorf("mark Mattermost inbox event succeeded: %w", err)
	}
	return tx.Commit()
}

func mattermostEventTime(milliseconds int64) time.Time {
	if milliseconds > 0 {
		return time.UnixMilli(milliseconds).UTC()
	}
	return time.Now().UTC()
}

func parseMattermostEvent(raw json.RawMessage) (parsedMattermostEvent, error) {
	var envelope mattermostRawEvent
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return parsedMattermostEvent{}, fmt.Errorf("decode Mattermost raw event: %w", err)
	}
	if len(envelope.Post) == 0 {
		envelope.Post = envelope.Data.Post
	}
	if envelope.ChannelID == "" {
		envelope.ChannelID = envelope.Data.ChannelID
	}
	if envelope.TeamID == "" {
		envelope.TeamID = envelope.Data.TeamID
	}
	if envelope.Type == "" {
		envelope.Type = envelope.Event
	}
	if envelope.SenderName == "" {
		envelope.SenderName = envelope.Data.SenderName
	}
	postRaw := envelope.Post
	if len(postRaw) > 0 && postRaw[0] == '"' {
		var encoded string
		if err := json.Unmarshal(postRaw, &encoded); err != nil {
			return parsedMattermostEvent{}, fmt.Errorf("decode embedded Mattermost post: %w", err)
		}
		postRaw = []byte(encoded)
	}
	var post mattermostPost
	if len(postRaw) == 0 || json.Unmarshal(postRaw, &post) != nil {
		return parsedMattermostEvent{}, errors.New("Mattermost raw event has no valid post")
	}
	return parsedMattermostEvent{envelope.Type, envelope.ChannelID, envelope.TeamID, strings.TrimPrefix(envelope.SenderName, "@"), post, postRaw}, nil
}
func isBroadcastProps(props map[string]any) bool {
	return mattermostPropBool(props, "from_broadcast")
}

func mattermostPropBool(props map[string]any, key string) bool {
	value, ok := props[key]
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

func isCustomer(ctx context.Context, tx *sql.Tx, userID, postType string, props map[string]any) (bool, error) {
	if userID == "" || postType != "" || isBroadcastProps(props) || mattermostPropBool(props, "from_survey") || mattermostPropBool(props, "survey_close_confirmation") {
		return false, nil
	}
	if value, ok := props["type"].(string); ok && value != "" {
		return false, nil
	}
	var managedAgent bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agents WHERE mattermost_user_id=$1 AND status='active')`, userID).Scan(&managedAgent); err != nil {
		return false, fmt.Errorf("classify Mattermost sender: %w", err)
	}
	return !managedAgent, nil
}

// recomputeNotification derives the preview from persisted, non-deleted customer posts, so edits/deletes cannot leave stale notifier state.
func recomputeNotification(ctx context.Context, tx *sql.Tx, rootID, channelID, teamID string, isNewCustomerCreate bool) error {
	var postID, userID, message, senderName string
	var createAt int64
	err := tx.QueryRowContext(ctx, `SELECT m.mattermost_post_id,COALESCE(m.mattermost_user_id,''),m.message,m.create_at_ms,COALESCE(m.sender_name,m.sender_username,c.name,'') FROM notifier_messages m LEFT JOIN customers c ON c.mattermost_user_id=m.mattermost_user_id AND c.status='active' LEFT JOIN agents a ON a.mattermost_user_id=m.mattermost_user_id AND a.status='active' WHERE m.root_post_id=$1 AND m.is_deleted=FALSE AND a.id IS NULL ORDER BY m.create_at_ms DESC,m.id DESC LIMIT 1`, rootID).Scan(&postID, &userID, &message, &createAt, &senderName)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `UPDATE channel_notifications SET message='',latest_customer_post_id=NULL,new_messages_count=0,updated_at=CURRENT_TIMESTAMP WHERE mattermost_post_id=$1`, rootID)
		return err
	}
	if err != nil {
		return fmt.Errorf("find latest customer notifier message: %w", err)
	}
	postedAt := time.UnixMilli(createAt)
	var channelName, teamName string
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(c.display_name,c.name),COALESCE(t.display_name,t.name) FROM mattermost_channels c LEFT JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.mattermost_channel_id=$1`, channelID).Scan(&channelName, &teamName)
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM channel_notifications WHERE mattermost_post_id=$1 FOR UPDATE`, rootID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO channel_notifications (mattermost_post_id,latest_customer_post_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,sender_username,sender_name,message,channel_name,team_name,is_read,is_archived,new_messages_count,posted_at,created_at,updated_at) VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$6,$7,NULLIF($8,''),NULLIF($9,''),FALSE,FALSE,1,$10,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, rootID, postID, channelID, teamID, userID, senderName, message, channelName, teamName, postedAt)
		return err
	}
	if err != nil {
		return fmt.Errorf("lock channel notification: %w", err)
	}
	if isNewCustomerCreate {
		_, err = tx.ExecContext(ctx, `UPDATE channel_notifications SET latest_customer_post_id=$1,mattermost_channel_id=$2,mattermost_team_id=COALESCE(NULLIF($3,''),mattermost_team_id),mattermost_user_id=$4,sender_username=$5,sender_name=$5,message=$6,channel_name=COALESCE(NULLIF($7,''),channel_name),team_name=COALESCE(NULLIF($8,''),team_name),posted_at=$9,is_read=FALSE,is_archived=FALSE,workflow_status='active',new_messages_count=new_messages_count+1,closed_at=NULL,closed_by_agent_id=NULL,closed_by_mattermost_user_id=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$10`, postID, channelID, teamID, userID, senderName, message, channelName, teamName, postedAt, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE channel_notifications SET latest_customer_post_id=$1,mattermost_channel_id=$2,mattermost_team_id=COALESCE(NULLIF($3,''),mattermost_team_id),mattermost_user_id=$4,sender_username=$5,sender_name=$5,message=$6,channel_name=COALESCE(NULLIF($7,''),channel_name),team_name=COALESCE(NULLIF($8,''),team_name),posted_at=$9,updated_at=CURRENT_TIMESTAMP WHERE id=$10`, postID, channelID, teamID, userID, senderName, message, channelName, teamName, postedAt, id)
	}
	return err
}
