package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
)

func (h handler) surveyService(c *gin.Context, permission string) (*surveys.Service, bool) {
	if !h.requireSection(c, permission) {
		return nil, false
	}
	if h.d.Surveys == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "surveys unavailable"})
		return nil, false
	}
	return h.d.Surveys, true
}
func surveyID(c *gin.Context) (int64, bool) {
	id, e := strconv.ParseInt(c.Param("id"), 10, 64)
	if e != nil || id < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid survey resource id"})
		return 0, false
	}
	return id, true
}
func surveyPage(c *gin.Context) surveys.Page {
	return surveys.Page{Page: positiveInt(c.Query("page"), 1), PerPage: positiveInt(c.Query("per_page"), 25)}
}
func surveyError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, surveys.ErrNotFound):
		c.JSON(404, gin.H{"message": "survey resource not found"})
	case errors.Is(err, surveys.ErrConflict), errors.Is(err, surveys.ErrInvalidTransition):
		c.JSON(409, gin.H{"message": err.Error()})
	case errors.Is(err, surveys.ErrExpired), errors.Is(err, surveys.ErrWrongRespondent), errors.Is(err, surveys.ErrResponseLocked):
		c.JSON(403, gin.H{"message": err.Error()})
	case errors.Is(err, surveys.ErrInvalidTemplate):
		c.JSON(422, gin.H{"message": err.Error()})
	default:
		c.JSON(500, gin.H{"message": "survey operation failed"})
	}
}
func principalID(c *gin.Context) int64 { p, _ := requestPrincipal(c.Request); return p.AgentID }

func (h handler) listSurveyTemplates(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.templates.manage")
	if !ok {
		return
	}
	v, e := s.ListTemplates(c.Request.Context(), c.Query("search"), surveyPage(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v.Data, "meta": gin.H{"page": positiveInt(c.Query("page"), 1), "per_page": positiveInt(c.Query("per_page"), 25), "total": v.Total}})
}
func (h handler) createSurveyTemplate(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.templates.manage")
	if !ok {
		return
	}
	var v surveys.TemplateInput
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid template"})
		return
	}
	out, e := s.CreateTemplate(c.Request.Context(), v, principalID(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(201, out)
}
func (h handler) getSurveyTemplate(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.templates.manage")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	v, e := s.Template(c.Request.Context(), id)
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, v)
}
func (h handler) getSurveySettings(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	v, e := s.Settings(c.Request.Context())
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, v)
}
func (h handler) updateSurveySettings(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	var v surveys.Settings
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid survey settings"})
		return
	}
	out, e := s.UpdateSettings(c.Request.Context(), v, principalID(c))
	if e != nil {
		c.JSON(422, gin.H{"message": e.Error()})
		return
	}
	c.JSON(200, out)
}
func (h handler) surveyBotStatus(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	v, e := s.Settings(c.Request.Context())
	if e != nil {
		surveyError(c, e)
		return
	}
	reachable := strings.HasPrefix(strings.ToLower(v.CallbackBaseURL), "https://") && !strings.Contains(v.CallbackBaseURL, "localhost") && !strings.Contains(v.CallbackBaseURL, "127.0.0.1")
	c.JSON(200, gin.H{"configured": v.ResolvedBotUserID != "", "username": v.ExpectedBotUsername, "user_id": v.ResolvedBotUserID, "validated_at": v.BotValidatedAt, "callback_url": v.CallbackBaseURL, "callback_reachable": reachable, "warning": map[bool]string{true: "", false: "Interactive callbacks require a public HTTPS URL."}[reachable]})
}

func (h handler) testSurveyBot(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	if h.d.MMProvider == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration unavailable"})
		return
	}
	settings, err := s.Settings(c.Request.Context())
	if err != nil {
		surveyError(c, err)
		return
	}
	username := strings.TrimSpace(settings.ExpectedBotUsername)
	var user mattermost.User
	if settings.ResolvedBotUserID != "" {
		user, err = h.d.MMProvider.GetUser(c.Request.Context(), settings.ResolvedBotUserID)
	} else if username != "" {
		user, err = h.d.MMProvider.GetUserByUsername(c.Request.Context(), username)
	} else {
		user, err = h.d.MMProvider.GetUser(c.Request.Context(), "me")
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "unable to resolve survey bot in Mattermost"})
		return
	}
	if user.ID == "" || user.Username == "" {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost returned an incomplete bot identity"})
		return
	}
	if !user.IsBot {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "configured Mattermost user is not a bot account"})
		return
	}
	if err = s.RecordBotIdentity(c.Request.Context(), user.ID, user.Username); err != nil {
		surveyError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"configured": true, "user_id": user.ID, "username": user.Username, "is_bot": user.IsBot})
}

