package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/runtimehealth"
)

// runtimeHealth returns authenticated operational diagnostics for all backend processes.
func (h handler) runtimeHealth(c *gin.Context) {
	if !h.requireSection(c, "settings.system-health.view") {
		return
	}
	snapshot, err := runtimehealth.Inspect(c.Request.Context(), h.d.DB, time.Now().UTC(), runtimehealth.DefaultThresholds())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "runtime health unavailable"})
		return
	}
	c.JSON(http.StatusOK, snapshot)
}
