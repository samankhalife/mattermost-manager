package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/analytics"
)

func analyticsFilter(c *gin.Context) (analytics.Filter, error) {
	return parseAnalyticsFilter(c, false)
}

func analyticsGroupedFilter(c *gin.Context) (analytics.Filter, error) {
	return parseAnalyticsFilter(c, true)
}

func parseAnalyticsFilter(c *gin.Context, grouped bool) (analytics.Filter, error) {
	filter := analytics.Filter{
		Preset:    analytics.Preset(strings.TrimSpace(c.DefaultQuery("preset", string(analytics.PresetMonthly)))),
		Timezone:  strings.TrimSpace(c.DefaultQuery("timezone", "UTC")),
		Scope:     analytics.Scope(strings.TrimSpace(c.DefaultQuery("scope", string(analytics.ScopeTotal)))),
		ScopeID:   strings.TrimSpace(c.Query("scope_id")),
		Page:      positiveInt(c.Query("page"), 1),
		PageSize:  positiveInt(c.Query("per_page"), 50),
		Compare:   c.Query("compare") == "previous_period" || c.Query("compare") == "true",
		Lifecycle: analytics.Lifecycle(strings.TrimSpace(c.DefaultQuery("lifecycle", string(analytics.LifecycleCurrent)))),
	}
	if filter.Preset == analytics.PresetCustom {
		var err error
		if filter.From, err = time.Parse(time.RFC3339, strings.TrimSpace(c.Query("from"))); err != nil {
			return filter, errors.New("from must be RFC3339 for a custom analytics range")
		}
		if filter.To, err = time.Parse(time.RFC3339, strings.TrimSpace(c.Query("to"))); err != nil {
			return filter, errors.New("to must be RFC3339 for a custom analytics range")
		}
	}
	if grouped && filter.Scope != analytics.ScopeTotal && filter.ScopeID == "" {
		originalScope := filter.Scope
		filter.Scope = analytics.ScopeTotal
		resolved, err := filter.Resolve(time.Now().UTC())
		if err != nil {
			return filter, err
		}
		resolved.Filter.Scope = originalScope
		return resolved.Filter, nil
	}
	resolved, err := filter.Resolve(time.Now().UTC())
	if err != nil {
		return filter, err
	}
	return resolved.Filter, nil
}

func (h handler) analyticsService(c *gin.Context, permission string) (*analytics.Service, bool) {
	if !h.requireSection(c, permission) {
		return nil, false
	}
	if h.d.Analytics == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "analytics unavailable"})
		return nil, false
	}
	return h.d.Analytics, true
}

func requireAnalyticsUserScope(c *gin.Context, filter analytics.Filter) bool {
	if filter.Scope != analytics.ScopeUser {
		return true
	}
	principal, ok := requestPrincipal(c.Request)
	if ok && principal.HasPermission("analytics.user-data.view") {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
	return false
}

func analyticsBadRequest(c *gin.Context, err error) {
	c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
}
func analyticsFailure(c *gin.Context, err error) {
	slog.Error("analytics query failed", "error", err, "path", c.Request.URL.Path, "query", c.Request.URL.RawQuery)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "analytics resource not found"})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"message": "analytics query failed"})
}