func (h handler) surveyTestTargets(c *gin.Context) {
	_, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	teamID, err := strconv.ParseInt(strings.TrimSpace(c.Query("team_id")), 10, 64)
	if strings.TrimSpace(c.Query("team_id")) != "" && (err != nil || teamID < 1) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "team_id must be a positive integer"})
		return
	}
	teams := []gin.H{}
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT id,COALESCE(display_name,name) FROM mattermost_teams WHERE is_active=TRUE AND sync_status='active' AND mattermost_team_id IS NOT NULL AND mattermost_team_id<>'' ORDER BY COALESCE(display_name,name),id`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
		return
	}
	for rows.Next() {
		var id int64
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			rows.Close()
			c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
			return
		}
		teams = append(teams, gin.H{"id": id, "name": name})
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
		return
	}
	rows.Close()
	channels := []gin.H{}
	if teamID > 0 {
		rows, err = h.d.DB.QueryContext(c.Request.Context(), `SELECT id,display_name,name FROM mattermost_channels WHERE mattermost_team_id=$1 AND is_active=TRUE AND sync_status='active' AND mattermost_channel_id IS NOT NULL AND mattermost_channel_id<>'' AND mattermost_channel_id NOT LIKE 'temp-%' ORDER BY display_name,name,id`, teamID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
			return
		}
		for rows.Next() {
			var id int64
			var displayName, name string
			if err = rows.Scan(&id, &displayName, &name); err != nil {
				rows.Close()
				c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
				return
			}
			channels = append(channels, gin.H{"id": id, "name": displayName, "channel_name": name})
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			c.JSON(http.StatusInternalServerError, gin.H{"message": "test survey targets are unavailable"})
			return
		}
		rows.Close()
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"teams": teams, "channels": channels}})
}

func (h handler) testSurvey(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.settings.manage")
	if !ok {
		return
	}
	if h.d.MMProvider == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration unavailable"})
		return
	}
	var input struct {
		TeamID    int64 `json:"team_id"`
		ChannelID int64 `json:"channel_id"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.TeamID < 1 || input.ChannelID < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "team and channel are required"})
		return
	}
	var remoteChannelID string
	err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE t.id=$1 AND c.id=$2 AND t.is_active=TRUE AND c.is_active=TRUE AND t.sync_status='active' AND c.sync_status='active' AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp-%' FOR SHARE`, input.TeamID, input.ChannelID).Scan(&remoteChannelID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "selected channel is unavailable or does not belong to the selected team"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "unable to validate the test survey destination"})
		return
	}
	channel, err := h.d.MMProvider.GetChannel(c.Request.Context(), remoteChannelID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "unable to resolve survey channel in Mattermost"})
		return
	}
	_, err = h.d.MMProvider.GetUser(c.Request.Context(), "me")
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "unable to resolve Mattermost bot identity"})
		return
	}
	settings, err := s.Settings(c.Request.Context())
	if err != nil {
		surveyError(c, err)
		return
	}
	callbackBaseURL := strings.TrimRight(strings.TrimSpace(settings.CallbackBaseURL), "/")
	if callbackBaseURL == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "survey callback base URL is not configured"})
		return
	}
	survey, template, err := s.CreateTestSurvey(c.Request.Context(), channel.ID, principalID(c))
	if err != nil {
		surveyError(c, err)
		return
	}
	tokens, err := s.IssueActionTokens(c.Request.Context(), survey.ID, survey.ExpiresAt)
	if err != nil {
		surveyError(c, err)
		return
	}
	attachments := surveys.MattermostScoreAttachments(template.Message, template.OptionLabels, callbackBaseURL+"/api/mattermost/surveys/respond", tokens)
	post, err := h.d.MMProvider.CreatePost(c.Request.Context(), mattermost.Post{ChannelID: channel.ID, Message: template.Title, Props: map[string]any{"from_survey": true, "survey_id": survey.ID, "attachments": attachments}})
	if err != nil {
		surveyError(c, err)
		return
	}
	if err = s.MarkTestSurveySent(c.Request.Context(), survey.ID, post.ID); err != nil {
		surveyError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"survey_id": survey.ID, "post_id": post.ID, "team_id": input.TeamID, "channel_id": input.ChannelID, "mattermost_channel_id": channel.ID})
}

