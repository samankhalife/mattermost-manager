package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type operationsRaw struct {
	open, waiting, unread, unanswered, incident, unassigned int64
	created, resolved, answered, breaches                   int64
	firstReplySum                                           int64
}

// OperationsSummary reports event metrics for the period and an as-of-end backlog snapshot.
func (s *Service) OperationsSummary(ctx context.Context, filter Filter) (OperationsSummary, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return OperationsSummary{}, err
	}
	current, err := s.operationsRaw(ctx, resolved, resolved.From, resolved.To)
	if err != nil {
		return OperationsSummary{}, err
	}
	live, err := s.notifierSnapshot(ctx, resolved)
	if err != nil {
		return OperationsSummary{}, err
	}
	current.open = live.open
	current.waiting = live.waiting
	current.incident = live.incident
	current.unread = live.unread
	current.unassigned = live.unassigned
	risk, err := s.firstReplySLARisk(ctx, resolved)
	if err != nil {
		return OperationsSummary{}, err
	}
	current.breaches = risk
	current.firstReplySum, current.answered, err = s.liveFirstReply(ctx, resolved)
	if err != nil {
		return OperationsSummary{}, err
	}
	out := OperationsSummary{Filter: resolved.Filter}
	var previous *operationsRaw
	if resolved.Compare {
		value, queryErr := s.operationsRaw(ctx, resolved, resolved.PreviousFrom, resolved.PreviousTo)
		if queryErr != nil {
			return out, queryErr
		}
		previous = &value
	}
	// Live queue snapshots come from channel_notifications. Historical comparisons
	// remain unavailable until durable queue snapshots exist; mixing fact history
	// with the live notifier table would produce misleading deltas.
	out.Open = compareMetric(current.open, nil, true)
	out.Waiting = compareMetric(current.waiting, nil, true)
	out.Unread = compareMetric(current.unread, nil, true)
	out.Incident = compareMetric(current.incident, nil, true)
	out.Unassigned = compareMetric(current.unassigned, nil, true)
	out.Created = compareMetric(current.created, previousValue(previous, func(v operationsRaw) int64 { return v.created }), false)
	out.Resolved = compareMetric(current.resolved, previousValue(previous, func(v operationsRaw) int64 { return v.resolved }), false)
	out.ResolvedRatePercent = compareFloat(metricPercent(current.resolved, current.created), previousFloat(previous, func(v operationsRaw) float64 { return metricPercent(v.resolved, v.created) }), false)
	out.FirstReplyAverageSeconds = compareSampleMetric(current.firstReplySum, current.answered, nil, func(v operationsRaw) (int64, int64) { return v.firstReplySum, v.answered }, true, "No customer conversations received an Agent reply in the last 24 hours")
	out.FirstReplySLARisk = compareMetric(current.breaches, nil, true)
	out.FirstReplySLABreaches = compareMetric(current.breaches, nil, true)
	out.FirstReplySLACompliance = compareSamplePercent(current.answered-current.breaches, current.answered, previous, func(v operationsRaw) (int64, int64) { return v.answered - v.breaches, v.answered }, false, "No answered conversations in this period")
	out.Freshness, err = s.analyticsFreshness(ctx, resolved.Timezone)
	return out, err
}

