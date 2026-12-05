package analytics

import (
	"context"
	"errors"
	"strings"
)

func (s *Service) Options(ctx context.Context, scope Scope, search string, limit int) ([]NamedCount, error) {
	if limit < 1 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	search = "%" + strings.TrimSpace(search) + "%"
	queries := map[Scope]string{ScopeAgent: `SELECT id::text,name,0::bigint FROM agents WHERE name ILIKE $1 ORDER BY name LIMIT $2`, ScopeTeam: `SELECT mattermost_team_id,display_name,0::bigint FROM mattermost_teams WHERE display_name ILIKE $1 ORDER BY display_name LIMIT $2`, ScopeChannel: `SELECT mattermost_channel_id,display_name,0::bigint FROM mattermost_channels WHERE display_name ILIKE $1 ORDER BY display_name LIMIT $2`, ScopeUser: `SELECT mattermost_user_id,COALESCE(NULLIF(name,''),email),0::bigint FROM customers WHERE mattermost_user_id IS NOT NULL AND (name ILIKE $1 OR email ILIKE $1) ORDER BY name LIMIT $2`}
	query, ok := queries[scope]
	if !ok {
		return nil, errors.New("options scope must be agent, team, channel, or user")
	}
	return s.namedCountsArgs(ctx, query, search, limit)
}
