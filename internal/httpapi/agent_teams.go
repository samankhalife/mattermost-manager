package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type agentTeamResult struct {
	TeamID   int64  `json:"team_id"`
	TeamName string `json:"team_name"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

func (h handler) assignAgentTeams(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) || !h.hasSectionPermission(c.Request, "catalog.teams.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration unavailable"})
		return
	}
	agentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || agentID < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid agent id"})
		return
	}
	var input struct {
		TargetMode string  `json:"target_mode"`
		TeamIDs    []int64 `json:"team_ids"`
	}
	if c.ShouldBindJSON(&input) != nil || (input.TargetMode != "selected" && input.TargetMode != "all_active") {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid team assignment"})
		return
	}
	var userID, status string
	if err = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COALESCE(mattermost_user_id,''),status FROM agents WHERE id=$1`, agentID).Scan(&userID, &status); errors.Is(err, sql.ErrNoRows) {
		c.JSON(404, gin.H{"message": "agent not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "agent unavailable"})
		return
	}
	if status != "active" || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusConflict, gin.H{"message": "agent must be active and linked to a Mattermost user"})
		return
	}
	query := `SELECT id,display_name,mattermost_team_id FROM mattermost_teams WHERE is_active=TRUE`
	args := []any{}
	if input.TargetMode == "selected" {
		if len(input.TeamIDs) == 0 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "select at least one team"})
			return
		}
		query += ` AND id = ANY($1)`
		args = append(args, input.TeamIDs)
	}
	query += ` ORDER BY display_name`
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query, args...)
	if err != nil {
		c.JSON(500, gin.H{"message": "teams unavailable"})
		return
	}
	defer rows.Close()
	results := []agentTeamResult{}
	added, skipped, failed := 0, 0, 0
	for rows.Next() {
		var id int64
		var name, remoteID string
		if err = rows.Scan(&id, &name, &remoteID); err != nil {
			c.JSON(500, gin.H{"message": "teams unavailable"})
			return
		}
		result := agentTeamResult{TeamID: id, TeamName: name}
		err = h.d.MM.AddTeamMember(c.Request.Context(), remoteID, userID)
		if err == nil {
			result.Status = "added"
			added++
		} else if apiErr, ok := err.(*mattermost.APIError); ok && apiErr.StatusCode == http.StatusBadRequest || ok && apiErr.StatusCode == http.StatusConflict {
			result.Status = "skipped"
			skipped++
		} else {
			result.Status = "failed"
			result.Error = err.Error()
			failed++
		}
		results = append(results, result)
	}
	c.JSON(200, gin.H{"data": gin.H{"selected": len(results), "added": added, "skipped": skipped, "failed": failed, "results": results}})
}
