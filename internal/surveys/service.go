package surveys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type AnalyticsRecorder interface {
	RecordCSAT(context.Context, int64, int, string, string, time.Time) error
}
type Service struct {
	DB        *sql.DB
	Analytics AnalyticsRecorder
	now       func() time.Time
}

func New(db *sql.DB, analytics AnalyticsRecorder) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("survey database is required")
	}
	return &Service{DB: db, Analytics: analytics, now: time.Now}, nil
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	var v Settings
	var validated sql.NullTime
	var updatedBy sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT central_end_enabled,close_confirmation_enabled,automatic_csat_enabled,campaigns_enabled,campaign_launch_enabled,response_changes_enabled,exports_enabled,scheduling_enabled,COALESCE(conversation_template_id,0),COALESCE(general_template_id,0),COALESCE(expected_bot_username,''),COALESCE(resolved_bot_user_id,''),bot_validated_at,COALESCE(callback_base_url,''),send_delay_seconds,conversation_expiry_hours,campaign_expiry_days,cooldown_hours,low_score_threshold,satisfied_score_threshold,delivery_rate_per_minute,delivery_batch_size,max_campaign_channels,default_locale,monthly_timezone,updated_by,updated_at FROM survey_settings WHERE singleton=TRUE`).Scan(&v.CentralEndEnabled, &v.CloseConfirmationEnabled, &v.AutomaticCSATEnabled, &v.CampaignsEnabled, &v.CampaignLaunchEnabled, &v.ResponseChangesEnabled, &v.ExportsEnabled, &v.SchedulingEnabled, &v.ConversationTemplateID, &v.GeneralTemplateID, &v.ExpectedBotUsername, &v.ResolvedBotUserID, &validated, &v.CallbackBaseURL, &v.SendDelaySeconds, &v.ConversationExpiryHours, &v.CampaignExpiryDays, &v.CooldownHours, &v.LowScoreThreshold, &v.SatisfiedScoreThreshold, &v.DeliveryRatePerMinute, &v.DeliveryBatchSize, &v.MaxCampaignChannels, &v.DefaultLocale, &v.MonthlyTimezone, &updatedBy, &v.UpdatedAt)
	if validated.Valid {
		t := validated.Time
		v.BotValidatedAt = &t
	}
	if updatedBy.Valid {
		id := updatedBy.Int64
		v.UpdatedBy = &id
	}
	if v.ResolvedBotUserID != "" {
		v.ResolvedBotUsername = v.ExpectedBotUsername
	}
	return v, err
}
func validateSettings(v Settings) error {
	if strings.TrimSpace(v.CallbackBaseURL) != "" {
		callback := strings.ToLower(strings.TrimSpace(v.CallbackBaseURL))
		if strings.Contains(callback, ":5173") {
			return fmt.Errorf("callback base URL must point to the manager API, not the frontend development server")
		}
	}
	if v.LowScoreThreshold < 1 || v.SatisfiedScoreThreshold > 5 || v.LowScoreThreshold >= v.SatisfiedScoreThreshold {
		return fmt.Errorf("invalid score thresholds")
	}
	if v.ConversationExpiryHours < 1 || v.CampaignExpiryDays < 1 || v.DeliveryBatchSize < 1 || v.DeliveryRatePerMinute < 1 {
		return fmt.Errorf("invalid survey limits")
	}
	return nil
}
func (s *Service) UpdateSettings(ctx context.Context, v Settings, actor int64) (Settings, error) {
	if err := validateSettings(v); err != nil {
		return Settings{}, err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE survey_settings SET central_end_enabled=$1,close_confirmation_enabled=$2,automatic_csat_enabled=$3,campaigns_enabled=$4,campaign_launch_enabled=$5,response_changes_enabled=$6,exports_enabled=$7,scheduling_enabled=$8,conversation_template_id=NULLIF($9,0),general_template_id=NULLIF($10,0),expected_bot_username=NULLIF($11,''),callback_base_url=NULLIF($12,''),send_delay_seconds=$13,conversation_expiry_hours=$14,campaign_expiry_days=$15,cooldown_hours=$16,low_score_threshold=$17,satisfied_score_threshold=$18,delivery_rate_per_minute=$19,delivery_batch_size=$20,max_campaign_channels=$21,default_locale=$22,monthly_timezone=$23,updated_by=$24,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`, v.CentralEndEnabled, v.CloseConfirmationEnabled, v.AutomaticCSATEnabled, v.CampaignsEnabled, v.CampaignLaunchEnabled, v.ResponseChangesEnabled, v.ExportsEnabled, v.SchedulingEnabled, v.ConversationTemplateID, v.GeneralTemplateID, v.ExpectedBotUsername, v.CallbackBaseURL, v.SendDelaySeconds, v.ConversationExpiryHours, v.CampaignExpiryDays, v.CooldownHours, v.LowScoreThreshold, v.SatisfiedScoreThreshold, v.DeliveryRatePerMinute, v.DeliveryBatchSize, v.MaxCampaignChannels, v.DefaultLocale, v.MonthlyTimezone, actor)
	if err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx)
}
func (s *Service) RecordBotIdentity(ctx context.Context, userID, username string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE survey_settings SET resolved_bot_user_id=$1,expected_bot_username=COALESCE(NULLIF(expected_bot_username,''),$2),bot_validated_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`, userID, username)
	return err
}

func (s *Service) CreateTestSurvey(ctx context.Context, channelID string, actor int64) (Survey, TemplateVersion, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Survey{}, TemplateVersion{}, err
	}
	templateID := settings.GeneralTemplateID
	if templateID < 1 {
		templateID = settings.ConversationTemplateID
	}
	if templateID < 1 {
		return Survey{}, TemplateVersion{}, ErrInvalidTemplate
	}
	template, err := s.Template(ctx, templateID)
	if err != nil {
		return Survey{}, TemplateVersion{}, err
	}
	now := s.now().UTC()
	expires := now.Add(time.Duration(settings.ConversationExpiryHours) * time.Hour)
	content, err := json.Marshal(map[string]any{"title": template.Version.Title, "message": template.Version.Message, "option_labels": template.Version.OptionLabels, "locale": template.Version.Locale, "direction": template.Version.Direction, "thank_you_text": template.Version.ThankYouText, "low_score_text": template.Version.LowScoreText, "expired_text": template.Version.ExpiredText, "unauthorized_text": template.Version.UnauthorizedText, "already_responded_text": template.Version.AlreadyRespondedText})
	if err != nil {
		return Survey{}, TemplateVersion{}, err
	}
	var survey Survey
	survey.Type = GeneralCampaign
	survey.TemplateVersionID = template.Version.ID
	survey.MattermostChannelID = channelID
	survey.DeliveryMode = "channel"
	survey.Status = "queued"
	survey.DeliveryKey = fmt.Sprintf("test-survey:%d:%d", actor, now.UnixNano())
	survey.RenderedContent = map[string]any{}
	survey.ExpiresAt = expires
	err = s.DB.QueryRowContext(ctx, `INSERT INTO surveys(survey_type,template_version_id,mattermost_channel_id,delivery_mode,status,delivery_key,rendered_content,queued_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9) RETURNING id`, survey.Type, survey.TemplateVersionID, survey.MattermostChannelID, survey.DeliveryMode, survey.Status, survey.DeliveryKey, content, now, expires).Scan(&survey.ID)
	return survey, template.Version, err
}

func (s *Service) MarkTestSurveySent(ctx context.Context, surveyID int64, postID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE surveys SET status='sent',survey_post_id=$2,sent_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, surveyID, postID)
	return err
}

var allowedVariables = map[string]struct{}{"agent_name": {}, "customer_name": {}, "team_name": {}, "channel_name": {}, "closed_at": {}, "conversation_id": {}}

func ValidateTemplate(input TemplateInput) error {
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.Message) == "" || len(input.OptionLabels) != 5 {
		return ErrInvalidTemplate
	}
	for _, v := range input.AllowedVariables {
		if _, ok := allowedVariables[v]; !ok {
			return fmt.Errorf("%w: unknown variable %s", ErrInvalidTemplate, v)
		}
	}
	for _, v := range input.OptionLabels {
		if strings.TrimSpace(v) == "" {
			return ErrInvalidTemplate
		}
	}
	return nil
}
func Render(text string, values map[string]string) (string, error) {
	out := text
	for {
		start := strings.Index(out, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(out[start+2:], "}}")
		if end < 0 {
			return "", ErrInvalidTemplate
		}
		end += start + 2
		key := strings.TrimSpace(out[start+2 : end])
		if _, ok := allowedVariables[key]; !ok {
			return "", fmt.Errorf("%w: unknown variable %s", ErrInvalidTemplate, key)
		}
		out = out[:start] + values[key] + out[end+2:]
	}
	return out, nil
}
func (s *Service) CreateTemplate(ctx context.Context, input TemplateInput, actor int64) (Template, error) {
	if err := ValidateTemplate(input); err != nil {
		return Template{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Template{}, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO survey_templates(slug,survey_type,name,is_active,current_version,created_by) VALUES($1,$2,$3,$4,1,$5) RETURNING id`, input.Slug, input.Type, input.Name, input.Active, actor).Scan(&id)
	if err != nil {
		return Template{}, err
	}
	labels, _ := json.Marshal(input.OptionLabels)
	vars, _ := json.Marshal(input.AllowedVariables)
	_, err = tx.ExecContext(ctx, `INSERT INTO survey_template_versions(template_id,version,locale,direction,title,message,close_confirmation_text,thank_you_text,low_score_text,expired_text,unauthorized_text,already_responded_text,option_labels,allowed_variables,created_by) VALUES($1,1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, id, input.Locale, input.Direction, input.Title, input.Message, input.CloseConfirmationText, input.ThankYouText, input.LowScoreText, input.ExpiredText, input.UnauthorizedText, input.AlreadyRespondedText, labels, vars, actor)
	if err != nil {
		return Template{}, err
	}
	if err = tx.Commit(); err != nil {
		return Template{}, err
	}
	return s.Template(ctx, id)
}
func (s *Service) Template(ctx context.Context, id int64) (Template, error) {
	var t Template
	var labels, vars []byte
	err := s.DB.QueryRowContext(ctx, `SELECT t.id,t.slug,t.survey_type,t.name,t.is_active,t.current_version,v.id,v.template_id,v.version,v.locale,v.direction,v.title,v.message,COALESCE(v.close_confirmation_text,''),v.thank_you_text,COALESCE(v.low_score_text,''),v.expired_text,v.unauthorized_text,v.already_responded_text,v.option_labels,v.allowed_variables,v.created_at FROM survey_templates t JOIN survey_template_versions v ON v.template_id=t.id AND v.version=t.current_version WHERE t.id=$1 ORDER BY v.locale LIMIT 1`, id).Scan(&t.ID, &t.Slug, &t.Type, &t.Name, &t.Active, &t.CurrentVersion, &t.Version.ID, &t.Version.TemplateID, &t.Version.Version, &t.Version.Locale, &t.Version.Direction, &t.Version.Title, &t.Version.Message, &t.Version.CloseConfirmationText, &t.Version.ThankYouText, &t.Version.LowScoreText, &t.Version.ExpiredText, &t.Version.UnauthorizedText, &t.Version.AlreadyRespondedText, &labels, &vars, &t.Version.CreatedAt)
	if err == sql.ErrNoRows {
		return Template{}, ErrNotFound
	}
	json.Unmarshal(labels, &t.Version.OptionLabels)
	json.Unmarshal(vars, &t.Version.AllowedVariables)
	return t, err
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func hashToken(v string) string { sum := sha256.Sum256([]byte(v)); return hex.EncodeToString(sum[:]) }
func (s *Service) IssueActionTokens(ctx context.Context, surveyID int64, expiry time.Time) (map[int]string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := map[int]string{}
	for score := 1; score <= 5; score++ {
		token, err := randomToken()
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO survey_action_tokens(token_hash,survey_id,score,expires_at) VALUES($1,$2,$3,$4)`, hashToken(token), surveyID, score, expiry); err != nil {
			return nil, err
		}
		out[score] = token
	}
	return out, tx.Commit()
}
func (s *Service) Respond(ctx context.Context, req InteractiveRequest) (InteractiveResult, error) {
	now := req.OccurredAt
	if now.IsZero() {
		now = s.now().UTC()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return InteractiveResult{}, err
	}
	defer tx.Rollback()
	var surveyID int64
	var score int
	var expires time.Time
	var status, recipient, channel, post string
	err = tx.QueryRowContext(ctx, `SELECT t.survey_id,t.score,t.expires_at,s.status,COALESCE(s.recipient_user_id,''),s.mattermost_channel_id,COALESCE(s.survey_post_id,'') FROM survey_action_tokens t JOIN surveys s ON s.id=t.survey_id WHERE t.token_hash=$1 AND t.revoked_at IS NULL FOR UPDATE`, hashToken(req.Token)).Scan(&surveyID, &score, &expires, &status, &recipient, &channel, &post)
	if err == sql.ErrNoRows {
		return InteractiveResult{}, ErrNotFound
	}
	if err != nil {
		return InteractiveResult{}, err
	}
	if !now.Before(expires) || status == "expired" || status == "cancelled" {
		return InteractiveResult{}, ErrExpired
	}
	if channel != req.ChannelID || (post != "" && post != req.PostID) {
		return InteractiveResult{}, ErrWrongRespondent
	}
	if recipient != "" && recipient != req.MattermostUserID {
		return InteractiveResult{}, ErrWrongRespondent
	}
	settings, err := settingsTx(ctx, tx)
	if err != nil {
		return InteractiveResult{}, err
	}
	var responseID int64
	var previous sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT id,current_score FROM survey_responses WHERE survey_id=$1 AND mattermost_user_id=$2 FOR UPDATE`, surveyID, req.MattermostUserID).Scan(&responseID, &previous)
	changed := false
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `INSERT INTO survey_responses(survey_id,mattermost_user_id,current_score,first_submitted_at,last_submitted_at,source_channel_id,source_post_id) VALUES($1,$2,$3,$4,$4,$5,$6) RETURNING id`, surveyID, req.MattermostUserID, score, now, req.ChannelID, req.PostID).Scan(&responseID)
		if err != nil {
			return InteractiveResult{}, err
		}
	} else if err != nil {
		return InteractiveResult{}, err
	} else {
		if previous.Int64 == int64(score) {
			return InteractiveResult{SurveyID: surveyID, ResponseID: responseID, Score: score, Message: "already recorded"}, tx.Commit()
		}
		if !settings.ResponseChangesEnabled {
			return InteractiveResult{}, ErrResponseLocked
		}
		changed = true
		_, err = tx.ExecContext(ctx, `UPDATE survey_responses SET current_score=$3,last_submitted_at=$4,revision_count=revision_count+1 WHERE id=$1 AND survey_id=$2`, responseID, surveyID, score, now)
		if err != nil {
			return InteractiveResult{}, err
		}
	}
	var previousAny any
	if previous.Valid {
		previousAny = previous.Int64
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO survey_response_revisions(response_id,previous_score,new_score,changed_at,source_metadata) VALUES($1,$2,$3,$4,$5)`, responseID, previousAny, score, now, `{"source":"mattermost"}`)
	if err != nil {
		return InteractiveResult{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE surveys SET status='responded',first_responded_at=COALESCE(first_responded_at,$2),last_responded_at=$2,current_score=$3,response_count=(SELECT COUNT(*) FROM survey_responses WHERE survey_id=$1),updated_at=CURRENT_TIMESTAMP WHERE id=$1`, surveyID, now, score)
	if err != nil {
		return InteractiveResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return InteractiveResult{}, err
	}
	if s.Analytics != nil {
		_ = s.Analytics.RecordCSAT(ctx, surveyID, score, "", "mattermost_interactive", now)
	}
	return InteractiveResult{SurveyID: surveyID, ResponseID: responseID, Score: score, Changed: changed, Message: "recorded"}, nil
}
func settingsTx(ctx context.Context, tx *sql.Tx) (Settings, error) {
	var v Settings
	err := tx.QueryRowContext(ctx, `SELECT response_changes_enabled FROM survey_settings WHERE singleton=TRUE`).Scan(&v.ResponseChangesEnabled)
	return v, err
}

func validateCampaignInput(input CampaignInput) error {
	if strings.TrimSpace(input.Name) == "" || input.TemplateVersionID < 1 {
		return ErrConflict
	}
	switch input.TargetMode {
	case "selected_channels", "selected_teams", "all_active_channels":
	default:
		return ErrConflict
	}
	if strings.TrimSpace(input.Locale) == "" {
		return ErrConflict
	}
	if input.ScheduledAt != nil && input.ExpiresAt != nil && !input.ExpiresAt.After(*input.ScheduledAt) {
		return ErrConflict
	}
	return nil
}

func (s *Service) CreateCampaign(ctx context.Context, input CampaignInput, actor int64) (Campaign, error) {
	if err := validateCampaignInput(input); err != nil {
		return Campaign{}, err
	}
	rules, _ := json.Marshal(input.AudienceRules)
	var c Campaign
	err := s.DB.QueryRowContext(ctx, `INSERT INTO survey_campaigns(name,template_version_id,target_mode,audience_rules,locale,scheduled_at,expires_at,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,name,target_mode,status,locale,template_version_id,scheduled_at,expires_at,created_by,created_at,updated_at`, input.Name, input.TemplateVersionID, input.TargetMode, rules, input.Locale, input.ScheduledAt, input.ExpiresAt, actor).Scan(&c.ID, &c.Name, &c.TargetMode, &c.Status, &c.Locale, &c.TemplateVersionID, &c.ScheduledAt, &c.ExpiresAt, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt)
	c.AudienceRules = input.AudienceRules
	return c, err
}

func (s *Service) DeleteCampaign(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM survey_campaigns WHERE id=$1 FOR UPDATE`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if status != "draft" && status != "ready" {
		return fmt.Errorf("%w: only draft or ready campaigns can be deleted", ErrConflict)
	}
	var delivered bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM surveys WHERE campaign_id=$1 OR EXISTS(SELECT 1 FROM survey_campaign_targets WHERE campaign_id=$1 AND status NOT IN ('pending','cancelled')))`, id).Scan(&delivered); err != nil {
		return err
	}
	if delivered {
		return fmt.Errorf("%w: campaign already has delivery activity", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM survey_campaigns WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) UpdateCampaign(ctx context.Context, id int64, input CampaignInput, actor int64) (Campaign, error) {
	if err := validateCampaignInput(input); err != nil {
		return Campaign{}, err
	}
	rules, _ := json.Marshal(input.AudienceRules)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, err
	}
	defer tx.Rollback()
	var status string
	var before []byte
	if err = tx.QueryRowContext(ctx, `SELECT status,jsonb_build_object('name',name,'template_version_id',template_version_id,'target_mode',target_mode,'audience_rules',audience_rules,'locale',locale,'scheduled_at',scheduled_at,'expires_at',expires_at) FROM survey_campaigns WHERE id=$1 FOR UPDATE`, id).Scan(&status, &before); err == sql.ErrNoRows {
		return Campaign{}, ErrNotFound
	} else if err != nil {
		return Campaign{}, err
	}
	if status != "draft" && status != "ready" {
		return Campaign{}, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE survey_campaigns SET name=$2,template_version_id=$3,target_mode=$4,audience_rules=$5,locale=$6,scheduled_at=$7,expires_at=$8,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, input.Name, input.TemplateVersionID, input.TargetMode, rules, input.Locale, input.ScheduledAt, input.ExpiresAt); err != nil {
		return Campaign{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO survey_audit_logs(actor_agent_id,action,entity_type,entity_id,before_data,after_data) VALUES($1,'updated','campaign',$2,$3,jsonb_build_object('name',$4,'template_version_id',$5,'target_mode',$6,'audience_rules',$7::jsonb,'locale',$8,'scheduled_at',$9,'expires_at',$10))`, actor, id, before, input.Name, input.TemplateVersionID, input.TargetMode, rules, input.Locale, input.ScheduledAt, input.ExpiresAt); err != nil {
		return Campaign{}, err
	}
	if err = tx.Commit(); err != nil {
		return Campaign{}, err
	}
	return s.Campaign(ctx, id)
}

