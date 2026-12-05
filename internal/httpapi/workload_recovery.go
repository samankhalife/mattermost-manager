package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/workloadrecovery"
)

func (h handler) recoveryService(c *gin.Context, permission string) (*workloadrecovery.Service, bool) {
	if !h.requireSection(c, permission) {
		return nil, false
	}
	service, err := workloadrecovery.New(h.d.DB)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "workload recovery unavailable"})
		return nil, false
	}
	return service, true
}
func parseSource(value string) (workloadrecovery.Source, error) {
	source := workloadrecovery.Source(strings.TrimSpace(value))
	if source != workloadrecovery.ProcessorEvent && source != workloadrecovery.WorkerJob {
		return "", errors.New("invalid workload source")
	}
	return source, nil
}
func (h handler) listWorkloads(c *gin.Context) {
	s, ok := h.recoveryService(c, "settings.system-health.recovery.view")
	if !ok {
		return
	}
	source, err := parseSource(c.Query("source"))
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	page := positiveInt(c.Query("page"), 1)
	per := positiveInt(c.Query("per_page"), 25)
	if c.Query("status") == "recovered" {
		result, err := s.ListRecoveries(c.Request.Context(), source, page, per)
		if err != nil {
			c.JSON(500, gin.H{"message": "recovery history unavailable"})
			return
		}
		pages := (result.Total + result.PerPage - 1) / result.PerPage
		c.JSON(200, gin.H{"data": result.Data, "mode": "recovered", "meta": gin.H{"page": result.Page, "per_page": result.PerPage, "total": result.Total, "total_pages": pages}})
		return
	}
	result, err := s.List(c.Request.Context(), workloadrecovery.ListInput{Source: source, Status: c.Query("status"), Type: c.Query("type"), Page: page, PerPage: per})
	if err != nil {
		if strings.Contains(err.Error(), "invalid") {
			c.JSON(422, gin.H{"message": err.Error()})
		} else {
			c.JSON(500, gin.H{"message": "workloads unavailable"})
		}
		return
	}
	pages := (result.Total + result.PerPage - 1) / result.PerPage
	c.JSON(200, gin.H{"data": result.Data, "mode": "workloads", "meta": gin.H{"page": result.Page, "per_page": result.PerPage, "total": result.Total, "total_pages": pages}})
}
func (h handler) workloadDetail(c *gin.Context) {
	s, ok := h.recoveryService(c, "settings.system-health.recovery.view")
	if !ok {
		return
	}
	source, err := parseSource(c.Param("source"))
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	id, e := strconv.ParseInt(c.Param("id"), 10, 64)
	if e != nil || id < 1 {
		c.JSON(422, gin.H{"message": "invalid workload id"})
		return
	}
	principal, _ := requestPrincipal(c.Request)
	detail, err := s.Get(c.Request.Context(), source, id, principal.HasPermission("settings.system-health.recovery.payload"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(404, gin.H{"message": "workload not found"})
		} else {
			c.JSON(500, gin.H{"message": "workload unavailable"})
		}
		return
	}
	c.JSON(200, gin.H{"data": detail})
}
func (h handler) workloadAction(c *gin.Context) {
	s, ok := h.recoveryService(c, "settings.system-health.recovery.manage")
	if !ok {
		return
	}
	source, err := parseSource(c.Param("source"))
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	id, e := strconv.ParseInt(c.Param("id"), 10, 64)
	if e != nil || id < 1 {
		c.JSON(422, gin.H{"message": "invalid workload id"})
		return
	}
	var input workloadrecovery.ActionInput
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(422, gin.H{"message": "invalid action payload"})
		return
	}
	principal, _ := requestPrincipal(c.Request)
	result, err := s.Apply(c.Request.Context(), principal.AgentID, source, id, input)
	if err != nil {
		status := 500
		if errors.Is(err, workloadrecovery.ErrForbidden) || errors.Is(err, workloadrecovery.ErrConflict) {
			status = 409
		}
		if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "invalid") {
			status = 422
		}
		c.JSON(status, gin.H{"message": err.Error(), "data": result})
		return
	}
	c.JSON(200, gin.H{"data": result})
}
func (h handler) bulkWorkloadAction(c *gin.Context) {
	s, ok := h.recoveryService(c, "settings.system-health.recovery.manage")
	if !ok {
		return
	}
	var input workloadrecovery.BulkInput
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(422, gin.H{"message": "invalid bulk action payload"})
		return
	}
	principal, _ := requestPrincipal(c.Request)
	result, err := s.Bulk(c.Request.Context(), principal.AgentID, input)
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(200, gin.H{"data": result})
}
