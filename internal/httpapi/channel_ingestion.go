package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

// ErrChannelIngestionNotFound lets an ingestion implementation identify a channel
// that cannot be enabled or disabled.
var ErrChannelIngestionNotFound = errors.New("channel ingestion not found")

// ErrRealtimeIngestionPrerequisite describes an operator-fixable activation conflict.
type ErrRealtimeIngestionPrerequisite struct {
	Message string
}

func (e ErrRealtimeIngestionPrerequisite) Error() string { return e.Message }

// ChannelIngestionCatalogQuery is the bounded filter set exposed by the catalog API.
type ChannelIngestionCatalogQuery struct {
	Page       int
	PerPage    int
	Search     string
	Team       string
	Visibility string
	Membership string
}

// ChannelIngestionChannel is a catalog channel and its ingestion state.
type ChannelIngestionChannel struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	DisplayName       string     `json:"display_name,omitempty"`
	TeamID            string     `json:"team_id,omitempty"`
	TeamName          string     `json:"team_name,omitempty"`
	Visibility        string     `json:"visibility,omitempty"`
	Enabled           bool       `json:"enabled"`
	Membership        string     `json:"membership,omitempty"`
	MembershipChecked *time.Time `json:"membership_checked_at,omitempty"`
	MembershipError   string     `json:"membership_error,omitempty"`
}

// ChannelIngestionCatalog is one page of the ingestion catalog.
type ChannelIngestionCatalog struct {
	Channels []ChannelIngestionChannel
	Total    int
}

// ChannelIngestionRefresh records the result of asking the ingestion service to
// refresh its channel catalog.
type ChannelIngestionRefresh struct {
	RefreshedAt time.Time `json:"refreshed_at"`
}

// ChannelIngestionStatus is intentionally extensible: implementations may return
// their worker status as Data without coupling the HTTP package to worker internals.
type ChannelIngestionStatus struct {
	Status string `json:"status"`
	Data   any    `json:"data,omitempty"`
}

// ChannelIngestionService is the narrow integration point for the Channels
// ingestion application service. It is defined here until the ingestion package
// exposes its HTTP-facing service contract.
type ChannelIngestionService interface {
	Catalog(context.Context, ChannelIngestionCatalogQuery) (ChannelIngestionCatalog, error)
	SetChannelEnabled(context.Context, string, bool) (ChannelIngestionChannel, error)
	Refresh(context.Context) (ChannelIngestionRefresh, error)
	Status(context.Context) (ChannelIngestionStatus, error)
	GlobalStatus(context.Context) (any, error)
	SetGlobalEnabled(context.Context, bool) (any, error)
}

func (h handler) channelIngestionCatalog(c *gin.Context) {
	if !h.requireSection(c, "catalog.channels.view") {
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	page, perPage, ok := parseListPage(c)
	if !ok {
		return
	}
	visibility := strings.TrimSpace(c.Query("visibility"))
	if visibility != "" && !mattermost.ValidChannelVisibility(visibility) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "visibility must be public or private"})
		return
	}
	catalog, err := service.Catalog(c.Request.Context(), ChannelIngestionCatalogQuery{
		Page:       page,
		PerPage:    perPage,
		Search:     strings.TrimSpace(c.Query("search")),
		Team:       strings.TrimSpace(firstQuery(c, "team", "team_id")),
		Visibility: visibility,
		Membership: strings.TrimSpace(c.Query("membership")),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "channel ingestion catalog unavailable"})
		return
	}
	channels := catalog.Channels
	if channels == nil {
		channels = []ChannelIngestionChannel{}
	}
	c.JSON(http.StatusOK, gin.H{"data": channels, "meta": newPageMeta(page, perPage, catalog.Total, len(channels))})
}

func (h handler) setChannelIngestion(c *gin.Context) {
	if !h.requireSection(c, "catalog.channels.manage") {
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if c.ShouldBindJSON(&input) != nil || input.Enabled == nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "validation failed", "errors": gin.H{"enabled": []string{"enabled is required and must be a boolean"}}})
		return
	}
	channelID := strings.TrimSpace(c.Param("channelId"))
	if channelID == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid channel id"})
		return
	}
	channel, err := service.SetChannelEnabled(c.Request.Context(), channelID, *input.Enabled)
	if errors.Is(err, ErrChannelIngestionNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "channel not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update channel ingestion"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": channel})
}

func (h handler) refreshChannelIngestion(c *gin.Context) {
	if !h.requireSection(c, "catalog.channels.manage") {
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	refresh, err := service.Refresh(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not refresh channel ingestion"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": refresh})
}

func (h handler) realtimeIngestionSetting(c *gin.Context) {
	if !h.requireSection(c, "settings.realtime-ingestion.view") {
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	status, err := service.GlobalStatus(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "realtime ingestion status unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status})
}

func (h handler) setRealtimeIngestionSetting(c *gin.Context) {
	if !h.requireSection(c, "settings.realtime-ingestion.manage") {
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if c.ShouldBindJSON(&input) != nil || input.Enabled == nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "validation failed", "errors": gin.H{"enabled": []string{"enabled is required and must be a boolean"}}})
		return
	}
	status, err := service.SetGlobalEnabled(c.Request.Context(), *input.Enabled)
	var prerequisite ErrRealtimeIngestionPrerequisite
	if errors.As(err, &prerequisite) {
		c.JSON(http.StatusConflict, gin.H{"message": prerequisite.Message})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update realtime ingestion"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status})
}

func (h handler) channelIngestionStatus(c *gin.Context) {
	if !h.requireSection(c, "catalog.channels.view") {
		return
	}
	service, ok := h.channelIngestionService(c)
	if !ok {
		return
	}
	status, err := service.Status(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "channel ingestion status unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status})
}

func (h handler) channelIngestionService(c *gin.Context) (ChannelIngestionService, bool) {
	if h.d.ChannelIngestion != nil {
		return h.d.ChannelIngestion, true
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{"message": "channel ingestion service unavailable"})
	return nil, false
}

func firstQuery(c *gin.Context, names ...string) string {
	for _, name := range names {
		if value := c.Query(name); value != "" {
			return value
		}
	}
	return ""
}