func (s *Service) notifierSnapshot(ctx context.Context, filter ResolvedFilter) (operationsRaw, error) {
	where := "n.is_archived=FALSE"
	args := []any{}
	add := func(clause string, value any) {
		args = append(args, value)
		where += " AND " + fmt.Sprintf(clause, len(args))
	}
	switch filter.Scope {
	case ScopeAgent:
		add("n.assigned_to_agent_id=$%d", filter.ScopeID)
	case ScopeTeam:
		add("n.mattermost_team_id=$%d", filter.ScopeID)
	case ScopeChannel:
		add("n.mattermost_channel_id=$%d", filter.ScopeID)
	case ScopeUser:
		add("n.mattermost_user_id=$%d", filter.ScopeID)
	}
	query := `SELECT
COUNT(*) FILTER(WHERE n.workflow_status='active' AND n.is_incident=FALSE),
COUNT(*) FILTER(WHERE n.workflow_status='waiting' AND n.is_incident=FALSE),
COUNT(*) FILTER(WHERE n.is_incident=TRUE),
COUNT(*) FILTER(WHERE n.is_read=FALSE OR n.new_messages_count>0),
COUNT(*) FILTER(WHERE n.assigned_to_agent_id IS NULL)
FROM channel_notifications n WHERE ` + where
	var value operationsRaw
	err := s.DB.QueryRowContext(ctx, query, args...).Scan(&value.open, &value.waiting, &value.incident, &value.unread, &value.unassigned)
	return value, err
}

