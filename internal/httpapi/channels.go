package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type channelInput struct {
	TeamID       int64   `json:"team_id"`
	Name         string  `json:"name"`
	DisplayName  string  `json:"display_name"`
	InternalNote string  `json:"internal_note"`
	Purpose      string  `json:"purpose"` // Backward-compatible alias for internal_note.
	Header       string  `json:"header"`
	Visibility   *string `json:"visibility"`
}

func (in channelInput) internalNote() string {
	if strings.TrimSpace(in.InternalNote) != "" {
		return strings.TrimSpace(in.InternalNote)
	}
	return strings.TrimSpace(in.Purpose)
}

func (h handler) authorizedChannels(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.channels.view")
}
func (h handler) manageChannels(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.channels.manage")
}
func (h handler) syncMattermostChannels(c *gin.Context) error {
	if h.d.MM == nil {
		return nil
	}
	teams, err := h.d.MM.ListTeams(c.Request.Context(), 0, 200)
	if err != nil {
		return err
	}
	for _, remoteTeam := range teams {
		var teamID int64
		err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT id FROM mattermost_teams WHERE mattermost_team_id=$1`, remoteTeam.ID).Scan(&teamID)
		if err == sql.ErrNoRows {
			insertErr := h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO mattermost_teams(name,mattermost_name,display_name,mattermost_team_id,type,is_active,created_at,updated_at) VALUES($1,$2,$3,$4,$5,TRUE,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, remoteTeam.Name, remoteTeam.Name, remoteTeam.DisplayName, remoteTeam.ID, remoteTeam.Type).Scan(&teamID)
			if insertErr != nil {
				return insertErr
			}
		} else if err != nil {
			return err
		} else {
			if _, updateErr := h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_teams SET name=$1,mattermost_name=$1,display_name=$2,type=$3,is_active=$4,updated_at=CURRENT_TIMESTAMP WHERE id=$5`, remoteTeam.Name, remoteTeam.DisplayName, remoteTeam.Type, remoteTeam.DeleteAt == 0, teamID); updateErr != nil {
				return updateErr
			}
		}
		for page := 0; ; page++ {
			channels, listErr := h.d.MM.ListTeamChannels(c.Request.Context(), remoteTeam.ID, page, 200)
			if listErr != nil {
				return listErr
			}
			for _, channel := range channels {
				visibility, visibilityErr := mattermost.ChannelVisibilityFromType(channel.Type)
				if visibilityErr != nil {
					return visibilityErr
				}
				_, upsertErr := h.d.DB.ExecContext(c.Request.Context(), `INSERT INTO mattermost_channels(name,display_name,mattermost_channel_id,mattermost_team_id,visibility,is_active,created_at,updated_at) VALUES($1,$2,$3,$4,$5,TRUE,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_channel_id) DO UPDATE SET name=EXCLUDED.name,display_name=EXCLUDED.display_name,mattermost_team_id=EXCLUDED.mattermost_team_id,visibility=EXCLUDED.visibility,is_active=TRUE,updated_at=CURRENT_TIMESTAMP`, channel.Name, channel.DisplayName, channel.ID, teamID, visibility)
				if upsertErr != nil {
					return upsertErr
				}
				_, upsertErr = h.d.DB.ExecContext(c.Request.Context(), `INSERT INTO mattermost_realtime_included_channels(mattermost_channel_id,enabled,membership_status,sync_status,last_seen_at,created_at,updated_at) VALUES($1,TRUE,'unknown','active',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_channel_id) DO UPDATE SET sync_status='active',last_seen_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP`, channel.ID)
				if upsertErr != nil {
					return upsertErr
				}
			}
			if len(channels) < 200 {
				break
			}
		}
	}
	return nil
}
func (h handler) listChannels(c *gin.Context) {
	if !h.authorizedChannels(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	query := `SELECT c.id,c.name,c.display_name,c.mattermost_channel_id,c.mattermost_team_id,COALESCE(t.display_name,''),c.agent_id,COALESCE(c.internal_note,c.purpose),c.header,c.visibility,c.is_active,c.members,c.created_at,c.updated_at,c.sync_status,c.last_seen_at,c.last_sync_error,c.last_sync_attempt_at FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE 1=1`
	args := []any{}
	if v := strings.TrimSpace(c.Query("search")); v != "" {
		query += ` AND (c.name LIKE $` + fmt.Sprint(len(args)+1) + ` OR c.display_name LIKE $` + fmt.Sprint(len(args)+2) + ` OR COALESCE(c.internal_note,c.purpose) LIKE $` + fmt.Sprint(len(args)+3) + `)`
		like := "%" + v + "%"
		args = append(args, like, like, like)
	}
	if v := c.Query("team_id"); v != "" {
		query += ` AND c.mattermost_team_id=$` + fmt.Sprint(len(args)+1)
		args = append(args, v)
	}
	if v := c.Query("visibility"); v != "" {
		if !mattermost.ValidChannelVisibility(v) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "visibility must be public or private"})
			return
		}
		query += ` AND c.visibility=$` + fmt.Sprint(len(args)+1)
		args = append(args, v)
	}
	if v := c.Query("sync_status"); v == "active" || v == "archived" || v == "stale" || v == "create_failed" || v == "sync_failed" {
		query += ` AND c.sync_status=$` + fmt.Sprint(len(args)+1)
		args = append(args, v)
	} else if v := c.Query("active"); v == "true" || v == "false" {
		query += ` AND c.is_active=$` + fmt.Sprint(len(args)+1)
		args = append(args, v == "true")
	}
	page, perPage, ok := parseListPage(c)
	if !ok {
		return
	}
	countQuery := `SELECT COUNT(*) FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id` + strings.TrimPrefix(query, `SELECT c.id,c.name,c.display_name,c.mattermost_channel_id,c.mattermost_team_id,COALESCE(t.display_name,''),c.agent_id,COALESCE(c.internal_note,c.purpose),c.header,c.visibility,c.is_active,c.members,c.created_at,c.updated_at,c.sync_status,c.last_seen_at,c.last_sync_error,c.last_sync_attempt_at FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id`)
	var total int
	if err := h.d.DB.QueryRowContext(c.Request.Context(), countQuery, args...).Scan(&total); err != nil {
		c.JSON(500, gin.H{"message": "channels unavailable"})
		return
	}
	query += ` ORDER BY c.updated_at DESC,c.id DESC LIMIT $` + fmt.Sprint(len(args)+1) + ` OFFSET $` + fmt.Sprint(len(args)+2)
	queryArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query, queryArgs...)
	if err != nil {
		c.JSON(500, gin.H{"message": "channels unavailable"})
		return
	}
	defer rows.Close()
	items := []gin.H{}
	for rows.Next() {
		item, err := scanChannel(rows)
		if err == nil {
			items = append(items, item)
		}
	}
	c.JSON(200, gin.H{"data": items, "meta": newPageMeta(page, perPage, total, len(items))})
}
func channelCreateLockKey(teamID int64, name string) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return (teamID << 32) ^ int64(h.Sum32())
}

