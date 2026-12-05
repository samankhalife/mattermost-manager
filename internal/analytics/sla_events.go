package analytics

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (s *Service) ActiveSLA(ctx context.Context) (SLASettings, error) {
	var value SLASettings
	err := s.DB.QueryRowContext(ctx, `SELECT id,version,name,first_reply_target_seconds,resolution_target_seconds,effective_from FROM analytics_sla_policies WHERE is_active=TRUE ORDER BY version DESC LIMIT 1`).Scan(&value.ID, &value.Version, &value.Name, &value.FirstReplyTargetSeconds, &value.ResolutionTargetSeconds, &value.EffectiveFrom)
	return value, err
}

func (s *Service) SetGlobalSLA(ctx context.Context, actorID int64, name string, firstReply, resolution time.Duration) (SLASettings, error) {
	if actorID < 1 || firstReply <= 0 || resolution <= 0 {
		return SLASettings{}, errors.New("valid actor and positive SLA targets are required")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Global SLA"
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SLASettings{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE analytics_sla_policies SET is_active=FALSE,effective_to=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE is_active=TRUE`); err != nil {
		return SLASettings{}, err
	}
	var out SLASettings
	err = tx.QueryRowContext(ctx, `INSERT INTO analytics_sla_policies(version,name,first_reply_target_seconds,resolution_target_seconds,effective_from,is_active,created_by) VALUES((SELECT COALESCE(MAX(version),0)+1 FROM analytics_sla_policies),$1,$2,$3,CURRENT_TIMESTAMP,TRUE,$4) RETURNING id,version,name,first_reply_target_seconds,resolution_target_seconds,effective_from`, name, int64(firstReply/time.Second), int64(resolution/time.Second), actorID).Scan(&out.ID, &out.Version, &out.Name, &out.FirstReplyTargetSeconds, &out.ResolutionTargetSeconds, &out.EffectiveFrom)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Service) RecordEvent(ctx context.Context, notificationID int64, eventType string, actorID, targetID *int64, occurred time.Time, from, to string, metadata any, key string) error {
	if notificationID < 1 || strings.TrimSpace(eventType) == "" || strings.TrimSpace(key) == "" {
		return errors.New("notification, event type, and idempotency key are required")
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	if string(body) == "null" {
		body = []byte(`{}`)
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO analytics_conversation_events(notification_id,event_type,actor_agent_id,target_agent_id,occurred_at,from_state,to_state,metadata,idempotency_key) VALUES($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''),$8,$9) ON CONFLICT(idempotency_key) DO NOTHING`, notificationID, eventType, actorID, targetID, occurred, from, to, body, key)
	return err
}

func (s *Service) RecordCSAT(ctx context.Context, surveyID int64, score int, comment, source string, submitted time.Time) error {
	if surveyID < 1 || score < 1 || score > 5 {
		return errors.New("valid survey and score from 1 to 5 are required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO csat_responses(survey_id,score,comment,submitted_at,source) VALUES($1,$2,NULLIF($3,''),$4,NULLIF($5,''))`, surveyID, score, strings.TrimSpace(comment), submitted, source); err != nil {
		return err
	}
	var notificationID int64
	if err = tx.QueryRowContext(ctx, `UPDATE csat_surveys SET status='responded',responded_at=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='pending' AND expires_at>$2 RETURNING notification_id`, surveyID, submitted).Scan(&notificationID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE analytics_conversation_facts SET csat_eligible=TRUE,csat_score=$2,csat_responded_at=$3,updated_at=CURRENT_TIMESTAMP WHERE notification_id=$1`, notificationID, score, submitted); err != nil {
		return err
	}
	return tx.Commit()
}