func (h handler) listSurveyCampaigns(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.view")
	if !ok {
		return
	}
	v, e := s.ListCampaigns(c.Request.Context(), c.Query("search"), c.Query("status"), surveyPage(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v.Data, "meta": gin.H{"total": v.Total}})
}
func (h handler) createSurveyCampaign(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.campaigns.manage")
	if !ok {
		return
	}
	var v surveys.CampaignInput
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid campaign"})
		return
	}
	out, e := s.CreateCampaign(c.Request.Context(), v, principalID(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(201, out)
}
func (h handler) updateSurveyCampaign(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.campaigns.manage")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	var v surveys.CampaignInput
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid campaign"})
		return
	}
	out, e := s.UpdateCampaign(c.Request.Context(), id, v, principalID(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, out)
}

func (h handler) getSurveyCampaign(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.view")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	v, e := s.Campaign(c.Request.Context(), id)
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, v)
}
func (h handler) previewSurveyAudience(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.campaigns.manage")
	if !ok {
		return
	}
	var v struct {
		TargetMode    string         `json:"target_mode"`
		AudienceRules map[string]any `json:"audience_rules"`
	}
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid audience"})
		return
	}
	out, e := s.PreviewAudience(c.Request.Context(), v.TargetMode, v.AudienceRules, 10000)
	if e != nil {
		c.JSON(422, gin.H{"message": e.Error()})
		return
	}
	c.JSON(200, out)
}
func (h handler) snapshotSurveyAudience(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.campaigns.manage")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	var v surveys.AudiencePreview
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid audience snapshot"})
		return
	}
	if e := s.SnapshotAudience(c.Request.Context(), id, v); e != nil {
		surveyError(c, e)
		return
	}
	c.Status(204)
}
func (h handler) transitionSurveyCampaign(to, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		s, ok := h.surveyService(c, permission)
		if !ok {
			return
		}
		id, ok := surveyID(c)
		if !ok {
			return
		}
		v, e := s.TransitionCampaign(c.Request.Context(), id, to, principalID(c))
		if e != nil {
			surveyError(c, e)
			return
		}
		c.JSON(200, v)
	}
}
func (h handler) surveyCampaignDeliveries(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.view")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	v, e := s.Deliveries(c.Request.Context(), id, surveyPage(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v.Data, "meta": gin.H{"total": v.Total}})
}
func (h handler) surveyCampaignAudit(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.view")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	v, e := s.Audit(c.Request.Context(), "campaign", id, surveyPage(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v.Data, "meta": gin.H{"total": v.Total}})
}
func positiveQueryID(c *gin.Context, key string) (int64, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 {
		c.JSON(400, gin.H{"message": key + " must be a positive integer"})
		return 0, false
	}
	return value, true
}
func surveyResponseFilter(c *gin.Context) (surveys.ResponseFilter, bool) {
	var filter surveys.ResponseFilter
	var ok bool
	if filter.CampaignID, ok = positiveQueryID(c, "campaign_id"); !ok {
		return filter, false
	}
	if filter.ResolverID, ok = positiveQueryID(c, "resolver_id"); !ok {
		return filter, false
	}
	if filter.TeamID, ok = positiveQueryID(c, "team_id"); !ok {
		return filter, false
	}
	if filter.ChannelID, ok = positiveQueryID(c, "channel_id"); !ok {
		return filter, false
	}
	filter.SurveyType = surveys.SurveyType(strings.TrimSpace(c.Query("type")))
	if filter.SurveyType == "general" {
		filter.SurveyType = surveys.GeneralCampaign
	}
	if filter.SurveyType != "" && filter.SurveyType != surveys.ConversationCSAT && filter.SurveyType != surveys.GeneralCampaign {
		c.JSON(400, gin.H{"message": "unsupported survey type"})
		return filter, false
	}
	if raw := strings.TrimSpace(c.Query("score")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 5 {
			c.JSON(400, gin.H{"message": "score must be between 1 and 5"})
			return filter, false
		}
		filter.Score = value
	}
	filter.Search = strings.TrimSpace(c.Query("search"))
	preset := strings.TrimSpace(c.Query("date_preset"))
	fromRaw := strings.TrimSpace(c.Query("from"))
	toRaw := strings.TrimSpace(c.Query("to"))
	if preset != "" && (fromRaw != "" || toRaw != "") {
		c.JSON(400, gin.H{"message": "date_preset cannot be combined with from or to"})
		return filter, false
	}
	if preset != "" {
		duration := 7 * 24 * time.Hour
		if preset == "last_30_days" {
			duration = 30 * 24 * time.Hour
		} else if preset != "last_7_days" {
			c.JSON(400, gin.H{"message": "unsupported date preset"})
			return filter, false
		}
		to := time.Now().UTC()
		from := to.Add(-duration)
		filter.From, filter.To = &from, &to
	} else {
		parse := func(raw, key string) (*time.Time, bool) {
			if raw == "" {
				return nil, true
			}
			value, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				c.JSON(400, gin.H{"message": key + " must be an RFC3339 timestamp"})
				return nil, false
			}
			value = value.UTC()
			return &value, true
		}
		if filter.From, ok = parse(fromRaw, "from"); !ok {
			return filter, false
		}
		if filter.To, ok = parse(toRaw, "to"); !ok {
			return filter, false
		}
		if filter.From != nil && filter.To != nil && !filter.From.Before(*filter.To) {
			c.JSON(400, gin.H{"message": "from must be before to"})
			return filter, false
		}
	}
	return filter, true
}

