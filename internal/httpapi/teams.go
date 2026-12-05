package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type teamInput struct {
	Name          string  `json:"name"`
	DisplayName   string  `json:"display_name"`
	Description   string  `json:"description"`
	Type          string  `json:"type"`
	IsActive      bool    `json:"is_active"`
	TagIDs        []int64 `json:"tag_ids"`
	PanelEmail    string  `json:"panel_email"`
	AccountID     string  `json:"account_id"`
	DefaultLocale string  `json:"default_locale"`
	ProductIDs    []int64 `json:"product_ids"`
}

func (h handler) authorizedTeams(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.teams.view")
}
func (h handler) manageTeams(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.teams.manage")
}
func (h handler) listTeamsAPI(c *gin.Context) {
	if !h.authorizedTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	page, perPage, ok := parseListPage(c)
	if !ok {
		return
	}
	teams, err := h.d.TeamsRepo.ListTeams(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"message": "teams unavailable"})
		return
	}
	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	filtered := teams[:0]
	for _, team := range teams {
		if search == "" || strings.Contains(strings.ToLower(team.Name), search) || strings.Contains(strings.ToLower(team.DisplayName), search) || strings.Contains(strings.ToLower(team.MattermostTeamID), search) || team.Description != nil && strings.Contains(strings.ToLower(*team.Description), search) {
			filtered = append(filtered, team)
		}
	}
	total := len(filtered)
	start := (page - 1) * perPage
	if start > total {
		start = total
	}
	end := start + perPage
	if end > total {
		end = total
	}
	items := filtered[start:end]
	out := make([]gin.H, 0, len(items))
	for _, team := range items {
		var channelsCount int
		_ = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM mattermost_channels WHERE mattermost_team_id=$1`, team.ID).Scan(&channelsCount)
		var syncStatus string
		var lastSeenAt nullableTime
		var createdAt time.Time
		var membersCount int
		_ = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT sync_status,last_seen_at,created_at,members_count FROM mattermost_teams WHERE id=$1`, team.ID).Scan(&syncStatus, &lastSeenAt, &createdAt, &membersCount)
		productIDs := make([]int64, len(team.Products))
		products := make([]gin.H, len(team.Products))
		for index, product := range team.Products {
			productIDs[index] = product.ID
			products[index] = gin.H{"id": product.ID, "name": product.Name}
		}
		out = append(out, gin.H{"id": team.ID, "name": team.Name, "display_name": team.DisplayName, "description": team.Description, "type": team.Type, "is_active": team.IsActive, "mattermost_team_id": team.MattermostTeamID, "tags": team.Tags, "panel_email": team.PanelEmail, "account_id": team.AccountID, "default_locale": team.DefaultLocale, "product_ids": productIDs, "products": products, "channels_count": channelsCount, "members_count": membersCount, "sync_status": syncStatus, "last_seen_at": lastSeenAt.Value(), "created_at": createdAt})
	}
	c.JSON(200, gin.H{"data": out, "meta": newPageMeta(page, perPage, total, len(out))})
}
func (h handler) createTeamAPI(c *gin.Context) {
	if !h.manageTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	var in teamInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.DisplayName) == "" {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	if in.Type == "" {
		in.Type = "O"
	}
	if in.DefaultLocale == "" {
		in.DefaultLocale = "fa"
	}
	if in.DefaultLocale != "fa" && in.DefaultLocale != "en" {
		c.JSON(422, gin.H{"message": "default_locale must be fa or en"})
		return
	}
	team, assignment, err := h.d.Teams.Create(c.Request.Context(), in.Name, in.DisplayName, in.Description, in.Type, true, in.TagIDs)
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	if _, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_teams SET panel_email=$1,account_id=$2,default_locale=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$4`, nullableString(in.PanelEmail), nullableString(in.AccountID), in.DefaultLocale, team.ID); err != nil {
		c.JSON(500, gin.H{"message": "could not save team metadata"})
		return
	}
	if err = h.d.TeamsRepo.SetProducts(c.Request.Context(), team.ID, in.ProductIDs); err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	team, _ = h.d.TeamsRepo.ByID(c.Request.Context(), team.ID)
	c.JSON(201, gin.H{"data": team, "assignment": assignment})
}
func (h handler) updateTeam(c *gin.Context) {
	if !h.manageTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	var in teamInput
	if c.ShouldBindJSON(&in) != nil {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	team, err := h.d.TeamsRepo.ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "team not found"})
		return
	}
	if in.Type != "I" {
		in.Type = "O"
	}
	if in.DefaultLocale == "" {
		in.DefaultLocale = team.DefaultLocale
	}
	if in.DefaultLocale != "fa" && in.DefaultLocale != "en" {
		c.JSON(422, gin.H{"message": "default_locale must be fa or en"})
		return
	}
	if team.Type != in.Type {
		c.JSON(http.StatusConflict, gin.H{"message": "Mattermost does not support changing team type after creation"})
		return
	}
	if err = h.updateTeamCatalog(c.Request.Context(), id, in); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(404, gin.H{"message": "team not found"})
		} else {
			c.JSON(422, gin.H{"message": err.Error()})
		}
		return
	}
	team, err = h.d.TeamsRepo.ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "team not found"})
		return
	}
	c.JSON(200, gin.H{"data": team})
}
func (h handler) updateTeamCatalog(ctx context.Context, id int64, in teamInput) error {
	tx, err := h.d.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var locked int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM mattermost_teams WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
		return err
	}
	productIDs := uniqueCatalogIDs(in.ProductIDs)
	if len(productIDs) > 0 {
		args := make([]any, len(productIDs))
		marks := make([]string, len(productIDs))
		for index, productID := range productIDs {
			args[index] = productID
			marks[index] = "$" + strconv.Itoa(index+1)
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE is_active=TRUE AND id IN (`+strings.Join(marks, ",")+`)`, args...).Scan(&count); err != nil {
			return err
		}
		if count != len(productIDs) {
			return errors.New("one or more products are unavailable")
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE mattermost_teams SET display_name=$1,description=$2,is_active=$3,panel_email=$4,account_id=$5,default_locale=$6,updated_at=CURRENT_TIMESTAMP WHERE id=$7`, in.DisplayName, nullableString(in.Description), in.IsActive, nullableString(in.PanelEmail), nullableString(in.AccountID), in.DefaultLocale, id); err != nil {
		return err
	}
	if err = replaceTeamLinks(ctx, tx, "mattermost_team_tag", "tag_id", id, uniqueCatalogIDs(in.TagIDs)); err != nil {
		return err
	}
	if err = replaceTeamLinks(ctx, tx, "mattermost_team_product", "product_id", id, productIDs); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceTeamLinks(ctx context.Context, tx *sql.Tx, table, itemColumn string, teamID int64, values []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE mattermost_team_id=$1`, teamID); err != nil {
		return err
	}
	for _, value := range values {
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+`(mattermost_team_id,`+itemColumn+`) VALUES($1,$2)`, teamID, value); err != nil {
			return err
		}
	}
	return nil
}