func (s *Service) firstReplySLARisk(ctx context.Context, filter ResolvedFilter) (int64, error) {
	where, args := factsScope(filter, 1)
	query := `SELECT COUNT(*) FROM analytics_conversation_facts f
WHERE (` + where + `)
  AND f.is_resolved=FALSE
  AND f.is_archived=FALSE
  AND f.first_agent_reply_at IS NULL
  AND f.customer_message_count>0
  AND f.first_reply_sla_target_seconds IS NOT NULL
  AND EXTRACT(EPOCH FROM(CURRENT_TIMESTAMP-f.opened_at))>f.first_reply_sla_target_seconds`
	var count int64
	err := s.DB.QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

func (s *Service) liveFirstReply(ctx context.Context, filter ResolvedFilter) (int64, int64, error) {
	where, args := factsScope(filter, 3)
	now := s.now()
	query := `SELECT COALESCE(SUM(f.first_reply_seconds),0),COUNT(f.first_reply_seconds)
FROM analytics_conversation_facts f
WHERE (` + where + `)
  AND f.is_archived=FALSE
  AND f.customer_message_count>0
  AND f.first_agent_reply_at>=$1
  AND f.first_agent_reply_at<$2
  AND f.first_reply_seconds IS NOT NULL`
	params := append([]any{now.Add(-24 * time.Hour), now}, args...)
	var sum, count int64
	err := s.DB.QueryRowContext(ctx, query, params...).Scan(&sum, &count)
	return sum, count, err
}

func (s *Service) operationsRaw(ctx context.Context, filter ResolvedFilter, from, to time.Time) (operationsRaw, error) {
	where, args := factsScope(filter, 3)
	query := `SELECT
COUNT(*) FILTER(WHERE opened_at<$2 AND (resolved_at IS NULL OR resolved_at>=$2)),
COUNT(*) FILTER(WHERE opened_at<$2 AND (resolved_at IS NULL OR resolved_at>=$2) AND workflow_status='waiting'),
COUNT(*) FILTER(WHERE opened_at<$2 AND (resolved_at IS NULL OR resolved_at>=$2) AND first_agent_reply_at IS NULL),
COUNT(*) FILTER(WHERE opened_at<$2 AND (resolved_at IS NULL OR resolved_at>=$2) AND is_incident),
COUNT(*) FILTER(WHERE opened_at<$2 AND (resolved_at IS NULL OR resolved_at>=$2) AND current_owner_agent_id IS NULL),
COUNT(*) FILTER(WHERE opened_at>=$1 AND opened_at<$2),
COUNT(*) FILTER(WHERE resolved_at>=$1 AND resolved_at<$2),
COUNT(first_reply_seconds) FILTER(WHERE opened_at>=$1 AND opened_at<$2),
COALESCE(SUM(first_reply_seconds) FILTER(WHERE opened_at>=$1 AND opened_at<$2),0),
COUNT(*) FILTER(WHERE opened_at>=$1 AND opened_at<$2 AND first_reply_sla_breached)
FROM analytics_conversation_facts f WHERE (` + where + `) AND f.is_archived=FALSE`
	params := append([]any{from, to}, args...)
	var value operationsRaw
	err := s.DB.QueryRowContext(ctx, query, params...).Scan(&value.open, &value.waiting, &value.unanswered, &value.incident, &value.unassigned, &value.created, &value.resolved, &value.answered, &value.firstReplySum, &value.breaches)
	return value, err
}

// OperationsTimeseries returns finalized daily snapshots and a live point for today.
func (s *Service) OperationsTimeseries(ctx context.Context, filter Filter) ([]OperationsTimePoint, Freshness, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return nil, Freshness{}, err
	}
	location := resolved.Location
	now := s.now()
	localNow := now.In(location)
	localToday := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location)
	fromLocal := resolved.From.In(location)
	fromDate := time.Date(fromLocal.Year(), fromLocal.Month(), fromLocal.Day(), 0, 0, 0, 0, location)

	rows, err := s.DB.QueryContext(ctx, `SELECT snapshot_date,conversations_created,conversations_resolved,conversations_active,conversations_waiting,conversations_incident,open_backlog
FROM analytics_operations_daily_snapshots
WHERE timezone=$1 AND snapshot_date>=$2::date AND snapshot_date<$3::date
ORDER BY snapshot_date LIMIT 400`, resolved.Timezone, fromDate.Format("2006-01-02"), localToday.Format("2006-01-02"))
	if err != nil {
		return nil, Freshness{}, err
	}
	defer rows.Close()
	out := make([]OperationsTimePoint, 0)
	for rows.Next() {
		var item OperationsTimePoint
		var date time.Time
		if err := rows.Scan(&date, &item.Created, &item.Resolved, &item.Active, &item.Waiting, &item.Incident, &item.OpenBacklog); err != nil {
			return nil, Freshness{}, err
		}
		item.Bucket = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, location).UTC()
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, Freshness{}, err
	}

	dayStart := localToday.UTC()
	archiveWhere, archiveScopeArgs := notificationScope(resolved, 4)
	archiveArgs := append([]any{fromDate.UTC(), now, resolved.Timezone}, archiveScopeArgs...)
	archiveRows, archiveErr := s.DB.QueryContext(ctx, `SELECT date_trunc('day',l.created_at AT TIME ZONE $3)::date,COUNT(DISTINCT l.channel_notification_id)
FROM acknowledgment_logs l JOIN channel_notifications n ON n.id=l.channel_notification_id
WHERE l.action='archived' AND l.created_at>=$1 AND l.created_at<$2 AND n.merged_into_notification_id IS NULL AND (`+archiveWhere+`)
GROUP BY 1`, archiveArgs...)
	if archiveErr != nil {
		return nil, Freshness{}, archiveErr
	}
	archiveCounts := map[string]int64{}
	for archiveRows.Next() {
		var date time.Time
		var count int64
		if scanErr := archiveRows.Scan(&date, &count); scanErr != nil {
			_ = archiveRows.Close()
			return nil, Freshness{}, scanErr
		}
		archiveCounts[date.Format("2006-01-02")] = count
	}
	if archiveErr = archiveRows.Close(); archiveErr != nil {
		return nil, Freshness{}, archiveErr
	}
	if archiveErr = archiveRows.Err(); archiveErr != nil {
		return nil, Freshness{}, archiveErr
	}
	for index := range out {
		out[index].Resolved = archiveCounts[out[index].Bucket.In(location).Format("2006-01-02")]
	}

	var live OperationsTimePoint
	live.Bucket = dayStart
	live.Resolved = archiveCounts[localToday.Format("2006-01-02")]
	createdWhere, createdScopeArgs := factsScope(resolved, 3)
	createdArgs := append([]any{dayStart, now}, createdScopeArgs...)
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM analytics_conversation_facts f WHERE f.opened_at>=$1 AND f.opened_at<$2 AND (`+createdWhere+`)`, createdArgs...).Scan(&live.Created); err != nil {
		return nil, Freshness{}, err
	}
	liveWhere, liveScopeArgs := notificationScope(resolved, 1)
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE n.is_incident=FALSE AND n.workflow_status='active'),COUNT(*) FILTER(WHERE n.is_incident=FALSE AND n.workflow_status='waiting'),COUNT(*) FILTER(WHERE n.is_incident=TRUE),COUNT(*) FROM channel_notifications n WHERE n.is_archived=FALSE AND n.closed_at IS NULL AND n.merged_into_notification_id IS NULL AND (`+liveWhere+`)`, liveScopeArgs...).Scan(&live.Active, &live.Waiting, &live.Incident, &live.OpenBacklog); err != nil {
		return nil, Freshness{}, err
	}
	out = append(out, live)
	if len(out) > MaxDataPoints {
		return nil, Freshness{}, errors.New("analytics query exceeds maximum data points")
	}
	fresh, freshErr := s.analyticsFreshness(ctx, resolved.Timezone)
	return out, fresh, freshErr
}

