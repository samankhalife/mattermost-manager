package surveys

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrNotAgent           = errors.New("survey command sender is not an active Agent")
	ErrThreadRequired     = errors.New("survey command requires a Mattermost thread")
	ErrConversationClosed = errors.New("conversation is already closed")
)

// EndCommand is the durable Mattermost command context applied inside the inbox transaction.
type EndCommand struct {
	InboxEventID, NotificationID int64
	MattermostPostID             string
	RootPostID                   string
	ChannelID                    string
	MattermostUserID             string
	OccurredAt                   time.Time
}

// EndCommandResult describes the closed conversation and any queued survey.
type EndCommandResult struct {
	NotificationID int64
	AgentID        int64
	AgentName      string
	SurveyID       *int64
}

// HandleEndCommandTx closes one exact thread and writes post-commit side effects durably.
func (s *Service) HandleEndCommandTx(ctx context.Context, tx *sql.Tx, command EndCommand) (EndCommandResult, error) {
	if tx == nil {
		return EndCommandResult{}, errors.New("survey end command requires a transaction")
	}
	if strings.TrimSpace(command.RootPostID) == "" {
		return EndCommandResult{}, ErrThreadRequired
	}
	if strings.TrimSpace(command.ChannelID) == "" || strings.TrimSpace(command.MattermostUserID) == "" {
		return EndCommandResult{}, ErrNotAgent
	}
	if command.OccurredAt.IsZero() {
		command.OccurredAt = s.now().UTC()
	}
	var result EndCommandResult
	if err := tx.QueryRowContext(ctx, `SELECT id,name FROM agents WHERE mattermost_user_id=$1 AND status='active'`, command.MattermostUserID).Scan(&result.AgentID, &result.AgentName); errors.Is(err, sql.ErrNoRows) {
		return EndCommandResult{}, ErrNotAgent
	} else if err != nil {
		return EndCommandResult{}, err
	}
	var notification struct {
		id                                                         int64
		closed                                                     sql.NullTime
		customer, team, productName, tagName                       sql.NullString
		owner, productID, tagID                                    sql.NullInt64
		channelName, teamName, senderName, senderUsername, message string
	}
	err := tx.QueryRowContext(ctx, `SELECT n.id,n.closed_at,n.mattermost_user_id,n.mattermost_team_id,n.assigned_to_agent_id,n.acknowledge_product_id,n.acknowledge_tag_id,COALESCE(n.channel_name,''),COALESCE(n.team_name,''),COALESCE(n.sender_name,''),COALESCE(n.sender_username,''),n.message,COALESCE((SELECT name FROM products WHERE id=n.acknowledge_product_id),''),COALESCE((SELECT name FROM product_tags WHERE id=n.acknowledge_tag_id),'') FROM channel_notifications n WHERE n.mattermost_post_id=$1 AND n.mattermost_channel_id=$2 FOR UPDATE`, command.RootPostID, command.ChannelID).Scan(&notification.id, &notification.closed, &notification.customer, &notification.team, &notification.owner, &notification.productID, &notification.tagID, &notification.channelName, &notification.teamName, &notification.senderName, &notification.senderUsername, &notification.message, &notification.productName, &notification.tagName)
	if errors.Is(err, sql.ErrNoRows) {
		return EndCommandResult{}, ErrNotFound
	}
	if err != nil {
		return EndCommandResult{}, err
	}
	result.NotificationID = notification.id
	settings, err := settingsTxFull(ctx, tx)
	if err != nil {
		return EndCommandResult{}, err
	}
	if notification.closed.Valid {
		return result, ErrConversationClosed
	}
	_, err = tx.ExecContext(ctx, `UPDATE channel_notifications SET closed_at=$1,closed_by_agent_id=$2,closed_by_mattermost_user_id=$3,is_archived=TRUE,is_read=TRUE,new_messages_count=0,acknowledged_by=COALESCE(acknowledged_by,$2),acknowledged_at=CASE WHEN acknowledged_by IS NULL THEN $1 ELSE acknowledged_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$4 AND closed_at IS NULL`, command.OccurredAt, result.AgentID, command.MattermostUserID, notification.id)
	if err != nil {
		return EndCommandResult{}, err
	}
	_, _ = tx.ExecContext(ctx, `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,acknowledge_notes,created_at,updated_at) VALUES($1,$2,'closed','/end',$3,$3)`, notification.id, result.AgentID, command.OccurredAt)
	metadata, _ := json.Marshal(map[string]any{"mattermost_post_id": command.MattermostPostID, "root_post_id": command.RootPostID, "channel_id": command.ChannelID})
	_, _ = tx.ExecContext(ctx, `INSERT INTO analytics_conversation_events(notification_id,event_type,actor_agent_id,occurred_at,from_state,to_state,metadata,idempotency_key) VALUES($1,'closed',$2,$3,'open','closed',$4::jsonb,$5) ON CONFLICT(idempotency_key) DO NOTHING`, notification.id, result.AgentID, command.OccurredAt, metadata, fmt.Sprintf("mattermost-end:%d", command.InboxEventID))
	var confirmationJobID int64
	if settings.CloseConfirmationEnabled {
		confirmationJobID, err = enqueueJobTx(ctx, tx, "survey_close_confirmation", fmt.Sprintf("close-confirmation:%d:%d", notification.id, command.InboxEventID), map[string]any{"notification_id": notification.id, "channel_id": command.ChannelID, "root_post_id": command.RootPostID, "agent_id": result.AgentID, "agent_name": result.AgentName}, command.OccurredAt, 8)
		if err != nil {
			return EndCommandResult{}, err
		}
	}
	if !settings.AutomaticCSATEnabled || settings.ConversationTemplateID < 1 || !notification.customer.Valid || notification.customer.String == "" {
		return result, nil
	}
	var optedOut bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM survey_opt_outs WHERE mattermost_user_id=$1 AND survey_type IN ('','conversation_csat'))`, notification.customer.String).Scan(&optedOut); err != nil {
		return EndCommandResult{}, err
	}
	if optedOut {
		return result, nil
	}
	var resolutionCycle int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(resolution_cycle),0)+1 FROM surveys WHERE notification_id=$1 AND survey_type='conversation_csat'`, notification.id).Scan(&resolutionCycle); err != nil {
		return EndCommandResult{}, err
	}
	var version TemplateVersion
	var labels []byte
	err = tx.QueryRowContext(ctx, `SELECT v.id,v.template_id,v.version,v.locale,v.direction,v.title,v.message,COALESCE(v.close_confirmation_text,''),v.thank_you_text,COALESCE(v.low_score_text,''),v.expired_text,v.unauthorized_text,v.already_responded_text,v.option_labels,v.created_at FROM survey_templates t JOIN survey_template_versions v ON v.template_id=t.id AND v.version=t.current_version WHERE t.id=$1 AND t.is_active=TRUE ORDER BY (v.locale=$2) DESC,v.id LIMIT 1`, settings.ConversationTemplateID, settings.DefaultLocale).Scan(&version.ID, &version.TemplateID, &version.Version, &version.Locale, &version.Direction, &version.Title, &version.Message, &version.CloseConfirmationText, &version.ThankYouText, &version.LowScoreText, &version.ExpiredText, &version.UnauthorizedText, &version.AlreadyRespondedText, &labels, &version.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return EndCommandResult{}, err
	}
	_ = json.Unmarshal(labels, &version.OptionLabels)
	values := map[string]string{"agent_name": result.AgentName, "customer_name": firstNonEmpty(notification.senderName, notification.senderUsername), "team_name": notification.teamName, "channel_name": notification.channelName, "closed_at": command.OccurredAt.Format(time.RFC3339), "conversation_id": fmt.Sprint(notification.id)}
	title, err := Render(version.Title, values)
	if err != nil {
		return EndCommandResult{}, err
	}
	message, err := Render(version.Message, values)
	if err != nil {
		return EndCommandResult{}, err
	}
	expires := command.OccurredAt.Add(time.Duration(settings.ConversationExpiryHours) * time.Hour)
	content, _ := json.Marshal(map[string]any{"title": title, "message": message, "option_labels": version.OptionLabels, "locale": version.Locale, "direction": version.Direction, "thank_you_text": version.ThankYouText, "low_score_text": version.LowScoreText, "expired_text": version.ExpiredText, "unauthorized_text": version.UnauthorizedText, "already_responded_text": version.AlreadyRespondedText})
	var surveyID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO surveys(survey_type,template_version_id,notification_id,resolution_cycle,recipient_user_id,mattermost_team_id,mattermost_channel_id,root_post_id,delivery_mode,status,delivery_key,rendered_content,resolver_agent_id,owner_agent_id,product_id,tag_id,eligible_at,queued_at,expires_at) VALUES('conversation_csat',$1,$2,$3,$4,NULLIF($5,''),$6,$7,'thread','queued',$8,$9::jsonb,$10,$11,$12,$13,$14::timestamptz,$14::timestamptz,$15::timestamptz) RETURNING id`, version.ID, notification.id, resolutionCycle, notification.customer.String, nullableString(notification.team), command.ChannelID, command.RootPostID, fmt.Sprintf("conversation-csat:%d:%d", notification.id, resolutionCycle), content, result.AgentID, nullableInt64(notification.owner), nullableInt64(notification.productID), nullableInt64(notification.tagID), command.OccurredAt, expires).Scan(&surveyID)
	if err != nil {
		return EndCommandResult{}, err
	}
	result.SurveyID = &surveyID
	available := command.OccurredAt.Add(time.Duration(settings.SendDelaySeconds) * time.Second)
	if _, err := enqueueJobTx(ctx, tx, "survey_deliver", fmt.Sprintf("survey-deliver:%d", surveyID), map[string]any{"survey_id": surveyID, "after_confirmation_job": confirmationJobID}, available, 8); err != nil {
		return EndCommandResult{}, err
	}
	return result, nil
}

func settingsTxFull(ctx context.Context, tx *sql.Tx) (Settings, error) {
	var v Settings
	err := tx.QueryRowContext(ctx, `SELECT central_end_enabled,close_confirmation_enabled,automatic_csat_enabled,response_changes_enabled,COALESCE(conversation_template_id,0),send_delay_seconds,conversation_expiry_hours,cooldown_hours,default_locale FROM survey_settings WHERE singleton=TRUE`).Scan(&v.CentralEndEnabled, &v.CloseConfirmationEnabled, &v.AutomaticCSATEnabled, &v.ResponseChangesEnabled, &v.ConversationTemplateID, &v.SendDelaySeconds, &v.ConversationExpiryHours, &v.CooldownHours, &v.DefaultLocale)
	return v, err
}

func enqueueJobTx(ctx context.Context, tx *sql.Tx, typ, key string, payload any, available time.Time, attempts int) (int64, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,max_attempts,available_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key RETURNING id`, typ, key, body, attempts, available).Scan(&id)
	return id, err
}

func nullableString(v sql.NullString) any {
	if v.Valid {
		return v.String
	}
	return nil
}
func nullableInt64(v sql.NullInt64) any {
	if v.Valid {
		return v.Int64
	}
	return nil
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
