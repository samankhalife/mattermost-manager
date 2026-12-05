package httpapi

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/incidents"
	"strconv"
	"strings"

	"github.com/samankhalife/mattermost-manager/internal/broadcast"
)

func (h handler) incidentService(c *gin.Context, permission string) (*incidents.Service, bool) {
	if !h.requireSection(c, permission) {
		return nil, false
	}
	if h.d.Incidents == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "incidents unavailable"})
		return nil, false
	}
	return h.d.Incidents, true
}
func (h handler) listIncidentSources(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.broadcasts.view")
	if !ok {
		return
	}
	v, e := s.ListSources(c.Request.Context())
	if e != nil {
		c.JSON(500, gin.H{"message": "unable to list incident sources"})
		return
	}
	c.JSON(200, gin.H{"data": v})
}
func (h handler) createIncidentSource(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.settings.manage")
	if !ok {
		return
	}
	var in incidents.SourceInput
	if c.ShouldBindJSON(&in) != nil {
		c.JSON(400, gin.H{"message": "invalid incident source"})
		return
	}
	v, e := s.CreateSource(c.Request.Context(), in, principalID(c))
	if e != nil {
		c.JSON(422, gin.H{"message": e.Error()})
		return
	}
	c.JSON(201, v)
}
func (h handler) updateIncidentSource(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.settings.manage")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var in incidents.SourceInput
	if c.ShouldBindJSON(&in) != nil {
		c.JSON(400, gin.H{"message": "invalid incident source"})
		return
	}
	v, e := s.UpdateSource(c.Request.Context(), id, in, principalID(c))
	if e != nil {
		c.JSON(422, gin.H{"message": e.Error()})
		return
	}
	c.JSON(200, v)
}
func (h handler) syncIncidentSource(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.settings.manage")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	v, e := s.Sync(c.Request.Context(), id)
	if e != nil {
		c.JSON(502, gin.H{"message": e.Error()})
		return
	}
	c.JSON(200, v)
}
func (h handler) listIncidents(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.broadcasts.view")
	if !ok {
		return
	}
	v, e := s.Incidents(c.Request.Context())
	if e != nil {
		c.JSON(500, gin.H{"message": "unable to list incidents"})
		return
	}
	c.JSON(200, gin.H{"data": v})
}
func (h handler) getIncident(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.broadcasts.view")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	v, e := s.Incident(c.Request.Context(), id)
	if e != nil {
		c.JSON(404, gin.H{"message": "incident not found"})
		return
	}
	c.JSON(200, v)
}
func (h handler) listIncidentUpdates(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.broadcasts.view")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	v, e := s.Updates(c.Request.Context(), id)
	if e != nil {
		c.JSON(500, gin.H{"message": "unable to list incident updates"})
		return
	}
	c.JSON(200, gin.H{"data": v})
}
func (h handler) createIncidentBroadcast(c *gin.Context) {
	if !h.hasSectionPermission(c.Request, "broadcasts.broadcasts.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	incidentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid incident ID"})
		return
	}
	var input struct {
		ChannelName string  `json:"channel_name"`
		Title       string  `json:"title"`
		Message     string  `json:"message"`
		ProductIDs  []int64 `json:"product_ids"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"message": "invalid request"})
		return
	}
	item, queued, err := h.broadcastService().CreateIncidentPublication(c.Request.Context(), principalID(c), incidentID, broadcast.IncidentPublicationInput{ChannelName: input.ChannelName, Title: input.Title, Message: input.Message, ProductIDs: input.ProductIDs})
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(201, gin.H{"data": item, "queued": queued})
}

func (h handler) publishIncidentUpdate(c *gin.Context) {
	if !h.hasSectionPermission(c.Request, "broadcasts.broadcasts.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	incidentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid incident ID"})
		return
	}
	var input struct {
		IncidentUpdateID int64  `json:"incident_update_id"`
		Message          string `json:"message"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"message": "invalid request"})
		return
	}
	item, queued, err := h.broadcastService().PublishIncidentUpdate(c.Request.Context(), principalID(c), incidentID, broadcast.IncidentUpdateInput{IncidentUpdateID: input.IncidentUpdateID, Message: input.Message})
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(201, gin.H{"data": item, "queued": queued})
}

