package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/analytics"
)

func (h handler) analyticsOperationsSummary(c *gin.Context) {
	service, filter, ok := h.operationsAnalyticsRequest(c, "analytics.overview.view")
	if !ok {
		return
	}
	value, err := service.OperationsSummary(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h handler) analyticsOperationsTimeseries(c *gin.Context) {
	service, filter, ok := h.operationsAnalyticsRequest(c, "analytics.overview.view")
	if !ok {
		return
	}
	items, freshness, err := service.OperationsTimeseries(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": items, "freshness": freshness})
}

func (h handler) analyticsOperationsAttention(c *gin.Context) {
	service, filter, ok := h.operationsAnalyticsRequest(c, "analytics.overview.view")
	if !ok {
		return
	}
	items, freshness, err := service.Attention(c.Request.Context(), filter, positiveInt(c.Query("limit"), 10))
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "data": items, "freshness": freshness})
}

func (h handler) analyticsOperationsBreakdown(c *gin.Context) {
	service, filter, ok := h.operationsAnalyticsRequest(c, "analytics.performance.view")
	if !ok {
		return
	}
	dimension := analytics.Scope(strings.TrimSpace(c.DefaultQuery("dimension", string(analytics.ScopeTeam))))
	minimum := positiveInt(c.Query("minimum_samples"), 1)
	limit := positiveInt(c.Query("limit"), 50)
	page := positiveInt(c.Query("page"), 1)
	items, freshness, err := service.Breakdown(c.Request.Context(), filter, dimension, minimum, limit, (page-1)*limit)
	if err != nil {
		analyticsBadRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"filter": filter, "dimension": dimension, "data": items, "freshness": freshness, "meta": gin.H{"page": page, "limit": minInt(limit, 100)}})
}

func (h handler) analyticsOperationsCSAT(c *gin.Context) {
	service, filter, ok := h.operationsAnalyticsRequest(c, "analytics.ratings.view")
	if !ok {
		return
	}
	value, err := service.CSATSummary(c.Request.Context(), filter)
	if err != nil {
		analyticsFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h handler) operationsAnalyticsRequest(c *gin.Context, permission string) (*analytics.Service, analytics.Filter, bool) {
	service, ok := h.analyticsService(c, permission)
	if !ok {
		return nil, analytics.Filter{}, false
	}
	filter, err := analyticsFilter(c)
	filter.Lifecycle = analytics.LifecycleCurrent
	if err != nil {
		analyticsBadRequest(c, err)
		return nil, filter, false
	}
	if !requireAnalyticsUserScope(c, filter) {
		return nil, filter, false
	}
	return service, filter, true
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}