func (h handler) listSurveyResponses(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	filter, ok := surveyResponseFilter(c)
	if !ok {
		return
	}
	v, e := s.ListResponsesFiltered(c.Request.Context(), filter, surveyPage(c))
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v.Data, "meta": gin.H{"page": v.Page, "per_page": v.PerPage, "total": v.Total, "total_pages": v.TotalPages, "has_more": v.HasMore}})
}

func csvSafe(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + trimmed
	}
	return trimmed
}

func (h handler) exportSurveyResponsesCSV(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	filter, ok := surveyResponseFilter(c)
	if !ok {
		return
	}
	rows, err := s.ExportResponses(c.Request.Context(), filter)
	if err != nil {
		surveyError(c, err)
		return
	}
	var buffer bytes.Buffer
	buffer.Write([]byte{0xef, 0xbb, 0xbf})
	writer := csv.NewWriter(&buffer)
	if err = writer.Write([]string{"Response ID", "Survey ID", "Survey type", "Campaign", "Conversation", "Customer ID", "Customer", "Team", "Channel", "Resolver", "Score", "Revision count", "Submitted at", "Updated at"}); err != nil {
		c.JSON(500, gin.H{"message": "unable to create response export"})
		return
	}
	for _, row := range rows {
		record := []string{
			strconv.FormatInt(row.ID, 10), strconv.FormatInt(row.SurveyID, 10), csvSafe(row.SurveyType), csvSafe(row.CampaignName), csvSafe(row.Conversation), csvSafe(row.UserID), csvSafe(row.User), csvSafe(row.Team), csvSafe(row.Channel), csvSafe(row.Resolver), strconv.Itoa(row.Score), strconv.Itoa(row.RevisionCount), row.FirstSubmittedAt.UTC().Format(time.RFC3339), row.LastSubmittedAt.UTC().Format(time.RFC3339),
		}
		if err = writer.Write(record); err != nil {
			c.JSON(500, gin.H{"message": "unable to create response export"})
			return
		}
	}
	writer.Flush()
	if err = writer.Error(); err != nil {
		c.JSON(500, gin.H{"message": "unable to create response export"})
		return
	}
	name := "campaign-survey-responses.csv"
	if filter.SurveyType == surveys.ConversationCSAT {
		name = "conversation-survey-responses.csv"
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buffer.Bytes())
}
func (h handler) surveyResponseFilterOptions(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	filter, ok := surveyResponseFilter(c)
	if !ok {
		return
	}
	options, err := s.ResponseFilterOptions(c.Request.Context(), filter.SurveyType)
	if err != nil {
		surveyError(c, err)
		return
	}
	c.JSON(200, gin.H{"data": options})
}
func (h handler) surveyResponseRevisions(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	v, e := s.Revisions(c.Request.Context(), id)
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, gin.H{"data": v})
}
func (h handler) createSurveyExport(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	var v map[string]any
	if e := c.ShouldBindJSON(&v); e != nil {
		c.JSON(400, gin.H{"message": "invalid export"})
		return
	}
	out, e := s.CreateExport(c.Request.Context(), principalID(c), v)
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(202, out)
}
func (h handler) getSurveyExport(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.responses.view")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	out, e := s.Export(c.Request.Context(), principalID(c), id)
	if e != nil {
		surveyError(c, e)
		return
	}
	c.JSON(200, out)
}
func (h handler) surveyOptions(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.view")
	if !ok {
		return
	}
	typ := c.Query("type")
	switch typ {
	case "conversation_csat", "general", "general_campaign":
		surveyType := surveys.SurveyType(typ)
		if surveyType == "general" {
			surveyType = surveys.GeneralCampaign
		}
		v, e := s.TemplateOptions(c.Request.Context(), surveyType)
		if e != nil {
			surveyError(c, e)
			return
		}
		c.JSON(200, gin.H{"data": gin.H{"templates": v, "teams": []any{}, "channels": []any{}, "users": []any{}, "locales": []string{"fa", "en"}, "timezones": []string{"Asia/Tehran", "UTC"}}})
	case "templates":
		v, e := s.ListTemplates(c.Request.Context(), c.Query("search"), surveys.Page{Page: 1, PerPage: 200})
		if e != nil {
			surveyError(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v.Data})
	case "channels", "teams":
		preview, e := s.PreviewAudience(c.Request.Context(), map[string]string{"channels": "all_active_channels", "teams": "all_active_channels"}[typ], map[string]any{}, 1000)
		if e != nil {
			surveyError(c, e)
			return
		}
		c.JSON(200, gin.H{"data": preview.Targets})
	default:
		c.JSON(400, gin.H{"message": "unsupported option type"})
	}
}

