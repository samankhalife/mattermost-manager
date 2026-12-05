package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/queue"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
)

type surveyDeliverPayload struct {
	SurveyID             int64 `json:"survey_id"`
	AfterConfirmationJob int64 `json:"after_confirmation_job,omitempty"`
}

type surveyCloseConfirmationPayload struct {
	NotificationID int64  `json:"notification_id"`
	ChannelID      string `json:"channel_id"`
	RootPostID     string `json:"root_post_id"`
	AgentID        int64  `json:"agent_id"`
	AgentName      string `json:"agent_name"`
}

func (h Handlers) SurveyCloseConfirmation(ctx context.Context, job queue.Job) error {
	var payload surveyCloseConfirmationPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.NotificationID < 1 || strings.TrimSpace(payload.ChannelID) == "" || strings.TrimSpace(payload.RootPostID) == "" {
		return errors.New("invalid survey close confirmation payload")
	}
	var message string
	err := h.DB.QueryRowContext(ctx, `SELECT COALESCE(v.close_confirmation_text,'') FROM survey_settings s JOIN survey_templates t ON t.id=s.conversation_template_id JOIN survey_template_versions v ON v.template_id=t.id AND v.version=t.current_version WHERE s.singleton=TRUE ORDER BY (v.locale=s.default_locale) DESC,v.id LIMIT 1`).Scan(&message)
	if err != nil {
		return err
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return nil
	}
	_, err = h.MM.CreatePost(ctx, mattermost.Post{ChannelID: payload.ChannelID, RootID: payload.RootPostID, Message: message, Props: map[string]any{"from_survey": true, "survey_close_confirmation": true, "notification_id": payload.NotificationID, "go_delivery_key": job.IdempotencyKey}})
	return err
}

func (h Handlers) SurveyDeliver(ctx context.Context, job queue.Job) error {
	var payload surveyDeliverPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.SurveyID < 1 {
		return errors.New("invalid survey delivery payload")
	}
	if payload.AfterConfirmationJob > 0 {
		var status string
		if err := h.DB.QueryRowContext(ctx, `SELECT status FROM go_outbox_jobs WHERE id=$1`, payload.AfterConfirmationJob).Scan(&status); err != nil {
			return err
		}
		if status != "succeeded" {
			return errors.New("survey close confirmation is not complete")
		}
	}
	var channelID, rootPostID, callbackBaseURL, title, message string
	var expires time.Time
	var labelsJSON []byte
	err := h.DB.QueryRowContext(ctx, `SELECT s.mattermost_channel_id,COALESCE(s.root_post_id,''),s.expires_at,COALESCE(ss.callback_base_url,''),COALESCE(s.rendered_content->>'title',''),COALESCE(s.rendered_content->>'message',''),COALESCE(s.rendered_content->'option_labels','[]'::jsonb) FROM surveys s CROSS JOIN survey_settings ss WHERE s.id=$1 AND s.status IN ('queued','failed') FOR UPDATE`, payload.SurveyID).Scan(&channelID, &rootPostID, &expires, &callbackBaseURL, &title, &message, &labelsJSON)
	if err != nil {
		return err
	}
	callbackBaseURL = strings.TrimRight(strings.TrimSpace(callbackBaseURL), "/")
	if callbackBaseURL == "" {
		return errors.New("survey callback base URL is not configured")
	}
	callbackURL := callbackBaseURL + "/api/mattermost/surveys/respond"
	var labels []string
	if err = json.Unmarshal(labelsJSON, &labels); err != nil || len(labels) != 5 {
		labels = []string{"⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"}
	}
	service, err := surveys.New(h.DB, nil)
	if err != nil {
		return err
	}
	tokens, err := service.IssueActionTokens(ctx, payload.SurveyID, expires)
	if err != nil {
		return err
	}
	attachments := surveys.MattermostScoreAttachments(message, labels, callbackURL, tokens)
	post, err := h.MM.CreatePost(ctx, mattermost.Post{ChannelID: channelID, RootID: rootPostID, Message: strings.TrimSpace(title), Props: map[string]any{"from_survey": true, "survey_id": payload.SurveyID, "go_delivery_key": job.IdempotencyKey, "attachments": attachments}})
	if err != nil {
		_, _ = h.DB.ExecContext(ctx, `UPDATE surveys SET status='failed',delivery_attempts=delivery_attempts+1,last_error=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, payload.SurveyID, err.Error())
		return err
	}
	_, err = h.DB.ExecContext(ctx, `UPDATE surveys SET status='sent',survey_post_id=$2,sent_at=CURRENT_TIMESTAMP,delivery_attempts=delivery_attempts+1,last_error=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, payload.SurveyID, post.ID)
	if err != nil {
		return err
	}
	var campaignID sql.NullInt64
	var campaignChannel string
	if err = h.DB.QueryRowContext(ctx, `SELECT campaign_id,mattermost_channel_id FROM surveys WHERE id=$1`, payload.SurveyID).Scan(&campaignID, &campaignChannel); err != nil {
		return err
	}
	if campaignID.Valid {
		_, err = h.DB.ExecContext(ctx, `UPDATE survey_campaign_targets SET status='sent',remote_post_id=$3,attempts=attempts+1,sent_at=CURRENT_TIMESTAMP,last_error=NULL WHERE campaign_id=$1 AND mattermost_channel_id=$2`, campaignID.Int64, campaignChannel, post.ID)
		if err != nil {
			return err
		}
		_, err = h.DB.ExecContext(ctx, `UPDATE survey_campaigns SET sent_count=(SELECT COUNT(*) FROM survey_campaign_targets WHERE campaign_id=$1 AND status='sent'),failed_count=(SELECT COUNT(*) FROM survey_campaign_targets WHERE campaign_id=$1 AND status='failed'),status=CASE WHEN NOT EXISTS(SELECT 1 FROM survey_campaign_targets WHERE campaign_id=$1 AND status IN ('pending','queued')) THEN CASE WHEN EXISTS(SELECT 1 FROM survey_campaign_targets WHERE campaign_id=$1 AND status='failed') THEN 'completed_with_errors' ELSE 'completed' END ELSE status END,completed_at=CASE WHEN NOT EXISTS(SELECT 1 FROM survey_campaign_targets WHERE campaign_id=$1 AND status IN ('pending','queued')) THEN CURRENT_TIMESTAMP ELSE completed_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, campaignID.Int64)
	}
	return err
}