func createRemoteChannel(ctx context.Context, client mattermost.Client, teamID, name, displayName, header, visibility string) (mattermost.Channel, error) {
	channel, err := client.GetChannelByName(ctx, teamID, name)
	if err == nil {
		return channel, nil
	}
	var apiErr *mattermost.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		return mattermost.Channel{}, err
	}
	channel, err = client.CreateChannel(ctx, mattermost.CreateChannelInput{TeamID: teamID, Name: name, DisplayName: displayName, Header: header, Visibility: visibility})
	if err == nil {
		return channel, nil
	}
	// A concurrent create may win after the initial lookup. Resolve by canonical name.
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusConflict) {
		if existing, lookupErr := client.GetChannelByName(ctx, teamID, name); lookupErr == nil {
			return existing, nil
		}
	}
	return mattermost.Channel{}, err
}

func (h handler) createChannel(c *gin.Context) {
	if !h.manageChannels(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	var input channelInput
	if c.ShouldBindJSON(&input) != nil || input.TeamID < 1 || strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.DisplayName) == "" {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	if input.Visibility == nil {
		value := mattermost.ChannelVisibilityPublic
		input.Visibility = &value
	}
	if !mattermost.ValidChannelVisibility(*input.Visibility) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "visibility must be public or private"})
		return
	}
	var remoteTeam string
	var agentID sql.NullInt64
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT mattermost_team_id,agent_id FROM mattermost_teams WHERE id=$1 AND is_active=TRUE`, input.TeamID).Scan(&remoteTeam, &agentID); err != nil {
		c.JSON(422, gin.H{"message": "active team not found"})
		return
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return
	}
	canonicalName := mattermost.SanitizeName(input.Name)
	if canonicalName == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "channel name is invalid"})
		return
	}
	lockConn, err := h.d.DB.Conn(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not lock channel creation"})
		return
	}
	defer lockConn.Close()
	if _, err = lockConn.ExecContext(c.Request.Context(), `SELECT pg_advisory_lock($1)`, channelCreateLockKey(input.TeamID, canonicalName)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not lock channel creation"})
		return
	}
	defer func() {
		_, _ = lockConn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, channelCreateLockKey(input.TeamID, canonicalName))
	}()
	var localExisting int64
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT id FROM mattermost_channels WHERE mattermost_team_id=$1 AND name=$2`, input.TeamID, canonicalName).Scan(&localExisting); err == nil {
		c.JSON(http.StatusConflict, gin.H{"message": "channel already exists locally", "channel_id": localExisting})
		return
	} else if err != sql.ErrNoRows {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not validate channel uniqueness"})
		return
	}
	channel, lookupErr := createRemoteChannel(c.Request.Context(), h.d.MM, remoteTeam, canonicalName, strings.TrimSpace(input.DisplayName), strings.TrimSpace(input.Header), *input.Visibility)
	if lookupErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost channel creation failed"})
		return
	}
	if strings.TrimSpace(channel.ID) == "" {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost did not return a channel id"})
		return
	}
	remoteVisibility, visibilityErr := mattermost.ChannelVisibilityFromType(channel.Type)
	if visibilityErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost returned an unsupported channel type"})
		return
	}
	var id int64
	err = h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO mattermost_channels(name,display_name,mattermost_channel_id,mattermost_team_id,agent_id,internal_note,header,visibility,is_active,sync_status,last_seen_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,TRUE,'active',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_channel_id) DO UPDATE SET display_name=EXCLUDED.display_name,internal_note=EXCLUDED.internal_note,header=EXCLUDED.header,visibility=EXCLUDED.visibility,is_active=TRUE,sync_status='active',last_seen_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP RETURNING id`, channel.Name, channel.DisplayName, channel.ID, input.TeamID, nullableInt(agentID), nullableString(input.internalNote()), nullableString(channel.Header), remoteVisibility).Scan(&id)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Channel was created in Mattermost but could not be saved locally", "mattermost_channel_id": channel.ID})
		return
	}
	item, _ := h.channelByID(c.Request.Context(), id)
	c.JSON(201, gin.H{"data": item})
}
func (h handler) updateChannel(c *gin.Context) {
	if !h.manageChannels(c.Request) {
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
	var input channelInput
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	if input.Visibility != nil && !mattermost.ValidChannelVisibility(*input.Visibility) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "visibility must be public or private"})
		return
	}
	var remoteID, currentDisplay, currentHeader, currentNote, currentVisibility, syncStatus string
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT mattermost_channel_id,display_name,COALESCE(header,''),COALESCE(internal_note,purpose,''),visibility,sync_status FROM mattermost_channels WHERE id=$1`, id).Scan(&remoteID, &currentDisplay, &currentHeader, &currentNote, &currentVisibility, &syncStatus); err != nil {
		c.JSON(404, gin.H{"message": "channel not found"})
		return
	}
	newNote := input.internalNote()
	remoteChanged := strings.TrimSpace(input.DisplayName) != currentDisplay || strings.TrimSpace(input.Header) != currentHeader
	if remoteChanged {
		if strings.HasPrefix(remoteID, "temp-") || syncStatus == "create_failed" {
			c.JSON(http.StatusConflict, gin.H{"message": "channel must be created in Mattermost before editing remote fields"})
			return
		}
		if h.d.MM == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
			return
		}
		if _, err := h.d.MM.UpdateChannelHeader(c.Request.Context(), remoteID, input.DisplayName, input.Header); err != nil {
			_, _ = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET sync_status='sync_failed',last_sync_error=$1,last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, "Mattermost channel update failed", id)
			c.JSON(502, gin.H{"message": "Mattermost channel header update failed"})
			return
		}
	}
	newVisibility := currentVisibility
	if input.Visibility != nil {
		newVisibility = *input.Visibility
	}
	_, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET display_name=$1,internal_note=$2,header=$3,visibility=$4,sync_status=CASE WHEN $6 THEN 'active' ELSE sync_status END,last_sync_error=CASE WHEN $6 THEN NULL ELSE last_sync_error END,last_sync_attempt_at=CASE WHEN $6 THEN CURRENT_TIMESTAMP ELSE last_sync_attempt_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$5`, input.DisplayName, nullableString(newNote), nullableString(input.Header), newVisibility, id, remoteChanged)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not update channel"})
		return
	}
	item, err := h.channelByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "channel not found"})
		return
	}
	c.JSON(200, gin.H{"data": item})
}
func (h handler) retryCreateChannel(c *gin.Context) {
	if !h.manageChannels(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not start channel creation"})
		return
	}
	defer tx.Rollback()
	var name, display, remoteID, remoteTeam, header, visibility, status string
	var localTeamID int64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT c.name,c.display_name,c.mattermost_channel_id,c.mattermost_team_id,t.mattermost_team_id,COALESCE(c.header,''),c.visibility,c.sync_status FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.id=$1 FOR UPDATE`, id).Scan(&name, &display, &remoteID, &localTeamID, &remoteTeam, &header, &visibility, &status); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"message": "channel not found"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `SELECT pg_advisory_xact_lock($1)`, channelCreateLockKey(localTeamID, name)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not lock channel creation"})
		return
	}
	if status != "create_failed" && !strings.HasPrefix(remoteID, "temp-") {
		c.JSON(http.StatusConflict, gin.H{"message": "channel creation is not retryable in its current state"})
		return
	}
	channel, createErr := createRemoteChannel(c.Request.Context(), h.d.MM, remoteTeam, name, display, header, visibility)
	if createErr != nil {
		_, _ = tx.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET sync_status='create_failed',is_active=FALSE,last_sync_error=$1,last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, "Mattermost channel creation failed", id)
		_ = tx.Commit()
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost channel creation failed"})
		return
	}
	remoteVisibility, visibilityErr := mattermost.ChannelVisibilityFromType(channel.Type)
	if visibilityErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost returned an unsupported channel type"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET name=$1,display_name=$2,mattermost_channel_id=$3,header=$4,visibility=$5,is_active=TRUE,sync_status='active',last_seen_at=CURRENT_TIMESTAMP,last_sync_error=NULL,last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$6`, channel.Name, channel.DisplayName, channel.ID, nullableString(channel.Header), remoteVisibility, id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Channel exists in Mattermost but could not be linked locally", "mattermost_channel_id": channel.ID})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not finish channel creation"})
		return
	}
	item, _ := h.channelByID(c.Request.Context(), id)
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h handler) deleteFailedChannel(c *gin.Context) {
	if !h.manageChannels(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not delete channel"})
		return
	}
	defer tx.Rollback()
	var remoteID, status string
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT mattermost_channel_id,sync_status FROM mattermost_channels WHERE id=$1 FOR UPDATE`, id).Scan(&remoteID, &status); errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "channel not found"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not delete channel"})
		return
	}
	if status != "create_failed" || !strings.HasPrefix(remoteID, "temp-") {
		c.JSON(http.StatusConflict, gin.H{"message": "only failed channel creations without a Mattermost channel can be deleted"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `DELETE FROM mattermost_channels WHERE id=$1`, id); err != nil {
		c.JSON(http.StatusConflict, gin.H{"message": "channel is referenced and cannot be deleted"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not delete channel"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h handler) channelStatus(active bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.manageChannels(c.Request) {
			c.JSON(403, gin.H{"message": "forbidden"})
			return
		}
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(422, gin.H{"message": "invalid id"})
			return
		}
		item, err := h.channelByID(c.Request.Context(), id)
		if err != nil {
			c.JSON(404, gin.H{"message": "channel not found"})
			return
		}
		remoteID, _ := item["mattermost_channel_id"].(string)
		if h.d.MM != nil {
			if active {
				err = h.d.MM.RestoreChannel(c.Request.Context(), remoteID)
			} else {
				err = h.d.MM.ArchiveChannel(c.Request.Context(), remoteID)
			}
			if err != nil {
				c.JSON(502, gin.H{"message": "Mattermost operation failed"})
				return
			}
		}
		status := "archived"
		if active {
			status = "active"
		}
		_, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET is_active=$1,sync_status=$2,last_sync_error=NULL,last_sync_attempt_at=CURRENT_TIMESTAMP,last_seen_at=CASE WHEN $1 THEN CURRENT_TIMESTAMP ELSE last_seen_at END,updated_at=CURRENT_TIMESTAMP WHERE id=$3`, active, status, id)
		if err != nil {
			c.JSON(500, gin.H{"message": "could not update channel"})
			return
		}
		item, _ = h.channelByID(c.Request.Context(), id)
		c.JSON(200, gin.H{"data": item})
	}
}
func (h handler) syncChannel(c *gin.Context) {
	if !h.manageChannels(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	item, err := h.channelByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "channel not found"})
		return
	}
	remoteID, _ := item["mattermost_channel_id"].(string)
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return
	}
	channel, err := h.d.MM.GetChannel(c.Request.Context(), remoteID)
	if err != nil {
		var apiErr *mattermost.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			_, _ = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET sync_status='stale',is_active=FALSE,last_sync_error='Channel is missing from Mattermost',last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
			c.JSON(http.StatusNotFound, gin.H{"message": "channel is missing from Mattermost"})
			return
		}
		_, _ = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET sync_status='sync_failed',last_sync_error=$1,last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, "Mattermost sync failed", id)
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost sync failed"})
		return
	}
	visibility, visibilityErr := mattermost.ChannelVisibilityFromType(channel.Type)
	if visibilityErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost returned an unsupported channel type"})
		return
	}
	_, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_channels SET name=$1,display_name=$2,header=$3,visibility=$4,is_active=TRUE,sync_status='active',last_seen_at=CURRENT_TIMESTAMP,last_sync_error=NULL,last_sync_attempt_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$5`, channel.Name, channel.DisplayName, nullableString(channel.Header), visibility, id)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not sync channel"})
		return
	}
	item, _ = h.channelByID(c.Request.Context(), id)
	c.JSON(200, gin.H{"data": item})
}
func (h handler) channelByID(ctx context.Context, id int64) (gin.H, error) {
	row := h.d.DB.QueryRowContext(ctx, `SELECT c.id,c.name,c.display_name,c.mattermost_channel_id,c.mattermost_team_id,COALESCE(t.display_name,''),c.agent_id,COALESCE(c.internal_note,c.purpose),c.header,c.visibility,c.is_active,c.members,c.created_at,c.updated_at,c.sync_status,c.last_seen_at,c.last_sync_error,c.last_sync_attempt_at FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.id=$1`, id)
	return scanChannel(row)
}
func scanChannel(row interface{ Scan(...any) error }) (gin.H, error) {
	var id, teamID int64
	var name, display, remote, teamDisplay, visibility string
	var agent sql.NullInt64
	var purpose, header, members sql.NullString
	var active bool
	var created, updated time.Time
	var syncStatus string
	var lastSeenAt, lastSyncAttemptAt nullableTime
	var lastSyncError sql.NullString
	err := row.Scan(&id, &name, &display, &remote, &teamID, &teamDisplay, &agent, &purpose, &header, &visibility, &active, &members, &created, &updated, &syncStatus, &lastSeenAt, &lastSyncError, &lastSyncAttemptAt)
	return gin.H{"id": id, "name": name, "display_name": display, "mattermost_channel_id": remote, "mattermost_team_id": teamID, "team_display_name": teamDisplay, "agent_id": nullableInt(agent), "internal_note": nullable(purpose), "purpose": nullable(purpose), "header": nullable(header), "visibility": visibility, "is_active": active, "members": nullable(members), "created_at": created, "updated_at": updated, "sync_status": syncStatus, "last_seen_at": lastSeenAt.Value(), "last_sync_error": nullable(lastSyncError), "last_sync_attempt_at": lastSyncAttemptAt.Value()}, err
}
func nullableInt(value sql.NullInt64) any {
	if value.Valid {
		return value.Int64
	}
	return nil
}
