package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Service) Rankings(ctx context.Context, filter Filter, minimumSamples int) ([]Ranking, error) {
	resolved, err := resolveGroupedFilter(filter, s.now())
	if err != nil {
		return nil, err
	}
	if resolved.Scope == ScopeTotal {
		return nil, errors.New("rankings require an agent, team, channel, or user scope")
	}
	if minimumSamples < 1 {
		minimumSamples = DefaultMinimumSamples
	}
	where, args := dailyWhere(resolved)
	args = append(args, minimumSamples, resolved.PageSize, (resolved.Page-1)*resolved.PageSize)
	minimumArg := fmt.Sprint(len(args) - 2)
	nameExpression := rankingNameExpression(resolved.Scope)
	rows, err := s.DB.QueryContext(ctx, `SELECT dimension_id,`+nameExpression+`,COALESCE(SUM(first_reply_count),0),COALESCE(SUM(conversations_archived),0),COALESCE(SUM(first_reply_seconds_sum),0),COALESCE(SUM(resolution_count),0),COALESCE(SUM(resolution_seconds_sum),0),COALESCE(SUM(csat_eligible),0),COALESCE(SUM(csat_responses),0),COALESCE(SUM(csat_score_sum),0) FROM analytics_daily_metrics`+where+` GROUP BY dimension_id HAVING SUM(first_reply_count)>=$`+minimumArg+` OR SUM(resolution_count)>=$`+minimumArg+` OR SUM(conversations_archived)>0 ORDER BY SUM(conversations_archived) DESC,dimension_id LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ranking
	for rows.Next() {
		var item Ranking
		var firstSum, resolutionCount, resolutionSum, eligible, responses, scoreSum int64
		if err := rows.Scan(&item.DimensionID, &item.Name, &item.SampleCount, &item.ResolvedThreads, &firstSum, &resolutionCount, &resolutionSum, &eligible, &responses, &scoreSum); err != nil {
			return nil, err
		}
		item.FirstReplyAverageSeconds = ratio(firstSum, item.SampleCount)
		item.ResolutionAverageSeconds = ratio(resolutionSum, resolutionCount)
		item.CSATScoreAverage = ratio(scoreSum, responses)
		item.CSATCoveragePercent = percent(responses, eligible)
		out = append(out, item)
	}
	return out, rows.Err()
}

func rankingNameExpression(scope Scope) string {
	switch scope {
	case ScopeAgent:
		return `CASE WHEN dimension_id='' THEN 'Not assigned' ELSE COALESCE((SELECT name FROM agents WHERE id::text=analytics_daily_metrics.dimension_id),dimension_id) END`
	case ScopeTeam:
		return `CASE WHEN dimension_id='' THEN 'Not assigned' ELSE COALESCE((SELECT display_name FROM mattermost_teams WHERE mattermost_team_id=analytics_daily_metrics.dimension_id),dimension_id) END`
	case ScopeChannel:
		return `CASE WHEN dimension_id='' THEN 'Not assigned' ELSE COALESCE((SELECT display_name FROM mattermost_channels WHERE mattermost_channel_id=analytics_daily_metrics.dimension_id),dimension_id) END`
	case ScopeUser:
		return `CASE WHEN dimension_id='' THEN 'Not assigned' ELSE COALESCE((SELECT COALESCE(NULLIF(name,''),email) FROM customers WHERE mattermost_user_id=analytics_daily_metrics.dimension_id LIMIT 1),dimension_id) END`
	default:
		return `COALESCE(NULLIF(dimension_id,''),'Not assigned')`
	}
}

func (s *Service) Status(ctx context.Context, filter Filter) ([]StatusRow, error) {
	resolved, err := resolveGroupedFilter(filter, s.now())
	if err != nil {
		return nil, err
	}
	where, args := dailyWhere(resolved)
	nameExpression := rankingNameExpression(resolved.Scope)
	rows, err := s.DB.QueryContext(ctx, `SELECT dimension_id,`+nameExpression+`,COALESCE(SUM(conversations_created),0),COALESCE(SUM(conversations_resolved),0),COALESCE(SUM(conversations_waiting),0),COALESCE(SUM(conversations_incident),0),COALESCE(SUM(conversations_archived),0),COALESCE(SUM(conversations_unanswered),0),COALESCE(SUM(first_reply_sla_errors+resolution_sla_errors),0) FROM analytics_daily_metrics`+where+` GROUP BY dimension_id ORDER BY SUM(conversations_created) DESC LIMIT $`+fmt.Sprint(len(args)+1)+` OFFSET $`+fmt.Sprint(len(args)+2), append(args, resolved.PageSize, (resolved.Page-1)*resolved.PageSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []StatusRow
	for rows.Next() {
		var item StatusRow
		if err := rows.Scan(&item.DimensionID, &item.Name, &item.Conversations, &item.Resolved, &item.Waiting, &item.Incident, &item.Archived, &item.Unanswered, &item.SLAErrors); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) UserInsights(ctx context.Context, filter Filter) ([]UserInsight, error) {
	resolved, err := resolveGroupedFilter(filter, s.now())
	if err != nil {
		return nil, err
	}
	if resolved.Scope == ScopeTotal || resolved.Scope == ScopeAgent {
		return nil, errors.New("user insights scope must be user, channel, or team")
	}
	where, args := dailyWhere(resolved)
	rows, err := s.DB.QueryContext(ctx, `SELECT dimension_id,dimension_id,COALESCE(SUM(conversations_created),0),COALESCE(SUM(csat_eligible),0),COALESCE(SUM(csat_responses),0),COALESCE(SUM(csat_score_sum),0),MIN(csat_score_min),MAX(csat_score_max),COALESCE(SUM(csat_score_errors),0),MAX(generated_at) FROM analytics_daily_metrics`+where+` GROUP BY dimension_id ORDER BY SUM(csat_responses) DESC LIMIT $`+fmt.Sprint(len(args)+1)+` OFFSET $`+fmt.Sprint(len(args)+2), append(args, resolved.PageSize, (resolved.Page-1)*resolved.PageSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []UserInsight
	for rows.Next() {
		var item UserInsight
		var scoreSum int64
		var low, high sql.NullInt64
		var last sql.NullTime
		if err := rows.Scan(&item.DimensionID, &item.Name, &item.Conversations, &item.Eligible, &item.Rated, &scoreSum, &low, &high, &item.ScoreErrors, &last); err != nil {
			return nil, err
		}
		item.CSATAverage = ratio(scoreSum, item.Rated)
		item.CoveragePercent = percent(item.Rated, item.Eligible)
		item.CoverageErrors = max64(item.Eligible-item.Rated, 0)
		if low.Valid {
			v := int16(low.Int64)
			item.LowestScore = &v
		}
		if high.Valid {
			v := int16(high.Int64)
			item.HighestScore = &v
		}
		if last.Valid {
			v := last.Time
			item.LastRatingAt = &v
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