func (h handler) mattermostSurveyResponse(c *gin.Context) {
	if h.d.Surveys == nil {
		c.JSON(503, gin.H{"ephemeral_text": "Survey service unavailable."})
		return
	}
	var input struct {
		UserID    string `json:"user_id"`
		ChannelID string `json:"channel_id"`
		PostID    string `json:"post_id"`
		Context   struct {
			Token string `json:"token"`
		} `json:"context"`
	}
	if e := c.ShouldBindJSON(&input); e != nil || strings.TrimSpace(input.Context.Token) == "" {
		c.JSON(400, gin.H{"ephemeral_text": "Invalid survey response."})
		return
	}
	out, e := h.d.Surveys.Respond(c.Request.Context(), surveys.InteractiveRequest{Token: input.Context.Token, MattermostUserID: input.UserID, ChannelID: input.ChannelID, PostID: input.PostID, OccurredAt: time.Now().UTC()})
	if e != nil {
		switch {
		case errors.Is(e, surveys.ErrExpired):
			c.JSON(200, gin.H{"ephemeral_text": "This survey has expired."})
		case errors.Is(e, surveys.ErrWrongRespondent):
			c.JSON(200, gin.H{"ephemeral_text": "You cannot respond to this survey."})
		case errors.Is(e, surveys.ErrResponseLocked):
			c.JSON(200, gin.H{"ephemeral_text": "Your response is already final."})
		default:
			c.JSON(200, gin.H{"ephemeral_text": "Unable to record your response."})
		}
		return
	}
	c.JSON(200, gin.H{"ephemeral_text": fmt.Sprintf("Your rating of %d out of 5 was recorded.", out.Score)})
}
