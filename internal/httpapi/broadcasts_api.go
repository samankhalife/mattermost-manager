package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/broadcast"
)

func (h handler) authorizedBroadcast(r *http.Request) (browserPrincipal, bool) {
	principal, ok := h.browserPrincipal(r)
	return principal, ok && h.hasSectionPermission(r, "broadcasts.broadcasts.view")
}
func (h handler) manageBroadcast(r *http.Request) (browserPrincipal, bool) {
	principal, ok := h.browserPrincipal(r)
	return principal, ok && h.hasSectionPermission(r, "broadcasts.broadcasts.manage")
}
func (h handler) listBroadcastsAPI(c *gin.Context) {
	if _, ok := h.authorizedBroadcast(c.Request); !ok {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	items, err := h.broadcastService().List(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"message": "broadcasts unavailable"})
		return
	}
	c.JSON(200, gin.H{"data": items, "meta": gin.H{"total": len(items)}})
}
func (h handler) createBroadcastAPI(c *gin.Context) {
	p, ok := h.manageBroadcast(c.Request)
	if !ok {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	var input struct {
		ChannelName string  `json:"channel_name"`
		Title       string  `json:"title"`
		Message     string  `json:"message"`
		TargetMode  string  `json:"target_mode"`
		TeamIDs     []int64 `json:"team_ids"`
		ProductIDs  []int64 `json:"product_ids"`
		ChannelIDs  []int64 `json:"channel_ids"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"message": "invalid request"})
		return
	}
	item, queued, err := h.broadcastService().CreateTargeted(c.Request.Context(), p.AgentID, broadcast.CreateInput{ChannelName: input.ChannelName, Title: input.Title, Message: input.Message, TargetMode: input.TargetMode, TeamIDs: input.TeamIDs, ProductIDs: input.ProductIDs, ChannelIDs: input.ChannelIDs})
	if err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(201, gin.H{"data": item, "queued": queued})
}
func (h handler) getBroadcastAPI(c *gin.Context) {
	if _, ok := h.authorizedBroadcast(c.Request); !ok {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	item, err := h.broadcastService().ByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(404, gin.H{"message": "broadcast not found"})
		return
	}
	deliveries, _ := h.broadcastService().Deliveries(c.Request.Context(), id)
	c.JSON(200, gin.H{"data": item, "deliveries": deliveries})
}
func (h handler) broadcastActionAPI(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := h.authorizedBroadcast(c.Request); !ok {
			c.JSON(403, gin.H{"message": "forbidden"})
			return
		}
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(422, gin.H{"message": "invalid id"})
			return
		}
		service := h.broadcastService()
		var count int
		switch action {
		case "enqueue":
			count, err = service.Enqueue(c.Request.Context(), id)
		case "replay":
			count, err = service.Replay(c.Request.Context(), id)
		default:
			count, err = service.RetryFailed(c.Request.Context(), id)
		}
		if err != nil {
			c.JSON(500, gin.H{"message": "broadcast operation failed"})
			return
		}
		c.JSON(202, gin.H{"queued": count})
	}
}