var campaignTransitions = map[string]map[string]bool{"draft": {"ready": true, "cancelled": true}, "ready": {"scheduled": true, "queued": true, "cancelled": true}, "scheduled": {"queued": true, "cancelled": true}, "queued": {"sending": true, "paused": true, "cancelled": true}, "sending": {"paused": true, "completed": true, "completed_with_errors": true, "cancelled": true}, "paused": {"sending": true, "cancelled": true}, "completed_with_errors": {"queued": true}}

func (s *Service) TransitionCampaign(ctx context.Context, id int64, to string, actor int64) (Campaign, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, err
	}
	defer tx.Rollback()
	var from string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM survey_campaigns WHERE id=$1 FOR UPDATE`, id).Scan(&from); err == sql.ErrNoRows {
		return Campaign{}, ErrNotFound
	}
	if err != nil {
		return Campaign{}, err
	}
	if !campaignTransitions[from][to] {
		return Campaign{}, ErrInvalidTransition
	}
	_, err = tx.ExecContext(ctx, `UPDATE survey_campaigns SET status=$2,confirmed_by=CASE WHEN $2 IN ('scheduled','queued') THEN $3 ELSE confirmed_by END,confirmed_at=CASE WHEN $2 IN ('scheduled','queued') THEN CURRENT_TIMESTAMP ELSE confirmed_at END,started_at=CASE WHEN $2='sending' THEN COALESCE(started_at,CURRENT_TIMESTAMP) ELSE started_at END,completed_at=CASE WHEN $2 IN ('completed','completed_with_errors','cancelled') THEN CURRENT_TIMESTAMP ELSE completed_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, to, actor)
	if err != nil {
		return Campaign{}, err
	}
	if to == "queued" {
		if err = s.enqueueCampaignDeliveriesTx(ctx, tx, id); err != nil {
			return Campaign{}, err
		}
	}
	_, _ = tx.ExecContext(ctx, `INSERT INTO survey_audit_logs(actor_agent_id,action,entity_type,entity_id,before_data,after_data) VALUES($1,'status_changed','campaign',$2,jsonb_build_object('status',$3),jsonb_build_object('status',$4))`, actor, id, from, to)
	if err = tx.Commit(); err != nil {
		return Campaign{}, err
	}
	return s.Campaign(ctx, id)
}
func (s *Service) enqueueCampaignDeliveriesTx(ctx context.Context, tx *sql.Tx, campaignID int64) error {
	var templateVersionID int64
	var expires *time.Time
	var rules []byte
	if err := tx.QueryRowContext(ctx, `SELECT template_version_id,expires_at,audience_rules FROM survey_campaigns WHERE id=$1`, campaignID).Scan(&templateVersionID, &expires, &rules); err != nil {
		return err
	}
	var title, message, thankYou, lowScore, locale, direction string
	var labels []byte
	if err := tx.QueryRowContext(ctx, `SELECT title,message,thank_you_text,COALESCE(low_score_text,''),locale,direction,option_labels FROM survey_template_versions WHERE id=$1`, templateVersionID).Scan(&title, &message, &thankYou, &lowScore, &locale, &direction, &labels); err != nil {
		return err
	}
	var audienceRules map[string]any
	_ = json.Unmarshal(rules, &audienceRules)
	if value := strings.TrimSpace(fmt.Sprint(audienceRules["title"])); value != "" {
		title = value
	}
	if value := strings.TrimSpace(fmt.Sprint(audienceRules["question"])); value != "" {
		message = value
	}
	if value := strings.TrimSpace(fmt.Sprint(audienceRules["thank_you_text"])); value != "" {
		thankYou = value
	}
	if custom, ok := audienceRules["option_labels"].([]any); ok && len(custom) == 5 {
		labels, _ = json.Marshal(custom)
	}
	content, _ := json.Marshal(map[string]any{"title": title, "message": message, "option_labels": json.RawMessage(labels), "locale": locale, "direction": direction, "thank_you_text": thankYou, "low_score_text": lowScore})
	deadline := time.Now().UTC().Add(7 * 24 * time.Hour)
	if expires != nil {
		deadline = *expires
	}
	rows, err := tx.QueryContext(ctx, `SELECT mattermost_channel_id,COALESCE(mattermost_team_id,'') FROM survey_campaign_targets WHERE campaign_id=$1 AND status IN ('pending','failed') ORDER BY mattermost_channel_id`, campaignID)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var channelID, teamID string
		if err = rows.Scan(&channelID, &teamID); err != nil {
			return err
		}
		var surveyID int64
		key := fmt.Sprintf("campaign:%d:channel:%s", campaignID, channelID)
		err = tx.QueryRowContext(ctx, `INSERT INTO surveys(survey_type,template_version_id,campaign_id,mattermost_team_id,mattermost_channel_id,delivery_mode,status,delivery_key,rendered_content,eligible_at,queued_at,expires_at) VALUES('general_campaign',$1,$2,NULLIF($3,''),$4,'channel','queued',$5,$6::jsonb,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$7) ON CONFLICT(delivery_key) DO UPDATE SET updated_at=CURRENT_TIMESTAMP RETURNING id`, templateVersionID, campaignID, teamID, channelID, key, content, deadline).Scan(&surveyID)
		if err != nil {
			return err
		}
		if _, err = enqueueJobTx(ctx, tx, "survey_deliver", fmt.Sprintf("survey-deliver:%d", surveyID), map[string]any{"survey_id": surveyID}, time.Now().UTC(), 8); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE survey_campaign_targets SET status='queued',queued_at=CURRENT_TIMESTAMP,last_error=NULL WHERE campaign_id=$1 AND mattermost_channel_id=$2`, campaignID, channelID); err != nil {
			return err
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if count == 0 {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE survey_campaigns SET status='sending',started_at=COALESCE(started_at,CURRENT_TIMESTAMP),updated_at=CURRENT_TIMESTAMP WHERE id=$1`, campaignID)
	return err
}