// Attention returns a bounded deterministic queue of operational risks.
func (s *Service) Attention(ctx context.Context, filter Filter, limit int) ([]AttentionItem, Freshness, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return nil, Freshness{}, err
	}
	if limit < 1 {
		limit = 10
	}
	if limit > 10 {
		limit = 10
	}
	where, scopeArgs := notificationScope(resolved, 2)
	query := `SELECT n.id,
CASE WHEN n.is_incident THEN 'incident' WHEN f.resolution_sla_breached THEN 'resolution_sla_breach' WHEN f.first_reply_sla_breached THEN 'first_reply_sla_breach' WHEN f.customer_message_count>0 AND f.first_agent_reply_at IS NULL THEN 'unanswered' WHEN n.workflow_status='waiting' THEN 'waiting' ELSE 'unassigned' END reason,
CASE WHEN n.is_incident THEN 1 WHEN f.resolution_sla_breached THEN 2 WHEN f.first_reply_sla_breached THEN 3 WHEN f.customer_message_count>0 AND f.first_agent_reply_at IS NULL THEN 4 WHEN n.workflow_status='waiting' THEN 5 ELSE 6 END priority,
COALESCE(n.posted_at,n.created_at),GREATEST(0,EXTRACT(EPOCH FROM ($1::timestamptz-COALESCE(n.posted_at,n.created_at)))::bigint),COALESCE(n.sender_username,''),COALESCE(n.team_name,''),COALESCE(n.channel_name,''),COALESCE(a.name,''),
CASE WHEN mc.public_url IS NULL OR n.mattermost_post_id IS NULL THEN '' ELSE RTRIM(mc.public_url,'/')||'/'||COALESCE(n.team_name,'')||'/pl/'||n.mattermost_post_id END
FROM channel_notifications n
LEFT JOIN analytics_conversation_facts f ON f.notification_id=n.id
LEFT JOIN agents a ON a.id=n.assigned_to_agent_id
LEFT JOIN LATERAL (SELECT COALESCE(NULLIF(public_url,''),server_url) public_url FROM mattermost_configs WHERE is_active ORDER BY updated_at DESC,id DESC LIMIT 1) mc ON TRUE
WHERE (` + where + `) AND n.is_archived=FALSE AND n.closed_at IS NULL AND COALESCE(n.posted_at,n.created_at)<$1
  AND (n.is_incident OR f.resolution_sla_breached OR f.first_reply_sla_breached OR (f.customer_message_count>0 AND f.first_agent_reply_at IS NULL) OR n.workflow_status='waiting' OR n.assigned_to_agent_id IS NULL)
ORDER BY priority,COALESCE(n.posted_at,n.created_at) DESC,n.id DESC LIMIT $` + fmt.Sprint(2+len(scopeArgs))
	args := append([]any{s.now()}, scopeArgs...)
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, Freshness{}, err
	}
	defer rows.Close()
	out := make([]AttentionItem, 0, limit)
	for rows.Next() {
		var item AttentionItem
		if err := rows.Scan(&item.NotificationID, &item.Reason, &item.Priority, &item.OpenedAt, &item.AgeSeconds, &item.Sender, &item.Team, &item.Channel, &item.Assignee, &item.ThreadURL); err != nil {
			return nil, Freshness{}, err
		}
		out = append(out, item)
	}
	fresh, freshErr := s.analyticsFreshness(ctx, resolved.Timezone)
	return out, fresh, firstError(rows.Err(), freshErr)
}

