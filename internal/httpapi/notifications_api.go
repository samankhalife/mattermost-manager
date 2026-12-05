package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/repository"
)

func (h handler) authorizedNotifier(r *http.Request) bool {
	return h.hasSectionPermission(r, "operations.notifier.view")
}
func (h handler) manageNotifier(r *http.Request) bool {
	return h.hasSectionPermission(r, "operations.notifier.manage")
}
func (h handler) listNotificationsAPI(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	items, err := h.d.Notifications.ListNotifications(c.Request.Context(), repository.NotificationFilter{UnreadOnly: c.Query("unread_only") == "true", ChannelID: c.Query("channel_id"), TeamID: c.Query("team_id"), Limit: limit})
	if err != nil {
		c.JSON(500, gin.H{"message": "notifications unavailable"})
		return
	}
	c.JSON(200, gin.H{"data": items, "meta": gin.H{"total": len(items)}})
}
func (h handler) notificationStatsAPI(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var total, unread, archived, acknowledged int
	queries := []struct {
		target *int
		query  string
	}{{&total, `SELECT COUNT(*) FROM channel_notifications`}, {&unread, `SELECT COUNT(*) FROM channel_notifications WHERE is_read=FALSE`}, {&archived, `SELECT COUNT(*) FROM channel_notifications WHERE is_archived=TRUE`}, {&acknowledged, `SELECT COUNT(*) FROM channel_notifications WHERE acknowledged_by IS NOT NULL`}}
	for _, item := range queries {
		_ = h.d.DB.QueryRowContext(c.Request.Context(), item.query).Scan(item.target)
	}
	c.JSON(200, gin.H{"total": total, "unread": unread, "archived": archived, "acknowledged": acknowledged, "pending": total - archived - acknowledged})
}
func (h handler) markNotificationAPI(c *gin.Context) {
	if !h.manageNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	if err = h.d.Notifications.MarkRead(c.Request.Context(), id); err != nil {
		c.JSON(404, gin.H{"message": "notification not found"})
		return
	}
	c.JSON(200, gin.H{"status": "success"})
}
func (h handler) markAllNotificationsAPI(c *gin.Context) {
	if !h.manageNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var channel, team *string
	if value := c.Query("channel_id"); value != "" {
		channel = &value
	}
	if value := c.Query("team_id"); value != "" {
		team = &value
	}
	count, err := h.d.Notifications.MarkAllRead(c.Request.Context(), channel, team)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not update notifications"})
		return
	}
	c.JSON(200, gin.H{"status": "success", "count": count})
}