func (h handler) publishIncidentCustomUpdate(c *gin.Context) {
	if !h.hasSectionPermission(c.Request, "broadcasts.broadcasts.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	incidentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid incident ID"})
		return
	}
	var input struct {
		CommandKey string `json:"command_key"`
		Message    string `json:"message"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"message": "invalid request"})
		return
	}
	item, queued, err := h.broadcastService().PublishIncidentCustomUpdate(c.Request.Context(), principalID(c), incidentID, broadcast.IncidentCustomUpdateInput{CommandKey: input.CommandKey, Message: input.Message})
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(201, gin.H{"data": item, "queued": queued})
}

func (h handler) incidentPublication(c *gin.Context) {
	if !h.hasSectionPermission(c.Request, "broadcasts.broadcasts.view") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	incidentID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid incident ID"})
		return
	}
	var id int64
	err = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT id FROM broadcasts WHERE kind='incident' AND incident_id=$1`, incidentID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(200, gin.H{"data": nil})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"message": "publication unavailable"})
		return
	}
	item, err := h.broadcastService().ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(500, gin.H{"message": "publication unavailable"})
		return
	}
	deliveries, _ := h.broadcastService().Deliveries(c.Request.Context(), id)
	baseURL := h.notifierMattermostBaseURL(c.Request.Context(), c.Request)
	targets := make([]gin.H, 0, len(deliveries))
	for _, delivery := range deliveries {
		rootPostID := delivery.RootPostID
		if rootPostID == "" {
			rootPostID = delivery.RemotePostID
		}
		targets = append(targets, gin.H{
			"team_id":               delivery.TeamID,
			"team_name":             delivery.TeamName,
			"channel_id":            delivery.ChannelID,
			"mattermost_channel_id": delivery.MattermostChannelID,
			"channel_name":          delivery.ChannelName,
			"status":                delivery.Status,
			"root_post_id":          rootPostID,
			"thread_url":            notifierThreadURL(baseURL, delivery.TeamName, rootPostID),
		})
	}
	updates := []gin.H{}
	rows, rowsErr := h.d.DB.QueryContext(c.Request.Context(), `SELECT incident_update_id,status,updated_at FROM broadcasts WHERE kind='incident_update' AND parent_broadcast_id=$1 ORDER BY id`, id)
	if rowsErr == nil {
		defer rows.Close()
		for rows.Next() {
			var updateID int64
			var status string
			var updatedAt sql.NullTime
			if rows.Scan(&updateID, &status, &updatedAt) == nil {
				publicationStatus := status
				if status == "completed" {
					publicationStatus = "published"
				}
				updates = append(updates, gin.H{"incident_update_id": updateID, "status": publicationStatus, "published_at": nullableTimeValue(updatedAt)})
			}
		}
	}
	c.JSON(200, gin.H{"data": gin.H{
		"id":           item.ID,
		"incident_id":  incidentID,
		"broadcast_id": item.ID,
		"status":       item.Status,
		"target_count": item.TargetCount,
		"targets":      targets,
		"updates":      updates,
	}})
}

func (h handler) refreshIncident(c *gin.Context) {
	s, ok := h.incidentService(c, "broadcasts.settings.manage")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	sourceID := id
	source, _ := s.Source(c.Request.Context(), sourceID)
	if strings.TrimSpace(source.BaseURL) == "" {
		c.JSON(404, gin.H{"message": "incident source not found"})
		return
	}
	v, e := s.Sync(c.Request.Context(), sourceID)
	if e != nil {
		c.JSON(502, gin.H{"message": e.Error()})
		return
	}
	c.JSON(200, v)
}