// Breakdown groups current risk and period performance by agent, team, or channel.
func (s *Service) Breakdown(ctx context.Context, filter Filter, dimension Scope, minimumSamples, limit, offset int) ([]OperationsBreakdown, Freshness, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return nil, Freshness{}, err
	}
	if dimension != ScopeAgent && dimension != ScopeTeam && dimension != ScopeChannel {
		return nil, Freshness{}, errors.New("breakdown dimension must be agent, team, or channel")
	}
	if minimumSamples < 1 {
		minimumSamples = 1
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	liveID, liveName, liveJoins := breakdownLiveExpressions(dimension)
	historyID, historyName, historyJoins := breakdownExpressions(dimension)
	liveWhere, scopeArgs := notificationScope(resolved, 3)
	historyWhere, _ := factsScope(resolved, 3)
	minimumPlaceholder := 3 + len(scopeArgs)
	query := `WITH live AS (
	SELECT ` + liveID + ` dimension_id,` + liveName + ` name,
	COUNT(*) FILTER(WHERE n.workflow_status='active' AND n.is_incident=FALSE) open,
	COUNT(*) FILTER(WHERE n.workflow_status='waiting' AND n.is_incident=FALSE) waiting,
	COUNT(*) FILTER(WHERE f.first_agent_reply_at IS NULL AND f.customer_message_count>0) unanswered,
	COUNT(*) FILTER(WHERE n.is_incident=TRUE) incident,
	COUNT(*) FILTER(WHERE n.assigned_to_agent_id IS NULL) unassigned
	FROM channel_notifications n LEFT JOIN analytics_conversation_facts f ON f.notification_id=n.id ` + liveJoins + `
	WHERE (` + liveWhere + `) AND n.is_archived=FALSE AND n.closed_at IS NULL AND n.merged_into_notification_id IS NULL
	GROUP BY ` + liveID + `,` + liveName + `
), historical AS (
	SELECT ` + historyID + ` dimension_id,` + historyName + ` name,
	COUNT(*) FILTER(WHERE f.resolved_at>=$1 AND f.resolved_at<$2) resolved,
	COUNT(f.first_reply_seconds) FILTER(WHERE f.opened_at>=$1 AND f.opened_at<$2) answered,
	COALESCE(SUM(f.first_reply_seconds) FILTER(WHERE f.opened_at>=$1 AND f.opened_at<$2),0) reply_sum,
	COUNT(*) FILTER(WHERE f.opened_at>=$1 AND f.opened_at<$2 AND f.first_reply_sla_breached) breaches,
	COUNT(*) FILTER(WHERE f.opened_at>=$1 AND f.opened_at<$2) sample_count
	FROM analytics_conversation_facts f ` + historyJoins + ` WHERE ` + historyWhere + `
	GROUP BY ` + historyID + `,` + historyName + `
)
SELECT COALESCE(l.dimension_id,h.dimension_id),COALESCE(l.name,h.name),COALESCE(l.open,0),COALESCE(l.waiting,0),COALESCE(l.unanswered,0),COALESCE(l.incident,0),COALESCE(l.unassigned,0),COALESCE(h.resolved,0),COALESCE(h.answered,0),COALESCE(h.reply_sum,0),COALESCE(h.breaches,0),COALESCE(h.sample_count,0)
FROM live l FULL OUTER JOIN historical h ON h.dimension_id=l.dimension_id
WHERE l.dimension_id IS NOT NULL OR COALESCE(h.sample_count,0)>=$` + fmt.Sprint(minimumPlaceholder) + `
ORDER BY COALESCE(l.open,0) DESC,COALESCE(l.name,h.name)
LIMIT $` + fmt.Sprint(minimumPlaceholder+1) + ` OFFSET $` + fmt.Sprint(minimumPlaceholder+2)
	args := append([]any{resolved.From, resolved.To}, scopeArgs...)
	args = append(args, minimumSamples, limit, offset)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, Freshness{}, err
	}
	defer rows.Close()
	var out []OperationsBreakdown
	for rows.Next() {
		var item OperationsBreakdown
		var answered, replySum int64
		if err := rows.Scan(&item.DimensionID, &item.Name, &item.Open, &item.Waiting, &item.Unanswered, &item.Incident, &item.Unassigned, &item.Resolved, &answered, &replySum, &item.FirstReplySLABreaches, &item.SampleCount); err != nil {
			return nil, Freshness{}, err
		}
		item.FirstReplyAverageSeconds = ratio(replySum, answered)
		item.FirstReplySLACompliance = percent(answered-item.FirstReplySLABreaches, answered)
		out = append(out, item)
	}
	fresh, freshErr := s.analyticsFreshness(ctx, resolved.Timezone)
	return out, fresh, firstError(rows.Err(), freshErr)
}

