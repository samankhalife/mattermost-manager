package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Performance computes event metrics directly from facts and notifier audit events.
// Archive is the authoritative resolution event; daily aggregates are not used here so
// lifecycle and timezone boundaries remain consistent with the selected filter.
func (s *Service) Performance(ctx context.Context, filter Filter) (PerformanceSummary, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return PerformanceSummary{}, err
	}
	result := PerformanceSummary{Filter: resolved.Filter}
	scope, scopeArgs := performanceScope(resolved, 4)
	lifecycle := performanceLifecycle(resolved.Lifecycle)
	query := `WITH base AS (
SELECT f.*,n.is_archived AS notification_is_archived,n.merged_into_notification_id,
       archive.archive_at
FROM analytics_conversation_facts f
JOIN channel_notifications n ON n.id=f.notification_id
LEFT JOIN LATERAL (
  SELECT MIN(l.created_at) AS archive_at
  FROM acknowledgment_logs l
  WHERE l.channel_notification_id=n.id AND l.action='archived'
) archive ON TRUE
WHERE n.merged_into_notification_id IS NULL AND (` + scope + `)
), eligible AS (
SELECT * FROM base e WHERE ` + lifecycle + `
)
SELECT
 COUNT(*) FILTER (WHERE e.first_agent_reply_at >= $2 AND e.first_agent_reply_at < $3),
 COALESCE(SUM(e.first_reply_seconds) FILTER (WHERE e.first_agent_reply_at >= $2 AND e.first_agent_reply_at < $3),0),
 COUNT(*) FILTER (WHERE e.archive_at >= $2 AND e.archive_at < $3),
 COALESCE(SUM(EXTRACT(EPOCH FROM (e.archive_at-e.opened_at))::bigint) FILTER (WHERE e.archive_at >= $2 AND e.archive_at < $3),0),
 COUNT(DISTINCT e.notification_id) FILTER (WHERE e.archive_at >= $2 AND e.archive_at < $3),
 COUNT(*) FILTER (WHERE e.first_reply_sla_target_seconds IS NOT NULL AND e.opened_at + e.first_reply_sla_target_seconds * INTERVAL '1 second' >= $2 AND e.opened_at + e.first_reply_sla_target_seconds * INTERVAL '1 second' < $3 AND e.opened_at + e.first_reply_sla_target_seconds * INTERVAL '1 second' <= $1 AND (e.first_agent_reply_at IS NULL OR e.first_agent_reply_at > e.opened_at + e.first_reply_sla_target_seconds * INTERVAL '1 second')),
 COUNT(*) FILTER (WHERE e.resolution_sla_target_seconds IS NOT NULL AND e.opened_at + e.resolution_sla_target_seconds * INTERVAL '1 second' >= $2 AND e.opened_at + e.resolution_sla_target_seconds * INTERVAL '1 second' < $3 AND e.opened_at + e.resolution_sla_target_seconds * INTERVAL '1 second' <= $1 AND (e.archive_at IS NULL OR e.archive_at > e.opened_at + e.resolution_sla_target_seconds * INTERVAL '1 second')),
 MAX(e.source_updated_at),MAX(e.updated_at)
FROM eligible e`
	args := []any{s.now(), resolved.From, resolved.To}
	args = append(args, scopeArgs...)
	var firstCount, firstSum, resolutionCount, resolutionSum int64
	var through, generated sql.NullTime
	if err := s.DB.QueryRowContext(ctx, query, args...).Scan(
		&firstCount, &firstSum, &resolutionCount, &resolutionSum,
		&result.ResolvedThreads, &result.FirstReplySLAErrors, &result.ResolutionSLAErrors,
		&through, &generated,
	); err != nil {
		return result, err
	}
	result.FirstReplyAverageSeconds = ratioMetric(firstSum, firstCount, "no answered conversations")
	result.ResolutionAverageSeconds = ratioMetric(resolutionSum, resolutionCount, "no archived conversations")
	result.CSATScoreAverage = MetricValue{Available: false, Reason: "CSAT is not configured or has no responses"}
	result.CSATSatisfactionPercent = MetricValue{Available: false, Reason: "CSAT is not configured or has no responses"}
	result.CSATCoveragePercent = MetricValue{Available: false, Reason: "CSAT is not configured or has no eligible surveys"}
	result.Freshness = freshness(through, generated)
	return result, nil
}

