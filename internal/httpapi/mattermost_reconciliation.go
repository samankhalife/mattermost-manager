package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func (h handler) reconcileMattermost(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.hasSectionPermission(c.Request, "catalog.teams.manage") && !h.hasSectionPermission(c.Request, "catalog.channels.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.MattermostReconciler == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost reconciliation is unavailable"})
		return
	}
	result, err := h.d.MattermostReconciler.Reconcile(c.Request.Context())
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "discover Mattermost") {
			status = http.StatusBadGateway
		}
		c.JSON(status, gin.H{"message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": result})
}