// CSATSummary returns aggregate ratings only and never exposes comments or identities.
func (s *Service) CSATSummary(ctx context.Context, filter Filter) (CSATSummary, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return CSATSummary{}, err
	}
	where, args := csatScope(resolved, 3)
	var configured bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM csat_surveys)`).Scan(&configured); err != nil {
		return CSATSummary{}, err
	}
	out := CSATSummary{Configured: configured, Distribution: map[int]int64{1: 0, 2: 0, 3: 0, 4: 0, 5: 0}}
	if !configured {
		out.Freshness, err = s.analyticsFreshness(ctx, resolved.Timezone)
		return out, err
	}
	// Coverage compares responses with surveys issued inside the same selected period.
	query := `SELECT COUNT(DISTINCT s.id),COUNT(r.id),COALESCE(SUM(r.score),0),COUNT(r.id) FILTER(WHERE r.score<=2),
COUNT(r.id) FILTER(WHERE r.score=1),COUNT(r.id) FILTER(WHERE r.score=2),COUNT(r.id) FILTER(WHERE r.score=3),COUNT(r.id) FILTER(WHERE r.score=4),COUNT(r.id) FILTER(WHERE r.score=5)
FROM csat_surveys s LEFT JOIN csat_responses r ON r.survey_id=s.id AND r.submitted_at>=$1 AND r.submitted_at<$2
WHERE s.issued_at>=$1 AND s.issued_at<$2 AND ` + where
	var sum int64
	var buckets [5]int64
	params := append([]any{resolved.From, resolved.To}, args...)
	if err := s.DB.QueryRowContext(ctx, query, params...).Scan(&out.Eligible, &out.Responses, &sum, &out.LowScoreCount, &buckets[0], &buckets[1], &buckets[2], &buckets[3], &buckets[4]); err != nil {
		return out, err
	}
	out.Average = ratio(sum, out.Responses)
	out.CoveragePercent = percent(out.Responses, out.Eligible)
	for index, count := range buckets {
		out.Distribution[index+1] = count
	}
	trendQuery := `SELECT date_trunc('day',r.submitted_at),COUNT(*),AVG(r.score)::float8 FROM csat_responses r JOIN csat_surveys s ON s.id=r.survey_id WHERE r.submitted_at>=$1 AND r.submitted_at<$2 AND ` + where + ` GROUP BY 1 ORDER BY 1 LIMIT 400`
	rows, queryErr := s.DB.QueryContext(ctx, trendQuery, params...)
	if queryErr != nil {
		return out, queryErr
	}
	defer rows.Close()
	for rows.Next() {
		var item CSATTrendPoint
		var average sql.NullFloat64
		if err := rows.Scan(&item.Bucket, &item.Responses, &average); err != nil {
			return out, err
		}
		if average.Valid {
			item.Average = &average.Float64
		}
		out.Trend = append(out.Trend, item)
	}
	out.Freshness, err = s.analyticsFreshness(ctx, resolved.Timezone)
	return out, firstError(rows.Err(), err)
}

func notificationScope(filter ResolvedFilter, firstPlaceholder int) (string, []any) {
	switch filter.Scope {
	case ScopeAgent:
		return fmt.Sprintf("n.assigned_to_agent_id=$%d", firstPlaceholder), []any{filter.ScopeID}
	case ScopeTeam:
		return fmt.Sprintf("n.mattermost_team_id=$%d", firstPlaceholder), []any{filter.ScopeID}
	case ScopeChannel:
		return fmt.Sprintf("n.mattermost_channel_id=$%d", firstPlaceholder), []any{filter.ScopeID}
	case ScopeUser:
		return fmt.Sprintf("n.mattermost_user_id=$%d", firstPlaceholder), []any{filter.ScopeID}
	default:
		return "TRUE", nil
	}
}

func factsScope(filter ResolvedFilter, firstPlaceholder int) (string, []any) {
	switch filter.Scope {
	case ScopeAgent:
		return `(f.current_owner_agent_id=$` + fmt.Sprint(firstPlaceholder) + ` OR f.first_reply_agent_id=$` + fmt.Sprint(firstPlaceholder) + ` OR f.resolver_agent_id=$` + fmt.Sprint(firstPlaceholder) + `)`, []any{filter.ScopeID}
	case ScopeTeam:
		return `f.team_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	case ScopeChannel:
		return `f.channel_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	case ScopeUser:
		return `f.customer_user_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	default:
		return `TRUE`, nil
	}
}

