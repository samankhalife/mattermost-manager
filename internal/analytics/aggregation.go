package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// RebuildDaily atomically replaces one UTC aggregate day from current fact state.
func (s *Service) RebuildDaily(ctx context.Context, date time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := rebuildDailyTx(ctx, tx, date); err != nil {
		return err
	}
	return tx.Commit()
}

func rebuildDailyTx(ctx context.Context, tx *sql.Tx, date time.Time) error {
	start := time.Date(date.UTC().Year(), date.UTC().Month(), date.UTC().Day(), 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	// The date-scoped lock serializes maintenance and fact-triggered rebuilds.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('analytics_daily_metrics'),$1)`, start.Unix()/86400); err != nil {
		return fmt.Errorf("lock analytics daily metrics: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM analytics_daily_metrics WHERE metric_date=$1`, start); err != nil {
		return err
	}
	for _, dimension := range []struct {
		kind, expression string
		grouped          bool
	}{
		{"total", `''`, false}, {"agent", `COALESCE(first_reply_agent_id::text,resolver_agent_id::text,current_owner_agent_id::text,'')`, true}, {"team", `COALESCE(team_id,'')`, true}, {"channel", `channel_id`, true}, {"user", `COALESCE(customer_user_id,'')`, true},
	} {
		query := `INSERT INTO analytics_daily_metrics(metric_date,dimension_type,dimension_id,lifecycle,conversations_created,conversations_open,conversations_resolved,conversations_archived,conversations_waiting,conversations_incident,conversations_unanswered,first_reply_count,first_reply_seconds_sum,first_reply_seconds_min,first_reply_seconds_max,resolution_count,resolution_seconds_sum,resolution_seconds_min,resolution_seconds_max,first_reply_sla_errors,resolution_sla_errors,owned_threads,csat_eligible,csat_responses,csat_score_sum,csat_score_min,csat_score_max,csat_score_errors,source_watermark,generated_at)
SELECT $1::date,$3::text,` + dimension.expression + `,CASE WHEN is_archived THEN 'archived' ELSE 'current' END,
COUNT(*) FILTER(WHERE opened_at>=$1::timestamptz AND opened_at<$2::timestamptz),
COUNT(*) FILTER(WHERE opened_at<$2::timestamptz AND (resolved_at IS NULL OR resolved_at>=$1::timestamptz)),
COUNT(*) FILTER(WHERE resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
COUNT(*) FILTER(WHERE is_archived AND resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
COUNT(*) FILTER(WHERE workflow_status='waiting' AND opened_at<$2::timestamptz AND (resolved_at IS NULL OR resolved_at>=$1::timestamptz)),
COUNT(*) FILTER(WHERE is_incident AND opened_at<$2::timestamptz AND (resolved_at IS NULL OR resolved_at>=$1::timestamptz)),
COUNT(*) FILTER(WHERE first_agent_reply_at IS NULL AND opened_at<$2::timestamptz AND (resolved_at IS NULL OR resolved_at>=$1::timestamptz)),
COUNT(first_reply_seconds) FILTER(WHERE first_agent_reply_at>=$1::timestamptz AND first_agent_reply_at<$2::timestamptz),
COALESCE(SUM(first_reply_seconds) FILTER(WHERE first_agent_reply_at>=$1::timestamptz AND first_agent_reply_at<$2::timestamptz),0),
MIN(first_reply_seconds) FILTER(WHERE first_agent_reply_at>=$1::timestamptz AND first_agent_reply_at<$2::timestamptz),
MAX(first_reply_seconds) FILTER(WHERE first_agent_reply_at>=$1::timestamptz AND first_agent_reply_at<$2::timestamptz),
COUNT(resolution_seconds) FILTER(WHERE resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
COALESCE(SUM(resolution_seconds) FILTER(WHERE resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),0),
MIN(resolution_seconds) FILTER(WHERE resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
MAX(resolution_seconds) FILTER(WHERE resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
COUNT(*) FILTER(WHERE first_reply_sla_breached AND first_agent_reply_at>=$1::timestamptz AND first_agent_reply_at<$2::timestamptz),
COUNT(*) FILTER(WHERE resolution_sla_breached AND resolved_at>=$1::timestamptz AND resolved_at<$2::timestamptz),
COUNT(*) FILTER(WHERE current_owner_agent_id IS NOT NULL AND is_resolved=FALSE AND opened_at<$2::timestamptz),
COUNT(*) FILTER(WHERE csat_eligible AND opened_at>=$1::timestamptz AND opened_at<$2::timestamptz),
COUNT(csat_score) FILTER(WHERE csat_responded_at>=$1::timestamptz AND csat_responded_at<$2::timestamptz),
COALESCE(SUM(csat_score) FILTER(WHERE csat_responded_at>=$1::timestamptz AND csat_responded_at<$2::timestamptz),0),
MIN(csat_score) FILTER(WHERE csat_responded_at>=$1::timestamptz AND csat_responded_at<$2::timestamptz),
MAX(csat_score) FILTER(WHERE csat_responded_at>=$1::timestamptz AND csat_responded_at<$2::timestamptz),
COUNT(*) FILTER(WHERE csat_score<=2 AND csat_responded_at>=$1::timestamptz AND csat_responded_at<$2::timestamptz),MAX(source_updated_at),CURRENT_TIMESTAMP
FROM analytics_conversation_facts
WHERE opened_at<$2::timestamptz AND (resolved_at IS NULL OR resolved_at>=$1::timestamptz OR first_agent_reply_at>=$1::timestamptz OR csat_responded_at>=$1::timestamptz)
GROUP BY CASE WHEN is_archived THEN 'archived' ELSE 'current' END`
		if dimension.grouped {
			query += `,` + dimension.expression
		}
		if _, err := tx.ExecContext(ctx, query, start, end, dimension.kind); err != nil {
			return fmt.Errorf("rebuild %s analytics daily metrics: %w", dimension.kind, err)
		}
	}
	return nil
}
