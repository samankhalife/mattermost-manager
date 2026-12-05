package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

func (h handler) refreshAnalytics(c *gin.Context) {
	if !h.requireSection(c, "analytics.performance.view") {
		return
	}
	if h.d.Queue == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "analytics refresh unavailable"})
		return
	}

	key := fmt.Sprintf("analytics:refresh:manual:%s", time.Now().UTC().Truncate(time.Minute).Format("20060102T1504"))
	payload := struct {
		BatchSize int `json:"batch_size"`
	}{BatchSize: 2000}
	if err := h.d.Queue.Enqueue(c.Request.Context(), "analytics_refresh_facts", key, payload, 8); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "unable to queue analytics refresh"})
		return
	}

	var id int64
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT id FROM go_outbox_jobs WHERE idempotency_key=$1`, key).Scan(&id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "unable to read analytics refresh status"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"id": id, "status": "queued"})
}

func (h handler) analyticsRefreshStatus(c *gin.Context) {
	if !h.requireSection(c, "analytics.performance.view") {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid refresh id"})
		return
	}

	var status, lastError string
	err = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT status,COALESCE(last_error,'') FROM go_outbox_jobs WHERE id=$1 AND job_type='analytics_refresh_facts'`, id).Scan(&status, &lastError)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "analytics refresh not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "unable to read analytics refresh status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "status": status, "last_error": lastError})
}