func csatScope(filter ResolvedFilter, firstPlaceholder int) (string, []any) {
	switch filter.Scope {
	case ScopeAgent:
		return `s.resolver_agent_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	case ScopeTeam:
		return `s.team_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	case ScopeChannel:
		return `s.channel_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	case ScopeUser:
		return `s.customer_user_id=$` + fmt.Sprint(firstPlaceholder), []any{filter.ScopeID}
	default:
		return `TRUE`, nil
	}
}

func breakdownLiveExpressions(scope Scope) (string, string, string) {
	switch scope {
	case ScopeAgent:
		return `COALESCE(n.assigned_to_agent_id,0)::text`, `COALESCE(a.name,'Unassigned')`, `LEFT JOIN agents a ON a.id=n.assigned_to_agent_id`
	case ScopeTeam:
		return `COALESCE(n.mattermost_team_id,'')`, `COALESCE(NULLIF(t.display_name,''),NULLIF(n.team_name,''),n.mattermost_team_id,'Unknown team')`, `LEFT JOIN mattermost_teams t ON t.mattermost_team_id=n.mattermost_team_id`
	default:
		return `COALESCE(n.mattermost_channel_id,'')`, `COALESCE(NULLIF(c.display_name,''),NULLIF(n.channel_name,''),n.mattermost_channel_id,'Unknown channel')`, `LEFT JOIN mattermost_channels c ON c.mattermost_channel_id=n.mattermost_channel_id`
	}
}

func breakdownExpressions(scope Scope) (string, string, string) {
	switch scope {
	case ScopeAgent:
		return `COALESCE(f.current_owner_agent_id,f.first_reply_agent_id,f.resolver_agent_id,0)::text`, `COALESCE(a.name,'Unassigned')`, `LEFT JOIN agents a ON a.id=COALESCE(f.current_owner_agent_id,f.first_reply_agent_id,f.resolver_agent_id)`
	case ScopeTeam:
		return `COALESCE(f.team_id,'')`, `COALESCE(NULLIF(t.display_name,''),NULLIF(f.team_name,''),f.team_id,'Unknown team')`, `LEFT JOIN mattermost_teams t ON t.mattermost_team_id=f.team_id`
	default:
		return `COALESCE(f.channel_id,'')`, `COALESCE(NULLIF(c.display_name,''),NULLIF(f.channel_name,''),f.channel_id,'Unknown channel')`, `LEFT JOIN mattermost_channels c ON c.mattermost_channel_id=f.channel_id`
	}
}

func (s *Service) analyticsFreshness(ctx context.Context, timezone string) (Freshness, error) {
	var through, generated sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT data_through,last_succeeded_at FROM analytics_refresh_state WHERE singleton=TRUE`).Scan(&through, &generated)
	fresh := Freshness{Timezone: timezone, Status: "stale"}
	if through.Valid {
		fresh.DataThrough = through.Time
	}
	if generated.Valid {
		fresh.GeneratedAt = generated.Time
	}
	age := s.now().Sub(fresh.DataThrough)
	if fresh.DataThrough.IsZero() || age > 24*time.Hour {
		fresh.Status = "stale"
	} else if age > 2*time.Hour {
		fresh.Status = "delayed"
	} else {
		fresh.Status = "fresh"
	}
	return fresh, err
}