func (s *Service) Campaign(ctx context.Context, id int64) (Campaign, error) {
	var c Campaign
	var rules []byte
	var created, confirmed sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,template_version_id,target_mode,audience_rules,status,locale,scheduled_at,expires_at,created_by,confirmed_by,total_targets,sent_count,responded_count,failed_count,skipped_count,created_at,updated_at FROM survey_campaigns WHERE id=$1`, id).Scan(&c.ID, &c.Name, &c.TemplateVersionID, &c.TargetMode, &rules, &c.Status, &c.Locale, &c.ScheduledAt, &c.ExpiresAt, &created, &confirmed, &c.TotalTargets, &c.SentCount, &c.RespondedCount, &c.FailedCount, &c.SkippedCount, &c.CreatedAt, &c.UpdatedAt)
	if err == sql.ErrNoRows {
		return Campaign{}, ErrNotFound
	}
	json.Unmarshal(rules, &c.AudienceRules)
	if created.Valid {
		c.CreatedBy = &created.Int64
	}
	if confirmed.Valid {
		c.ConfirmedBy = &confirmed.Int64
	}
	return c, err
}
func (s *Service) SnapshotAudience(ctx context.Context, campaignID int64, preview AudiencePreview) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range preview.Targets {
		_, err = tx.ExecContext(ctx, `INSERT INTO survey_campaign_targets(campaign_id,mattermost_channel_id,mattermost_team_id,channel_name,team_name) VALUES($1,$2,NULLIF($3,''),$4,$5) ON CONFLICT DO NOTHING`, campaignID, t.ChannelID, t.TeamID, t.ChannelName, t.TeamName)
		if err != nil {
			return err
		}
	}
	for _, m := range preview.Members {
		_, err = tx.ExecContext(ctx, `INSERT INTO survey_campaign_audience(campaign_id,mattermost_user_id,mattermost_channel_id,mattermost_team_id,eligible,exclusion_reason) VALUES($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,'')) ON CONFLICT DO NOTHING`, campaignID, m.UserID, m.ChannelID, m.TeamID, m.Eligible, m.ExclusionReason)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE survey_campaigns SET total_targets=(SELECT COUNT(*) FROM survey_campaign_targets WHERE campaign_id=$1),updated_at=CURRENT_TIMESTAMP WHERE id=$1`, campaignID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) ExpireBatch(ctx context.Context, limit int) (BatchResult, error) {
	if limit < 1 {
		limit = 100
	}
	res, err := s.DB.ExecContext(ctx, `WITH due AS (SELECT id FROM surveys WHERE status IN ('pending','queued','sent') AND expires_at<=CURRENT_TIMESTAMP ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED) UPDATE surveys s SET status='expired',updated_at=CURRENT_TIMESTAMP FROM due WHERE s.id=due.id`, limit)
	if err != nil {
		return BatchResult{}, err
	}
	n, _ := res.RowsAffected()
	return BatchResult{Processed: int(n), Complete: n < int64(limit)}, nil
}
func (s *Service) CleanupBatch(ctx context.Context, limit int) (BatchResult, error) {
	if limit < 1 {
		limit = 500
	}
	res, err := s.DB.ExecContext(ctx, `WITH old AS (SELECT token_hash FROM survey_action_tokens WHERE expires_at<CURRENT_TIMESTAMP-INTERVAL '30 days' ORDER BY expires_at LIMIT $1) DELETE FROM survey_action_tokens t USING old WHERE t.token_hash=old.token_hash`, limit)
	if err != nil {
		return BatchResult{}, err
	}
	n, _ := res.RowsAffected()
	return BatchResult{Processed: int(n), Complete: n < int64(limit)}, nil
}
func (s *Service) CreateExport(ctx context.Context, actor int64, filters map[string]any) (ExportJob, error) {
	body, _ := json.Marshal(filters)
	var j ExportJob
	err := s.DB.QueryRowContext(ctx, `INSERT INTO survey_export_jobs(requested_by,filters) VALUES($1,$2) RETURNING id,requested_by,status,expires_at,created_at`, actor, body).Scan(&j.ID, &j.RequestedBy, &j.Status, &j.ExpiresAt, &j.CreatedAt)
	j.Filters = filters
	return j, err
}
