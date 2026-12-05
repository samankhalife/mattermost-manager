package surveys

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Page struct{ Page, PerPage int }
type ResponseFilter struct {
	CampaignID int64
	SurveyType SurveyType
	ResolverID int64
	TeamID     int64
	ChannelID  int64
	Score      int
	Search     string
	From       *time.Time
	To         *time.Time
}
type ResponseFilterOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type ResponseFilterOptions struct {
	Resolvers []ResponseFilterOption `json:"resolvers"`
	Teams     []ResponseFilterOption `json:"teams"`
	Channels  []ResponseFilterOption `json:"channels"`
}
type PageResult[T any] struct {
	Data       []T   `json:"data"`
	Total      int64 `json:"total"`
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	TotalPages int   `json:"total_pages"`
	HasMore    bool  `json:"has_more"`
}
type Delivery struct {
	CampaignID                                                                int64      `json:"campaign_id"`
	ChannelID, TeamID, ChannelName, TeamName, Status, RemotePostID, LastError string     `json:"mattermost_channel_id,omitempty"`
	Attempts                                                                  int        `json:"attempts"`
	SentAt                                                                    *time.Time `json:"sent_at,omitempty"`
}
type AuditEvent struct {
	ID                 int64          `json:"id"`
	ActorID            *int64         `json:"actor_agent_id,omitempty"`
	Action, EntityType string         `json:"action"`
	EntityID           *int64         `json:"entity_id,omitempty"`
	Before, After      map[string]any `json:"before,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
}
type Schedule struct {
	ID                   int64          `json:"id"`
	Name                 string         `json:"name"`
	TemplateID           int64          `json:"template_id"`
	TargetMode           string         `json:"target_mode"`
	TargetRules          map[string]any `json:"target_rules"`
	DayOfMonth           int            `json:"day_of_month"`
	LocalTime, Timezone  string         `json:"local_time"`
	Active               bool           `json:"is_active"`
	NextRunAt, LastRunAt *time.Time     `json:"next_run_at,omitempty"`
	CreatedAt, UpdatedAt time.Time      `json:"created_at"`
}
type OptOut struct {
	UserID, SurveyType, Reason string
	CreatedAt                  time.Time
}

func normalizePage(page Page) Page {
	if page.Page < 1 {
		page.Page = 1
	}
	if page.PerPage < 1 {
		page.PerPage = 25
	}
	if page.PerPage > 200 {
		page.PerPage = 200
	}
	return page
}
func pagedResult[T any](data []T, total int64, page Page) PageResult[T] {
	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(page.PerPage) - 1) / int64(page.PerPage))
	}
	return PageResult[T]{
		Data:       data,
		Total:      total,
		Page:       page.Page,
		PerPage:    page.PerPage,
		TotalPages: totalPages,
		HasMore:    page.Page < totalPages,
	}
}
func (s *Service) ListTemplates(ctx context.Context, search string, page Page) (PageResult[Template], error) {
	page = normalizePage(page)
	like := "%" + strings.TrimSpace(search) + "%"
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM survey_templates WHERE $1='' OR name ILIKE $2 OR slug ILIKE $2`, strings.TrimSpace(search), like).Scan(&total); err != nil {
		return PageResult[Template]{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM survey_templates WHERE $1='' OR name ILIKE $2 OR slug ILIKE $2 ORDER BY updated_at DESC,id DESC LIMIT $3 OFFSET $4`, strings.TrimSpace(search), like, page.PerPage, (page.Page-1)*page.PerPage)
	if err != nil {
		return PageResult[Template]{}, err
	}
	defer rows.Close()
	out := PageResult[Template]{Total: total, Data: []Template{}}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return out, err
		}
		item, e := s.Template(ctx, id)
		if e != nil {
			return out, e
		}
		out.Data = append(out.Data, item)
	}
	return out, rows.Err()
}
func (s *Service) TemplateOptions(ctx context.Context, surveyType SurveyType) ([]TemplateOption, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.name,v.id FROM survey_templates t JOIN survey_template_versions v ON v.template_id=t.id AND v.version=t.current_version WHERE t.survey_type=$1 AND t.is_active=TRUE ORDER BY t.name,t.id`, surveyType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	options := []TemplateOption{}
	for rows.Next() {
		var option TemplateOption
		if err = rows.Scan(&option.Label, &option.Value); err != nil {
			return nil, err
		}
		options = append(options, option)
	}
	return options, rows.Err()
}

func (s *Service) ListCampaigns(ctx context.Context, search, status string, page Page) (PageResult[Campaign], error) {
	page = normalizePage(page)
	like := "%" + strings.TrimSpace(search) + "%"
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM survey_campaigns WHERE ($1='' OR name ILIKE $2) AND ($3='' OR status=$3)`, strings.TrimSpace(search), like, status).Scan(&total); err != nil {
		return PageResult[Campaign]{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM survey_campaigns WHERE ($1='' OR name ILIKE $2) AND ($3='' OR status=$3) ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, strings.TrimSpace(search), like, status, page.PerPage, (page.Page-1)*page.PerPage)
	if err != nil {
		return PageResult[Campaign]{}, err
	}
	defer rows.Close()
	out := PageResult[Campaign]{Total: total, Data: []Campaign{}}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return out, err
		}
		item, e := s.Campaign(ctx, id)
		if e != nil {
			return out, e
		}
		out.Data = append(out.Data, item)
	}
	return out, rows.Err()
}
func (s *Service) PreviewAudience(ctx context.Context, mode string, rules map[string]any, limit int) (AudiencePreview, error) {
	if limit < 1 || limit > 10000 {
		limit = 1000
	}
	ids := stringSlice(rules["channel_ids"])
	teams := stringSlice(rules["team_ids"])
	query := `SELECT c.mattermost_channel_id,t.mattermost_team_id,c.name,t.display_name,COALESCE(c.members,'[]'::jsonb) FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND COALESCE(c.sync_status,'active') NOT IN ('archived','stale') AND t.is_active=TRUE AND COALESCE(t.sync_status,'active') NOT IN ('archived','stale','missing','inaccessible')`
	args := []any{}
	switch mode {
	case "selected_channels":
		if len(ids) == 0 {
			return AudiencePreview{}, errors.New("select at least one channel")
		}
		query += ` AND c.mattermost_channel_id = ANY($1)`
		args = append(args, ids)
	case "selected_teams":
		if len(teams) == 0 {
			return AudiencePreview{}, errors.New("select at least one team")
		}
		query += ` AND t.mattermost_team_id = ANY($1)`
		args = append(args, teams)
	case "all_active_channels":
	default:
		return AudiencePreview{}, errors.New("invalid target mode")
	}
	query += fmt.Sprintf(" ORDER BY t.id,c.id LIMIT $%d", len(args)+1)
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return AudiencePreview{}, err
	}
	defer rows.Close()
	result := AudiencePreview{Targets: []AudienceTarget{}, Members: []AudienceMember{}}
	seen := map[string]struct{}{}
	for rows.Next() {
		var target AudienceTarget
		var raw []byte
		if err = rows.Scan(&target.ChannelID, &target.TeamID, &target.ChannelName, &target.TeamName, &raw); err != nil {
			return result, err
		}
		result.Targets = append(result.Targets, target)
		var members []any
		_ = json.Unmarshal(raw, &members)
		for _, v := range members {
			var uid string
			switch x := v.(type) {
			case string:
				uid = x
			case map[string]any:
				uid = fmt.Sprint(x["user_id"])
			}
			if uid == "" {
				continue
			}
			key := uid + ":" + target.ChannelID
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			result.Members = append(result.Members, AudienceMember{UserID: uid, ChannelID: target.ChannelID, TeamID: target.TeamID, Eligible: true})
		}
	}
	result.EligibleChannels = len(result.Targets)
	distinct := map[string]struct{}{}
	for _, m := range result.Members {
		distinct[m.UserID] = struct{}{}
	}
	result.EligibleUsers = len(distinct)
	if result.EligibleChannels > 0 && result.EligibleUsers == 0 {
		result.ExcludedUsers = 0
	}
	return result, rows.Err()
}
func stringSlice(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			return s
		}
		return nil
	}
	out := []string{}
	for _, x := range raw {
		if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
func (s *Service) Deliveries(ctx context.Context, id int64, page Page) (PageResult[Delivery], error) {
	page = normalizePage(page)
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM survey_campaign_targets WHERE campaign_id=$1`, id).Scan(&total); err != nil {
		return PageResult[Delivery]{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT campaign_id,mattermost_channel_id,COALESCE(mattermost_team_id,''),COALESCE(channel_name,''),COALESCE(team_name,''),status,COALESCE(remote_post_id,''),attempts,COALESCE(last_error,''),sent_at FROM survey_campaign_targets WHERE campaign_id=$1 ORDER BY mattermost_channel_id LIMIT $2 OFFSET $3`, id, page.PerPage, (page.Page-1)*page.PerPage)
	if err != nil {
		return PageResult[Delivery]{}, err
	}
	defer rows.Close()
	out := PageResult[Delivery]{Total: total, Data: []Delivery{}}
	for rows.Next() {
		var x Delivery
		var sent sql.NullTime
		if err = rows.Scan(&x.CampaignID, &x.ChannelID, &x.TeamID, &x.ChannelName, &x.TeamName, &x.Status, &x.RemotePostID, &x.Attempts, &x.LastError, &sent); err != nil {
			return out, err
		}
		if sent.Valid {
			x.SentAt = &sent.Time
		}
		out.Data = append(out.Data, x)
	}
	return out, rows.Err()
}

const surveyResponseFrom = ` FROM survey_responses r JOIN surveys s ON s.id=r.survey_id LEFT JOIN survey_campaigns c ON c.id=s.campaign_id LEFT JOIN channel_notifications n ON n.id=s.notification_id LEFT JOIN customers cu ON cu.mattermost_user_id=r.mattermost_user_id LEFT JOIN mattermost_teams t ON t.mattermost_team_id=s.mattermost_team_id LEFT JOIN mattermost_channels ch ON ch.mattermost_channel_id=s.mattermost_channel_id LEFT JOIN agents a ON a.id=s.resolver_agent_id`

const surveyResponseSelect = `SELECT r.id,r.survey_id,s.survey_type,COALESCE(c.name,''),COALESCE('Conversation #'||s.notification_id::text,''),r.mattermost_user_id,COALESCE(cu.name,n.sender_name,n.sender_username,r.mattermost_user_id),COALESCE(t.display_name,t.name,n.team_name,''),COALESCE(ch.display_name,ch.name,n.channel_name,''),COALESCE(a.name,''),r.current_score,r.revision_count,r.first_submitted_at,r.last_submitted_at`

func responseWhere(filter ResponseFilter) (string, []any) {
	filters := []string{}
	args := []any{}
	if filter.CampaignID > 0 {
		args = append(args, filter.CampaignID)
		filters = append(filters, fmt.Sprintf("s.campaign_id=$%d", len(args)))
	}
	if filter.SurveyType != "" {
		args = append(args, filter.SurveyType)
		filters = append(filters, fmt.Sprintf("s.survey_type=$%d", len(args)))
	}
	if filter.ResolverID > 0 {
		args = append(args, filter.ResolverID)
		filters = append(filters, fmt.Sprintf("s.resolver_agent_id=$%d", len(args)))
	}
	if filter.TeamID > 0 {
		args = append(args, filter.TeamID)
		filters = append(filters, fmt.Sprintf("t.id=$%d", len(args)))
	}
	if filter.ChannelID > 0 {
		args = append(args, filter.ChannelID)
		filters = append(filters, fmt.Sprintf("ch.id=$%d", len(args)))
	}
	if filter.Score > 0 {
		args = append(args, filter.Score)
		filters = append(filters, fmt.Sprintf("r.current_score=$%d", len(args)))
	}
	if filter.From != nil {
		args = append(args, filter.From.UTC())
		filters = append(filters, fmt.Sprintf("r.last_submitted_at >= $%d", len(args)))
	}
	if filter.To != nil {
		args = append(args, filter.To.UTC())
		filters = append(filters, fmt.Sprintf("r.last_submitted_at < $%d", len(args)))
	}
	search := strings.TrimSpace(filter.Search)
	if search != "" {
		args = append(args, "%"+search+"%")
		placeholder := fmt.Sprintf("$%d", len(args))
		filters = append(filters, `(`+
			`r.mattermost_user_id ILIKE `+placeholder+
			` OR COALESCE(cu.name,n.sender_name,n.sender_username,'') ILIKE `+placeholder+
			` OR COALESCE(c.name,'') ILIKE `+placeholder+
			` OR COALESCE('Conversation #'||s.notification_id::text,'') ILIKE `+placeholder+
			` OR COALESCE(t.display_name,t.name,n.team_name,'') ILIKE `+placeholder+
			` OR COALESCE(ch.display_name,ch.name,n.channel_name,'') ILIKE `+placeholder+
			` OR COALESCE(a.name,'') ILIKE `+placeholder+`)`)
	}
	if len(filters) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(filters, " AND "), args
}

func scanResponses(rows *sql.Rows) ([]Response, error) {
	out := []Response{}
	for rows.Next() {
		var x Response
		if err := rows.Scan(&x.ID, &x.SurveyID, &x.SurveyType, &x.CampaignName, &x.Conversation, &x.UserID, &x.User, &x.Team, &x.Channel, &x.Resolver, &x.Score, &x.RevisionCount, &x.FirstSubmittedAt, &x.LastSubmittedAt); err != nil {
			return out, err
		}
		x.Changed = x.RevisionCount > 0
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) ListResponses(ctx context.Context, campaignID int64, surveyType SurveyType, page Page) (PageResult[Response], error) {
	return s.ListResponsesFiltered(ctx, ResponseFilter{CampaignID: campaignID, SurveyType: surveyType}, page)
}

func (s *Service) ListResponsesFiltered(ctx context.Context, filter ResponseFilter, page Page) (PageResult[Response], error) {
	page = normalizePage(page)
	where, args := responseWhere(filter)
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+surveyResponseFrom+where, args...).Scan(&total); err != nil {
		return PageResult[Response]{}, err
	}
	args = append(args, page.PerPage, (page.Page-1)*page.PerPage)
	rows, err := s.DB.QueryContext(ctx, surveyResponseSelect+surveyResponseFrom+where+fmt.Sprintf(` ORDER BY r.last_submitted_at DESC,r.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return PageResult[Response]{}, err
	}
	defer rows.Close()
	data, err := scanResponses(rows)
	if err != nil {
		return PageResult[Response]{}, err
	}
	return pagedResult(data, total, page), nil
}

func (s *Service) ExportResponses(ctx context.Context, filter ResponseFilter) ([]Response, error) {
	where, args := responseWhere(filter)
	rows, err := s.DB.QueryContext(ctx, surveyResponseSelect+surveyResponseFrom+where+` ORDER BY r.last_submitted_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanResponses(rows)
}

func (s *Service) ResponseFilterOptions(ctx context.Context, surveyType SurveyType) (ResponseFilterOptions, error) {
	where := ""
	args := []any{}
	if surveyType != "" {
		where = " WHERE s.survey_type=$1"
		args = append(args, surveyType)
	}
	out := ResponseFilterOptions{Resolvers: []ResponseFilterOption{}, Teams: []ResponseFilterOption{}, Channels: []ResponseFilterOption{}}
	queries := []struct {
		dst   *[]ResponseFilterOption
		query string
	}{
		{&out.Resolvers, `SELECT DISTINCT a.id,a.name FROM survey_responses r JOIN surveys s ON s.id=r.survey_id JOIN agents a ON a.id=s.resolver_agent_id` + where + ` ORDER BY a.name,a.id`},
		{&out.Teams, `SELECT DISTINCT t.id,COALESCE(t.display_name,t.name) FROM survey_responses r JOIN surveys s ON s.id=r.survey_id JOIN mattermost_teams t ON t.mattermost_team_id=s.mattermost_team_id` + where + ` ORDER BY 2,t.id`},
		{&out.Channels, `SELECT DISTINCT ch.id,COALESCE(ch.display_name,ch.name) FROM survey_responses r JOIN surveys s ON s.id=r.survey_id JOIN mattermost_channels ch ON ch.mattermost_channel_id=s.mattermost_channel_id` + where + ` ORDER BY 2,ch.id`},
	}
	for _, item := range queries {
		rows, err := s.DB.QueryContext(ctx, item.query, args...)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var option ResponseFilterOption
			if err = rows.Scan(&option.ID, &option.Name); err != nil {
				rows.Close()
				return out, err
			}
			*item.dst = append(*item.dst, option)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return out, err
		}
		rows.Close()
	}
	return out, nil
}
func (s *Service) Revisions(ctx context.Context, responseID int64) ([]ResponseRevision, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,response_id,previous_score,new_score,changed_at,COALESCE(source_metadata->>'source','mattermost') FROM survey_response_revisions WHERE response_id=$1 ORDER BY changed_at,id`, responseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResponseRevision{}
	for rows.Next() {
		var x ResponseRevision
		var prev sql.NullInt64
		if err = rows.Scan(&x.ID, &x.ResponseID, &prev, &x.NewScore, &x.ChangedAt, &x.Source); err != nil {
			return nil, err
		}
		if prev.Valid {
			v := int(prev.Int64)
			x.PreviousScore = &v
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Service) Audit(ctx context.Context, entity string, id int64, page Page) (PageResult[AuditEvent], error) {
	page = normalizePage(page)
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM survey_audit_logs WHERE entity_type=$1 AND entity_id=$2`, entity, id).Scan(&total); err != nil {
		return PageResult[AuditEvent]{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,actor_agent_id,action,entity_type,entity_id,COALESCE(before_data,'{}'),COALESCE(after_data,'{}'),created_at FROM survey_audit_logs WHERE entity_type=$1 AND entity_id=$2 ORDER BY created_at DESC LIMIT $3 OFFSET $4`, entity, id, page.PerPage, (page.Page-1)*page.PerPage)
	if err != nil {
		return PageResult[AuditEvent]{}, err
	}
	defer rows.Close()
	out := PageResult[AuditEvent]{Total: total, Data: []AuditEvent{}}
	for rows.Next() {
		var x AuditEvent
		var actor, idv sql.NullInt64
		var b, a []byte
		if err = rows.Scan(&x.ID, &actor, &x.Action, &x.EntityType, &idv, &b, &a, &x.CreatedAt); err != nil {
			return out, err
		}
		if actor.Valid {
			x.ActorID = &actor.Int64
		}
		if idv.Valid {
			x.EntityID = &idv.Int64
		}
		_ = json.Unmarshal(b, &x.Before)
		_ = json.Unmarshal(a, &x.After)
		out.Data = append(out.Data, x)
	}
	return out, rows.Err()
}
func (s *Service) Export(ctx context.Context, actor, id int64) (ExportJob, error) {
	var x ExportJob
	var body []byte
	err := s.DB.QueryRowContext(ctx, `SELECT id,requested_by,status,filters,expires_at,created_at FROM survey_export_jobs WHERE id=$1 AND requested_by=$2`, id, actor).Scan(&x.ID, &x.RequestedBy, &x.Status, &body, &x.ExpiresAt, &x.CreatedAt)
	if err == sql.ErrNoRows {
		return x, ErrNotFound
	}
	_ = json.Unmarshal(body, &x.Filters)
	return x, err
}