func analyticsBucket(duration time.Duration) string {
	if duration <= 45*24*time.Hour {
		return "1 day"
	}
	if duration <= 18*30*24*time.Hour {
		return "7 days"
	}
	return "30 days"
}

func compareMetric(current int64, previous *int64, lower bool) Comparison {
	return compareFloat(float64(current), intPointerFloat(previous), lower)
}
func compareFloat(current float64, previous *float64, lower bool) Comparison {
	out := Comparison{Current: current, Previous: previous, LowerIsBetter: lower, Available: true}
	if previous != nil && *previous != 0 {
		delta := (current - *previous) * 100 / math.Abs(*previous)
		out.DeltaPercent = &delta
	}
	return out
}

func compareSampleMetric(sum, count int64, previous *operationsRaw, pick func(operationsRaw) (int64, int64), lower bool, reason string) Comparison {
	if count == 0 {
		return Comparison{LowerIsBetter: lower, Available: false, Reason: reason}
	}
	var prior *float64
	if previous != nil {
		previousSum, previousCount := pick(*previous)
		if previousCount > 0 {
			value := metricAverage(previousSum, previousCount)
			prior = &value
		}
	}
	out := compareFloat(metricAverage(sum, count), prior, lower)
	out.SampleCount = count
	return out
}

func compareSamplePercent(part, total int64, previous *operationsRaw, pick func(operationsRaw) (int64, int64), lower bool, reason string) Comparison {
	if total == 0 {
		return Comparison{LowerIsBetter: lower, Available: false, Reason: reason}
	}
	var prior *float64
	if previous != nil {
		previousPart, previousTotal := pick(*previous)
		if previousTotal > 0 {
			value := metricPercent(previousPart, previousTotal)
			prior = &value
		}
	}
	out := compareFloat(metricPercent(part, total), prior, lower)
	out.SampleCount = total
	return out
}
func previousValue(value *operationsRaw, pick func(operationsRaw) int64) *int64 {
	if value == nil {
		return nil
	}
	v := pick(*value)
	return &v
}
func previousFloat(value *operationsRaw, pick func(operationsRaw) float64) *float64 {
	if value == nil {
		return nil
	}
	v := pick(*value)
	return &v
}
func intPointerFloat(value *int64) *float64 {
	if value == nil {
		return nil
	}
	v := float64(*value)
	return &v
}
func metricPercent(part, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}
func metricAverage(sum, count int64) float64 {
	if count == 0 {
		return 0
	}
	return float64(sum) / float64(count)
}
func metricCompliance(answered, breached int64) float64 {
	if answered == 0 {
		return 0
	}
	return float64(answered-breached) * 100 / float64(answered)
}
func firstError(values ...error) error {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func normalizeDimension(value string) string { return strings.TrimSpace(value) }
