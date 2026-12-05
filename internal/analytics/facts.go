package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RefreshFacts rebuilds a bounded notification batch with best-effort message facts.
func (s *Service) RefreshFacts(ctx context.Context, afterID int64, limit int) (int64, int, error) {
	if limit < 1 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return afterID, 0, err
	}
	defer tx.Rollback()
	var policyID sql.NullInt64
	var policyVersion sql.NullInt64
	var firstTarget sql.NullInt64
	var resolutionTarget sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT id,version,first_reply_target_seconds,resolution_target_seconds FROM analytics_sla_policies WHERE is_active=TRUE AND effective_from<=CURRENT_TIMESTAMP AND (effective_to IS NULL OR effective_to>CURRENT_TIMESTAMP) ORDER BY version DESC LIMIT 1`).Scan(&policyID, &policyVersion, &firstTarget, &resolutionTarget)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return afterID, 0, fmt.Errorf("load active analytics SLA: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id
FROM channel_notifications n
LEFT JOIN analytics_conversation_facts f ON f.notification_id=n.id
WHERE n.id>$1
   OR f.notification_id IS NULL
   OR f.source_updated_at IS NULL
   OR n.updated_at>f.source_updated_at
   OR COALESCE((
       SELECT MAX(l.created_at)
       FROM acknowledgment_logs l
       WHERE l.channel_notification_id=n.id AND l.action IN ('archived','unarchived')
   ),n.updated_at)>f.source_updated_at
   OR COALESCE((
       SELECT MAX(m.updated_at)
       FROM notifier_messages m
       WHERE COALESCE(NULLIF(m.root_post_id,''),m.mattermost_post_id)=n.mattermost_post_id
   ),n.updated_at)>f.source_updated_at
   OR (SELECT COUNT(*) FROM notifier_messages m
       WHERE COALESCE(NULLIF(m.root_post_id,''),m.mattermost_post_id)=n.mattermost_post_id
         AND m.is_deleted=FALSE)<>f.customer_message_count+f.agent_message_count
   OR (f.first_reply_sla_target_seconds IS NOT NULL
       AND f.first_reply_sla_breached IS DISTINCT FROM TRUE
       AND f.first_agent_reply_at IS NULL
       AND CURRENT_TIMESTAMP >= f.opened_at + (f.first_reply_sla_target_seconds * INTERVAL '1 second'))
   OR (f.resolution_sla_target_seconds IS NOT NULL
       AND f.resolution_sla_breached IS DISTINCT FROM TRUE
       AND n.is_archived=FALSE
       AND CURRENT_TIMESTAMP >= f.opened_at + (f.resolution_sla_target_seconds * INTERVAL '1 second'))
ORDER BY n.id
LIMIT $2`, afterID, limit)
	if err != nil {
		return afterID, 0, fmt.Errorf("select analytics fact batch: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return afterID, 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return afterID, 0, err
	}
	dirtyDates := map[time.Time]struct{}{}
	for _, id := range ids {
		dates, err := factMetricDates(ctx, tx, id)
		if err != nil {
			return afterID, 0, err
		}
		for _, date := range dates {
			dirtyDates[date] = struct{}{}
		}
		if err := s.refreshOne(ctx, tx, id, policyID, policyVersion, firstTarget, resolutionTarget); err != nil {
			return afterID, 0, err
		}
		dates, err = factMetricDates(ctx, tx, id)
		if err != nil {
			return afterID, 0, err
		}
		for _, date := range dates {
			dirtyDates[date] = struct{}{}
		}
		if id > afterID {
			afterID = id
		}
	}
	for date := range dirtyDates {
		if err := rebuildDailyTx(ctx, tx, date); err != nil {
			return afterID, 0, err
		}
	}
	if len(ids) > 0 {
		_, err = tx.ExecContext(ctx, `UPDATE analytics_refresh_state SET fact_cursor_notification_id=$1,data_through=CURRENT_TIMESTAMP,last_succeeded_at=CURRENT_TIMESTAMP,last_error=NULL,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`, afterID)
		if err != nil {
			return afterID, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return afterID, 0, err
	}
	return afterID, len(ids), nil
}

func factMetricDates(ctx context.Context, tx *sql.Tx, notificationID int64) ([]time.Time, error) {
	rows, err := tx.QueryContext(ctx, `SELECT f.opened_at,f.first_agent_reply_at,f.resolved_at,f.csat_responded_at,archive.archive_at
FROM analytics_conversation_facts f
LEFT JOIN LATERAL (
  SELECT MIN(l.created_at) AS archive_at
  FROM acknowledgment_logs l
  WHERE l.channel_notification_id=f.notification_id AND l.action='archived'
) archive ON TRUE
WHERE f.notification_id=$1`, notificationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dates []time.Time
	for rows.Next() {
		var opened time.Time
		var reply, resolved, csat, archived sql.NullTime
		if err := rows.Scan(&opened, &reply, &resolved, &csat, &archived); err != nil {
			return nil, err
		}
		values := []time.Time{opened}
		if reply.Valid {
			values = append(values, reply.Time)
		}
		if resolved.Valid {
			values = append(values, resolved.Time)
		}
		if csat.Valid {
			values = append(values, csat.Time)
		}
		if archived.Valid {
			values = append(values, archived.Time)
		}
		for _, value := range values {
			dates = append(dates, time.Date(value.UTC().Year(), value.UTC().Month(), value.UTC().Day(), 0, 0, 0, 0, time.UTC))
		}
	}
	return dates, rows.Err()
}

func (s *Service) refreshOne(ctx context.Context, tx *sql.Tx, notificationID int64, policyID, policyVersion, firstTarget, resolutionTarget sql.NullInt64) error {
	_, err := tx.ExecContext(ctx, `WITH notification AS (
SELECT n.*,COALESCE(n.created_at,n.posted_at,CURRENT_TIMESTAMP) fallback_opened FROM channel_notifications n WHERE n.id=$1
),messages AS (
SELECT m.*,a.id managed_agent_id,to_timestamp(m.create_at_ms::double precision/1000) message_at
FROM notifier_messages m LEFT JOIN agents a ON a.mattermost_user_id=m.mattermost_user_id
JOIN notification n ON COALESCE(NULLIF(m.root_post_id,''),m.mattermost_post_id)=n.mattermost_post_id
WHERE m.is_deleted=FALSE
),first_customer AS (
SELECT message_at,mattermost_user_id,sender_username FROM messages WHERE managed_agent_id IS NULL ORDER BY create_at_ms,mattermost_post_id LIMIT 1
),first_reply AS (
SELECT m.message_at,m.managed_agent_id FROM messages m,first_customer c WHERE m.managed_agent_id IS NOT NULL AND m.message_at>=c.message_at ORDER BY m.create_at_ms,m.mattermost_post_id LIMIT 1
),archive_event AS (
SELECT MIN(l.created_at) archive_at,
       (ARRAY_AGG(l.agent_id ORDER BY l.created_at,l.id) FILTER (WHERE l.agent_id IS NOT NULL))[1] archive_agent_id
FROM acknowledgment_logs l
WHERE l.channel_notification_id=$1 AND l.action='archived'
),counts AS (
SELECT COUNT(*) FILTER(WHERE managed_agent_id IS NULL) customer_count,COUNT(*) FILTER(WHERE managed_agent_id IS NOT NULL) agent_count,MAX(updated_at) message_updated_at FROM messages
)
INSERT INTO analytics_conversation_facts(notification_id,root_post_id,customer_user_id,customer_username,team_id,team_name,channel_id,channel_name,opened_at,first_customer_message_at,first_agent_reply_at,first_reply_agent_id,first_reply_seconds,resolved_at,resolver_agent_id,resolution_seconds,current_owner_agent_id,first_owner_agent_id,customer_message_count,agent_message_count,is_resolved,is_archived,is_incident,workflow_status,sla_policy_id,sla_policy_version,first_reply_sla_target_seconds,resolution_sla_target_seconds,first_reply_sla_breached,resolution_sla_breached,source_updated_at,updated_at)
SELECT n.id,n.mattermost_post_id,COALESCE(c.mattermost_user_id,n.mattermost_user_id),COALESCE(c.sender_username,n.sender_username),n.mattermost_team_id,n.team_name,n.mattermost_channel_id,n.channel_name,COALESCE(c.message_at,n.fallback_opened),COALESCE(c.message_at,n.fallback_opened),r.message_at,r.managed_agent_id,CASE WHEN r.message_at IS NULL THEN NULL ELSE GREATEST(0,CEIL(EXTRACT(EPOCH FROM(r.message_at-COALESCE(c.message_at,n.fallback_opened))))::bigint) END,COALESCE(a.archive_at,n.closed_at),COALESCE(a.archive_agent_id,n.closed_by_agent_id),CASE WHEN COALESCE(a.archive_at,n.closed_at) IS NULL THEN NULL ELSE GREATEST(0,EXTRACT(EPOCH FROM(COALESCE(a.archive_at,n.closed_at)-COALESCE(c.message_at,n.fallback_opened)))::bigint) END,n.assigned_to_agent_id,n.first_assigned_to_agent_id,COALESCE(x.customer_count,0),COALESCE(x.agent_count,0),COALESCE(a.archive_at,n.closed_at) IS NOT NULL,n.is_archived,n.is_incident,n.workflow_status,$2,$3,$4,$5,CASE WHEN $4::bigint IS NULL OR COALESCE(x.customer_count,0)=0 THEN NULL WHEN r.message_at IS NULL THEN EXTRACT(EPOCH FROM(CURRENT_TIMESTAMP-COALESCE(c.message_at,n.fallback_opened)))>$4 ELSE EXTRACT(EPOCH FROM(r.message_at-COALESCE(c.message_at,n.fallback_opened)))>$4 END,CASE WHEN $5::bigint IS NULL THEN NULL WHEN COALESCE(a.archive_at,n.closed_at) IS NULL THEN EXTRACT(EPOCH FROM(CURRENT_TIMESTAMP-COALESCE(c.message_at,n.fallback_opened)))>$5 ELSE EXTRACT(EPOCH FROM(COALESCE(a.archive_at,n.closed_at)-COALESCE(c.message_at,n.fallback_opened)))>$5 END,GREATEST(n.updated_at,COALESCE(x.message_updated_at,n.updated_at),COALESCE(a.archive_at,n.updated_at)),CURRENT_TIMESTAMP
FROM notification n LEFT JOIN first_customer c ON TRUE LEFT JOIN first_reply r ON TRUE LEFT JOIN archive_event a ON TRUE LEFT JOIN counts x ON TRUE
ON CONFLICT(notification_id) DO UPDATE SET root_post_id=EXCLUDED.root_post_id,customer_user_id=EXCLUDED.customer_user_id,customer_username=EXCLUDED.customer_username,team_id=EXCLUDED.team_id,team_name=EXCLUDED.team_name,channel_id=EXCLUDED.channel_id,channel_name=EXCLUDED.channel_name,opened_at=EXCLUDED.opened_at,first_customer_message_at=EXCLUDED.first_customer_message_at,first_agent_reply_at=EXCLUDED.first_agent_reply_at,first_reply_agent_id=EXCLUDED.first_reply_agent_id,first_reply_seconds=EXCLUDED.first_reply_seconds,resolved_at=EXCLUDED.resolved_at,resolver_agent_id=EXCLUDED.resolver_agent_id,resolution_seconds=EXCLUDED.resolution_seconds,current_owner_agent_id=EXCLUDED.current_owner_agent_id,first_owner_agent_id=EXCLUDED.first_owner_agent_id,customer_message_count=EXCLUDED.customer_message_count,agent_message_count=EXCLUDED.agent_message_count,is_resolved=EXCLUDED.is_resolved,is_archived=EXCLUDED.is_archived,is_incident=EXCLUDED.is_incident,workflow_status=EXCLUDED.workflow_status,sla_policy_id=COALESCE(analytics_conversation_facts.sla_policy_id,EXCLUDED.sla_policy_id),sla_policy_version=COALESCE(analytics_conversation_facts.sla_policy_version,EXCLUDED.sla_policy_version),first_reply_sla_target_seconds=COALESCE(analytics_conversation_facts.first_reply_sla_target_seconds,EXCLUDED.first_reply_sla_target_seconds),resolution_sla_target_seconds=COALESCE(analytics_conversation_facts.resolution_sla_target_seconds,EXCLUDED.resolution_sla_target_seconds),first_reply_sla_breached=EXCLUDED.first_reply_sla_breached,resolution_sla_breached=EXCLUDED.resolution_sla_breached,source_updated_at=EXCLUDED.source_updated_at,updated_at=CURRENT_TIMESTAMP`, notificationID, nullableInt(policyID), nullableInt(policyVersion), nullableInt(firstTarget), nullableInt(resolutionTarget))
	if err != nil {
		return fmt.Errorf("refresh analytics fact %d: %w", notificationID, err)
	}
	return nil
}

func nullableInt(value sql.NullInt64) any {
	if value.Valid {
		return value.Int64
	}
	return nil
}