func uniqueCatalogIDs(values []int64) []int64 {
	seen := make(map[int64]struct{}, len(values))
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if value < 1 {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (h handler) teamStatus(active bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.manageTeams(c.Request) {
			c.JSON(403, gin.H{"message": "forbidden"})
			return
		}
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(422, gin.H{"message": "invalid id"})
			return
		}
		team, err := h.d.TeamsRepo.ByID(c.Request.Context(), id)
		if err != nil {
			c.JSON(404, gin.H{"message": "team not found"})
			return
		}
		if h.d.MM != nil {
			if active {
				err = h.d.MM.RestoreTeam(c.Request.Context(), team.MattermostTeamID)
			} else {
				err = h.d.MM.ArchiveTeam(c.Request.Context(), team.MattermostTeamID)
			}
			if err != nil {
				c.JSON(502, gin.H{"message": "Mattermost operation failed"})
				return
			}
		}
		_, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_teams SET is_active=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, active, id)
		if err != nil {
			c.JSON(500, gin.H{"message": "could not update team"})
			return
		}
		c.JSON(200, gin.H{"id": id, "is_active": active})
	}
}
func (h handler) assignTeam(c *gin.Context) {
	if !h.manageTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	team, err := h.d.TeamsRepo.ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "team not found"})
		return
	}
	var input struct {
		RoleIDs  []int64 `json:"role_ids"`
		AgentIDs []int64 `json:"agent_ids"`
	}
	if c.ShouldBindJSON(&input) != nil || len(input.RoleIDs)+len(input.AgentIDs) == 0 {
		c.JSON(422, gin.H{"message": "select at least one role or agent"})
		return
	}
	selected := map[int64]bool{}
	for _, agentID := range input.AgentIDs {
		selected[agentID] = true
	}
	if len(input.RoleIDs) > 0 {
		placeholders := make([]string, len(input.RoleIDs))
		for i := range placeholders {
			placeholders[i] = "$" + strconv.Itoa(i+1)
		}
		args := make([]any, len(input.RoleIDs))
		for i, roleID := range input.RoleIDs {
			args[i] = roleID
		}
		rows, queryErr := h.d.DB.QueryContext(c.Request.Context(), `SELECT DISTINCT agent_id FROM agent_tag WHERE tag_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
		if queryErr != nil {
			c.JSON(500, gin.H{"message": "could not resolve roles"})
			return
		}
		for rows.Next() {
			var agentID int64
			if rows.Scan(&agentID) == nil {
				selected[agentID] = true
			}
		}
		rows.Close()
	}
	added, skipped, failed := 0, 0, 0
	for agentID := range selected {
		var mattermostID sql.NullString
		if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT mattermost_user_id FROM agents WHERE id=$1 AND status='active'`, agentID).Scan(&mattermostID); err != nil || !mattermostID.Valid || mattermostID.String == "" {
			skipped++
			continue
		}
		if err := h.d.MM.AddTeamMember(c.Request.Context(), team.MattermostTeamID, mattermostID.String); err != nil {
			failed++
		} else {
			added++
		}
	}
	c.JSON(200, gin.H{"message": "Agents added to team", "data": gin.H{"selected": len(selected), "added": added, "skipped": skipped, "failed": failed}})
}
func (h handler) removeTeamAgents(c *gin.Context) {
	if !h.manageTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	team, err := h.d.TeamsRepo.ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "team not found"})
		return
	}
	var input struct {
		AgentIDs []int64 `json:"agent_ids"`
	}
	if c.ShouldBindJSON(&input) != nil || len(input.AgentIDs) == 0 {
		c.JSON(422, gin.H{"message": "select at least one agent"})
		return
	}
	selected := make(map[int64]struct{}, len(input.AgentIDs))
	for _, agentID := range input.AgentIDs {
		selected[agentID] = struct{}{}
	}
	removed, skipped, failed := 0, 0, 0
	for agentID := range selected {
		var mattermostID sql.NullString
		if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT mattermost_user_id FROM agents WHERE id=$1`, agentID).Scan(&mattermostID); err != nil || !mattermostID.Valid || mattermostID.String == "" {
			skipped++
			continue
		}
		err := h.d.MM.RemoveTeamMember(c.Request.Context(), team.MattermostTeamID, mattermostID.String)
		var apiErr *mattermost.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			skipped++
		} else if err != nil {
			failed++
		} else {
			removed++
		}
	}
	if removed > 0 {
		if _, err := h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_teams SET members_count=GREATEST(members_count-$1,0),updated_at=CURRENT_TIMESTAMP WHERE id=$2`, removed, id); err != nil {
			c.JSON(500, gin.H{"message": "agents removed but team member count could not be updated", "data": gin.H{"selected": len(selected), "removed": removed, "skipped": skipped, "failed": failed}})
			return
		}
	}
	c.JSON(200, gin.H{"message": "Agents removed from team", "data": gin.H{"selected": len(selected), "removed": removed, "skipped": skipped, "failed": failed}})
}
func (h handler) inviteTeam(c *gin.Context) {
	if !h.manageTeams(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	request := c.Request
	request.SetPathValue("id", c.Param("id"))
	h.invite(c.Writer, request)
}

var _ = sql.ErrNoRows
var _ = time.Now
