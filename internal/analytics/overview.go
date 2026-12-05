package analytics

import (
	"context"
	"database/sql"
)

func (s *Service) Overview(ctx context.Context, filter Filter) (Overview, error) {
	resolved, err := filter.Resolve(s.now())
	if err != nil {
		return Overview{}, err
	}
	result := Overview{Filter: resolved.Filter}
	where, args := dailyWhere(resolved)
	query := `SELECT COALESCE(SUM(conversations_created),0),COALESCE(SUM(conversations_open),0),COALESCE(SUM(conversations_resolved),0),COALESCE(SUM(conversations_archived),0),COALESCE(SUM(conversations_waiting),0),COALESCE(SUM(conversations_incident),0),COALESCE(SUM(conversations_unanswered),0),MAX(source_watermark),MAX(generated_at) FROM analytics_daily_metrics` + where
	var through, generated sql.NullTime
	if err := s.DB.QueryRowContext(ctx, query, args...).Scan(&result.Conversations.Created, &result.Conversations.Open, &result.Conversations.Resolved, &result.Conversations.Archived, &result.Conversations.Waiting, &result.Conversations.Incident, &result.Conversations.Unanswered, &through, &generated); err != nil {
		return result, err
	}
	result.Freshness = freshness(through, generated)
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE status='active'),COUNT(*) FILTER(WHERE status<>'active') FROM agents`).Scan(&result.Agents.Active, &result.Agents.Inactive); err != nil {
		return result, err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE is_active AND sync_status='active'),COUNT(*) FILTER(WHERE NOT is_active),COUNT(*) FILTER(WHERE sync_status='archived'),COUNT(*) FILTER(WHERE sync_status='stale') FROM mattermost_teams`).Scan(&result.Teams.Active, &result.Teams.Inactive, &result.Teams.Archived, &result.Teams.Stale); err != nil {
		return result, err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE is_active AND sync_status='active'),COUNT(*) FILTER(WHERE NOT is_active),COUNT(*) FILTER(WHERE sync_status='archived'),COUNT(*) FILTER(WHERE sync_status='stale') FROM mattermost_channels`).Scan(&result.Channels.Active, &result.Channels.Inactive, &result.Channels.Archived, &result.Channels.Stale); err != nil {
		return result, err
	}
	result.AgentsByTag, err = s.namedCounts(ctx, `SELECT t.id::text,t.name,COUNT(DISTINCT at.agent_id) FROM tags t LEFT JOIN agent_tag at ON at.tag_id=t.id GROUP BY t.id,t.name ORDER BY COUNT(DISTINCT at.agent_id) DESC,t.name`)
	if err != nil {
		return result, err
	}
	result.AccessLevels = append([]NamedCount(nil), result.AgentsByTag...)
	return result, nil
}