func performanceScope(filter ResolvedFilter, first int) (string, []any) {
	switch filter.Scope {
	case ScopeAgent:
		return fmt.Sprintf("n.assigned_to_agent_id=$%d", first), []any{filter.ScopeID}
	case ScopeTeam:
		return fmt.Sprintf("n.mattermost_team_id=$%d", first), []any{filter.ScopeID}
	case ScopeChannel:
		return fmt.Sprintf("n.mattermost_channel_id=$%d", first), []any{filter.ScopeID}
	case ScopeUser:
		return fmt.Sprintf("n.mattermost_user_id=$%d", first), []any{filter.ScopeID}
	default:
		return "TRUE", nil
	}
}

func performanceLifecycle(lifecycle Lifecycle) string {
	switch lifecycle {
	case LifecycleArchived:
		return "e.archive_at >= $2 AND e.archive_at < $3"
	case LifecycleAll:
		return "(e.notification_is_archived=FALSE OR (e.archive_at >= $2 AND e.archive_at < $3))"
	default:
		return "e.notification_is_archived=FALSE"
	}
}

type bucketSpec struct {
	Granularity string
	Step        string
}

func performanceBucket(resolved ResolvedFilter) bucketSpec {
	switch resolved.Preset {
	case PresetDaily:
		return bucketSpec{"hour", "1 hour"}
	case PresetWeekly, PresetMonthly:
		return bucketSpec{"day", "1 day"}
	case PresetQuarterly:
		return bucketSpec{"week", "1 week"}
	case PresetYearly:
		return bucketSpec{"month", "1 month"}
	}
	duration := resolved.To.Sub(resolved.From)
	switch {
	case duration <= 48*time.Hour:
		return bucketSpec{"hour", "1 hour"}
	case duration <= 31*24*time.Hour:
		return bucketSpec{"day", "1 day"}
	case duration <= 180*24*time.Hour:
		return bucketSpec{"week", "1 week"}
	default:
		return bucketSpec{"month", "1 month"}
	}
}

func factScope(filter ResolvedFilter, alias string, startArg int) (string, []any) {
	if filter.Scope == ScopeTotal {
		return fmt.Sprintf(" AND $%d::text=''", startArg), []any{""}
	}
	column := map[Scope]string{
		ScopeAgent:   "COALESCE(" + alias + ".first_reply_agent_id," + alias + ".resolver_agent_id," + alias + ".current_owner_agent_id)::text",
		ScopeTeam:    alias + ".team_id",
		ScopeChannel: alias + ".channel_id",
		ScopeUser:    alias + ".customer_user_id",
	}[filter.Scope]
	return fmt.Sprintf(" AND %s=$%d", column, startArg), []any{filter.ScopeID}
}