func (h handler) analyticsOptions(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.overview.view")
	if !ok {
		return
	}
	scope := analytics.Scope(strings.TrimSpace(c.Query("scope")))
	if scope == analytics.ScopeUser && !requireAnalyticsUserScope(c, analytics.Filter{Scope: scope}) {
		return
	}
	items, err := service.Options(c.Request.Context(), scope, c.Query("search"), positiveInt(c.Query("limit"), 50))
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (h handler) analyticsOverview(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.overview.view")
	if !ok {
		return
	}
	filter, err := analyticsFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	value, err := service.Overview(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h handler) analyticsPerformance(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.performance.view")
	if !ok {
		return
	}
	filter, err := analyticsFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	value, err := service.Performance(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h handler) analyticsTimeseries(c *gin.Context) {
	permission := "analytics.performance.view"
	if strings.HasPrefix(c.FullPath(), "/api/v1/analytics/user-insights") {
		permission = "analytics.ratings.view"
	}
	service, ok := h.analyticsService(c, permission)
	if !ok {
		return
	}
	filter, err := analyticsFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	points, freshness, err := service.Timeseries(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": points, "freshness": freshness, "granularity": freshness.Granularity, "timezone": freshness.Timezone})
}

func (h handler) analyticsRankings(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.performance.view")
	if !ok {
		return
	}
	filter, err := analyticsGroupedFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	items, err := service.Rankings(c.Request.Context(), filter, positiveInt(c.Query("minimum_samples"), analytics.DefaultMinimumSamples))
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": items})
}

func (h handler) analyticsStatus(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.performance.view")
	if !ok {
		return
	}
	filter, err := analyticsGroupedFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	items, err := service.Status(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": items})
}

func (h handler) analyticsUserInsights(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.ratings.view")
	if !ok {
		return
	}
	filter, err := analyticsGroupedFilter(c)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	items, err := service.UserInsights(c.Request.Context(), filter)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": items})
}

func (h handler) createAnalyticsExport(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.export")
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	var input struct {
		ReportType string    `json:"report_type"`
		Format     string    `json:"format"`
		Preset     string    `json:"preset"`
		From       time.Time `json:"from"`
		To         time.Time `json:"to"`
		Timezone   string    `json:"timezone"`
		Scope      string    `json:"scope"`
		ScopeID    string    `json:"scope_id"`
		Compare    bool      `json:"compare"`
		Lifecycle  string    `json:"lifecycle"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid export request"})
		return
	}
	filter := analytics.Filter{Preset: analytics.Preset(input.Preset), From: input.From, To: input.To, Timezone: input.Timezone, Scope: analytics.Scope(input.Scope), ScopeID: input.ScopeID, Compare: input.Compare, Lifecycle: analytics.Lifecycle(input.Lifecycle)}
	if input.ReportType == "overview" {
		filter.Lifecycle = analytics.LifecycleCurrent
	}
	if _, err := filter.Resolve(time.Now().UTC()); err != nil {
		analyticsBadRequest(c, err)
		return
	}
	if !requireAnalyticsUserScope(c, filter) {
		return
	}
	job, err := service.CreateExport(c.Request.Context(), principal.AgentID, input.ReportType, input.Format, filter)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusAccepted, job)
}

func (h handler) analyticsExport(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.export")
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid export id"})
		return
	}
	job, err := service.Export(c.Request.Context(), principal.AgentID, id)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, job)
}

func (h handler) downloadAnalyticsExport(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.export")
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid export id"})
		return
	}
	job, err := service.Export(c.Request.Context(), principal.AgentID, id)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	if job.Status != "completed" || job.FilePath == "" {
		c.JSON(http.StatusConflict, gin.H{"message": "analytics export is not ready"})
		return
	}
	if _, err := os.Stat(job.FilePath); err != nil {
		c.JSON(http.StatusGone, gin.H{"message": "analytics export file is unavailable"})
		return
	}
	name := fmt.Sprintf("analytics-%s-%d.%s", job.ReportType, job.ID, job.Format)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	c.File(filepath.Clean(job.FilePath))
}

func (h handler) analyticsSLA(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.manage")
	if !ok {
		return
	}
	value, err := service.ActiveSLA(c.Request.Context())
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h handler) updateAnalyticsSLA(c *gin.Context) {
	service, ok := h.analyticsService(c, "analytics.manage")
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	var input struct {
		Name                    string `json:"name"`
		FirstReplyTargetSeconds int64  `json:"first_reply_target_seconds"`
		ResolutionTargetSeconds int64  `json:"resolution_target_seconds"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.FirstReplyTargetSeconds < 1 || input.ResolutionTargetSeconds < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "positive SLA targets are required"})
		return
	}
	value, err := service.SetGlobalSLA(c.Request.Context(), principal.AgentID, input.Name, time.Duration(input.FirstReplyTargetSeconds)*time.Second, time.Duration(input.ResolutionTargetSeconds)*time.Second)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}