func (s *Service) Timeseries(ctx context.Context, filter Filter) ([]TimePoint, Freshness, error) {
	// Facts normalize the authoritative archive event into resolved_at so summary,
	// timeseries, and rankings share the same resolution lifecycle.
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return nil, Freshness{}, err
	}
	spec := performanceBucket(resolved)
	scopeArg := resolved.ScopeID
	if resolved.Scope == ScopeTotal {
		scopeArg = ""
	}
	scopeSQL, _ := factScope(resolved, "f", 4)
	args := []any{resolved.From, resolved.To, resolved.Timezone, scopeArg, spec.Step, resolved.Lifecycle}
	query := `WITH buckets AS (
SELECT generate_series($1::timestamptz,$2::timestamptz-($5::interval),$5::interval) AS bucket
), facts AS (
SELECT f.*,
CASE WHEN $5='1 hour' THEN date_trunc('hour',f.opened_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 day' THEN date_trunc('day',f.opened_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 week' THEN date_trunc('week',f.opened_at AT TIME ZONE $3) AT TIME ZONE $3
ELSE date_trunc('month',f.opened_at AT TIME ZONE $3) AT TIME ZONE $3 END opened_bucket,
CASE WHEN f.resolved_at IS NULL THEN NULL WHEN $5='1 hour' THEN date_trunc('hour',f.resolved_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 day' THEN date_trunc('day',f.resolved_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 week' THEN date_trunc('week',f.resolved_at AT TIME ZONE $3) AT TIME ZONE $3
ELSE date_trunc('month',f.resolved_at AT TIME ZONE $3) AT TIME ZONE $3 END resolved_bucket,
CASE WHEN f.first_agent_reply_at IS NULL THEN NULL WHEN $5='1 hour' THEN date_trunc('hour',f.first_agent_reply_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 day' THEN date_trunc('day',f.first_agent_reply_at AT TIME ZONE $3) AT TIME ZONE $3
WHEN $5='1 week' THEN date_trunc('week',f.first_agent_reply_at AT TIME ZONE $3) AT TIME ZONE $3
ELSE date_trunc('month',f.first_agent_reply_at AT TIME ZONE $3) AT TIME ZONE $3 END reply_bucket
FROM analytics_conversation_facts f WHERE (f.opened_at>=$1 AND f.opened_at<$2 OR f.resolved_at>=$1 AND f.resolved_at<$2 OR f.first_agent_reply_at>=$1 AND f.first_agent_reply_at<$2)` + scopeSQL + `
AND ($6='all' OR f.is_archived=($6='archived'))
)
SELECT b.bucket,
COUNT(*) FILTER(WHERE f.opened_bucket=b.bucket),COUNT(*) FILTER(WHERE f.resolved_bucket=b.bucket),
COUNT(f.first_reply_seconds) FILTER(WHERE f.reply_bucket=b.bucket),COALESCE(SUM(f.first_reply_seconds) FILTER(WHERE f.reply_bucket=b.bucket),0),
COUNT(f.resolution_seconds) FILTER(WHERE f.resolved_bucket=b.bucket),COALESCE(SUM(f.resolution_seconds) FILTER(WHERE f.resolved_bucket=b.bucket),0),
COUNT(*) FILTER(WHERE f.reply_bucket=b.bucket AND f.first_reply_sla_breached),COUNT(*) FILTER(WHERE f.resolved_bucket=b.bucket AND f.resolution_sla_breached),
COUNT(*) FILTER(WHERE f.opened_bucket=b.bucket AND f.csat_eligible),COUNT(f.csat_score) FILTER(WHERE f.opened_bucket=b.bucket),COALESCE(SUM(f.csat_score) FILTER(WHERE f.opened_bucket=b.bucket),0),
MAX(f.source_updated_at),MAX(f.updated_at)
FROM buckets b LEFT JOIN facts f ON f.opened_bucket=b.bucket OR f.resolved_bucket=b.bucket OR f.reply_bucket=b.bucket
GROUP BY b.bucket ORDER BY b.bucket LIMIT 401`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, Freshness{}, err
	}
	defer rows.Close()
	var result []TimePoint
	var latestThrough, latestGenerated time.Time
	for rows.Next() {
		var point TimePoint
		var firstCount, firstSum, resolutionCount, resolutionSum, eligible, responses, scoreSum int64
		var through, generated sql.NullTime
		if err := rows.Scan(&point.Bucket, &point.Conversations, &point.Resolved, &firstCount, &firstSum, &resolutionCount, &resolutionSum, &point.FirstReplySLAErrors, &point.ResolutionSLAErrors, &eligible, &responses, &scoreSum, &through, &generated); err != nil {
			return nil, Freshness{}, err
		}
		point.FirstReplyAverageSeconds = ratio(firstSum, firstCount)
		point.ResolutionAverageSeconds = ratio(resolutionSum, resolutionCount)
		point.CSATScoreAverage = ratio(scoreSum, responses)
		point.CSATCoveragePercent = percent(responses, eligible)
		result = append(result, point)
		if through.Valid && through.Time.After(latestThrough) {
			latestThrough = through.Time
		}
		if generated.Valid && generated.Time.After(latestGenerated) {
			latestGenerated = generated.Time
		}
	}
	if len(result) > MaxDataPoints {
		return nil, Freshness{}, errors.New("analytics query exceeds maximum data points")
	}
	fresh := Freshness{DataThrough: latestThrough, GeneratedAt: latestGenerated, Timezone: resolved.Timezone, Granularity: spec.Granularity}
	return result, fresh, rows.Err()
}
