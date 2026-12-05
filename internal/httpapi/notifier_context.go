package httpapi

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func notifierContextID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return 0, false
	}
	return id, true
}

func (h handler) notifierContext(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, ok := notifierContextID(c)
	if !ok {
		return
	}

	var postID, channelID, message string
	var teamID, userID, teamName nullableStringScan
	var customerPosts int
	var firstReplySeconds, resolutionSeconds sql.NullInt64
	err := h.d.DB.QueryRowContext(c.Request.Context(), `
WITH notification AS (
 SELECT n.*,COALESCE(n.posted_at,n.created_at,CURRENT_TIMESTAMP) fallback_opened
 FROM channel_notifications n WHERE n.id=$1 AND n.merged_into_notification_id IS NULL
),members AS (
 SELECT id,mattermost_post_id FROM channel_notifications WHERE id=$1 OR merged_into_notification_id=$1
),messages AS (
 SELECT m.*,a.id managed_agent_id,to_timestamp(m.create_at_ms::double precision/1000) message_at
 FROM notifier_messages m
 LEFT JOIN agents a ON a.mattermost_user_id=m.mattermost_user_id AND a.status='active'
 JOIN members member ON COALESCE(NULLIF(m.root_post_id,''),m.mattermost_post_id)=member.mattermost_post_id
 WHERE m.is_deleted=FALSE
),first_customer AS (
 SELECT message_at FROM messages WHERE managed_agent_id IS NULL ORDER BY create_at_ms,mattermost_post_id LIMIT 1
),first_reply AS (
 SELECT m.message_at FROM messages m,first_customer c
 WHERE m.managed_agent_id IS NOT NULL AND m.message_at>=c.message_at
 ORDER BY m.create_at_ms,mattermost_post_id LIMIT 1
)
SELECT n.mattermost_post_id,n.mattermost_channel_id,n.mattermost_team_id,n.mattermost_user_id,
       n.message,n.team_name,
       (SELECT COUNT(*) FROM processed_customer_posts cp JOIN members member ON member.id=cp.channel_notification_id),
       CASE WHEN r.message_at IS NULL OR c.message_at IS NULL THEN NULL
            ELSE GREATEST(0,CEIL(EXTRACT(EPOCH FROM(r.message_at-c.message_at)))::bigint) END,
       CASE WHEN n.closed_at IS NULL THEN NULL
            ELSE GREATEST(0,CEIL(EXTRACT(EPOCH FROM(n.closed_at-COALESCE(c.message_at,n.fallback_opened))))::bigint) END
FROM notification n LEFT JOIN first_customer c ON TRUE LEFT JOIN first_reply r ON TRUE`, id).Scan(
		&postID, &channelID, &teamID, &userID, &message, &teamName, &customerPosts,
		&firstReplySeconds, &resolutionSeconds,
	)
	if err == sql.ErrNoRows {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
		return
	}

	baseURL := h.notifierMattermostBaseURL(c.Request.Context(), c.Request)
	thread := gin.H{
		"notification_id":      id,
		"message":              message,
		"thread_url":           notifierThreadURL(baseURL, teamName.ValueString, postID),
		"customer_posts_count": customerPosts,
		"first_reply_seconds":  nullableInt(firstReplySeconds),
		"resolution_seconds":   nullableInt(resolutionSeconds),
	}

	var user any
	principal, _ := requestPrincipal(c.Request)
	if userID.ValueString != "" && principal.HasPermission("catalog.users.view") && h.d.MM != nil {
		if profile, profileErr := h.d.MM.GetUser(c.Request.Context(), userID.ValueString); profileErr == nil {
			email := ""
			if principal.HasPermission("catalog.users.manage") {
				email = profile.Email
			}
			displayName := strings.TrimSpace(strings.Join([]string{profile.FirstName, profile.LastName}, " "))
			user = gin.H{"username": profile.Username, "display_name": displayName, "first_name": profile.FirstName, "last_name": profile.LastName, "email": email, "is_bot": profile.IsBot}
		}
	}

	var team any
	if teamID.ValueString != "" && principal.HasPermission("catalog.teams.view") {
		var internalID int64
		var name, displayName, teamType, syncStatus, defaultLocale string
		var description, panelEmail, accountID nullableStringScan
		var active bool
		var members int
		var lastSeen nullableTime
		teamErr := h.d.DB.QueryRowContext(c.Request.Context(), `
SELECT t.id,t.name,t.display_name,t.description,t.type,t.is_active,t.sync_status,t.members_count,t.panel_email,t.account_id,t.default_locale,t.last_seen_at
FROM mattermost_teams t WHERE t.mattermost_team_id=$1`, teamID.ValueString).Scan(
			&internalID, &name, &displayName, &description, &teamType, &active, &syncStatus, &members, &panelEmail, &accountID, &defaultLocale, &lastSeen,
		)
		if teamErr == nil {
			products := make([]gin.H, 0)
			rows, productsErr := h.d.DB.QueryContext(c.Request.Context(), `
SELECT p.name
FROM products p
JOIN mattermost_team_product mtp ON mtp.product_id=p.id
WHERE mtp.mattermost_team_id=$1 AND p.is_active=TRUE
ORDER BY p.sort_order,p.name`, internalID)
			if productsErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
				return
			}
			defer rows.Close()
			for rows.Next() {
				var productName string
				if err := rows.Scan(&productName); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
					return
				}
				products = append(products, gin.H{"name": productName})
			}
			if err := rows.Err(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
				return
			}
			channels := make([]gin.H, 0)
			channelRows, channelsErr := h.d.DB.QueryContext(c.Request.Context(), `
SELECT name,display_name
FROM mattermost_channels
WHERE mattermost_team_id=$1 AND is_active=TRUE AND sync_status NOT IN ('archived','stale')
ORDER BY COALESCE(NULLIF(display_name,''),name),name
LIMIT 200`, internalID)
			if channelsErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
				return
			}
			defer channelRows.Close()
			for channelRows.Next() {
				var channelName, channelDisplayName string
				if err := channelRows.Scan(&channelName, &channelDisplayName); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
					return
				}
				channels = append(channels, gin.H{"name": channelName, "display_name": channelDisplayName})
			}
			if err := channelRows.Err(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"message": "context unavailable"})
				return
			}
			team = gin.H{"name": name, "display_name": displayName, "description": description.Value(), "type": teamType, "is_active": active, "sync_status": syncStatus, "members_count": members, "channels": channels, "panel_email": panelEmail.Value(), "account_id": accountID.Value(), "default_locale": defaultLocale, "products": products, "last_seen_at": lastSeen.Value()}
		}
	}

	var channel any
	if principal.HasPermission("catalog.teams.view") {
		var name, displayName, visibility, syncStatus string
		var active bool
		channelErr := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT name,display_name,visibility,is_active,sync_status FROM mattermost_channels WHERE mattermost_channel_id=$1`, channelID).Scan(&name, &displayName, &visibility, &active, &syncStatus)
		if channelErr == nil {
			channel = gin.H{"name": name, "display_name": displayName, "visibility": visibility, "is_active": active, "sync_status": syncStatus}
		}
	}

	c.JSON(http.StatusOK, gin.H{"data": gin.H{"thread": thread, "user": user, "team": team, "channel": channel}, "meta": gin.H{"can_view_user": principal.HasPermission("catalog.users.view"), "can_view_team": principal.HasPermission("catalog.teams.view")}})
}

func recentThreadLimit(c *gin.Context) (int, bool) {
	limit := 10
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 10 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "limit must be between 1 and 10"})
			return 0, false
		}
		limit = parsed
	}
	return limit, true
}

func (h handler) notifierRecentUserThreads(c *gin.Context) {
	h.notifierRecentThreads(c, "user")
}

func (h handler) notifierRecentTeamThreads(c *gin.Context) {
	h.notifierRecentThreads(c, "team")
}

func (h handler) notifierRecentThreads(c *gin.Context, dimension string) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	principal, _ := requestPrincipal(c.Request)
	required := "catalog.users.view"
	column := "mattermost_user_id"
	if dimension == "team" {
		required = "catalog.teams.view"
		column = "mattermost_team_id"
	}
	if !principal.HasPermission(required) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, ok := notifierContextID(c)
	if !ok {
		return
	}
	limit, ok := recentThreadLimit(c)
	if !ok {
		return
	}
	var identity sql.NullString
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT `+column+` FROM channel_notifications WHERE id=$1`, id).Scan(&identity); err == sql.ErrNoRows {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "recent threads unavailable"})
		return
	}
	if !identity.Valid || strings.TrimSpace(identity.String) == "" {
		c.JSON(http.StatusOK, gin.H{"data": []gin.H{}, "meta": gin.H{"limit": limit, "count": 0}})
		return
	}
	query := `
SELECT n.id,n.sender_username,n.sender_name,n.team_name,n.channel_name,n.message,n.posted_at,n.updated_at,
       n.is_read,n.is_archived,n.is_incident,n.workflow_status,n.new_messages_count,n.mattermost_post_id,
       aa.name,p.name,pt.name,
       (SELECT COUNT(*) FROM acknowledgment_logs l WHERE l.channel_notification_id=n.id AND l.action='commented' AND l.deleted_at IS NULL)
FROM channel_notifications n
LEFT JOIN agents aa ON aa.id=n.assigned_to_agent_id
LEFT JOIN products p ON p.id=n.acknowledge_product_id
LEFT JOIN product_tags pt ON pt.id=n.acknowledge_tag_id
WHERE n.` + column + `=$1 AND n.merged_into_notification_id IS NULL ORDER BY n.posted_at DESC NULLS LAST,n.id DESC LIMIT $2`
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query, identity.String, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "recent threads unavailable"})
		return
	}
	defer rows.Close()
	baseURL := h.notifierMattermostBaseURL(c.Request.Context(), c.Request)
	items := make([]gin.H, 0, limit)
	for rows.Next() {
		var rowID int64
		var username, name, team, channel, assigned, product, tag nullableStringScan
		var message, postID, workflow string
		var posted, updated nullableTime
		var isRead, isArchived, isIncident bool
		var newMessages, noteCount int
		if err := rows.Scan(&rowID, &username, &name, &team, &channel, &message, &posted, &updated, &isRead, &isArchived, &isIncident, &workflow, &newMessages, &postID, &assigned, &product, &tag, &noteCount); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "recent threads unavailable"})
			return
		}
		items = append(items, gin.H{
			"id":                 rowID,
			"sender_username":    username.Value(),
			"sender_name":        name.Value(),
			"team_name":          team.Value(),
			"channel_name":       channel.Value(),
			"message":            message,
			"posted_at":          posted.Value(),
			"updated_at":         updated.Value(),
			"is_read":            isRead,
			"is_archived":        isArchived,
			"is_incident":        isIncident,
			"workflow_status":    workflow,
			"new_messages_count": newMessages,
			"thread_url":         notifierThreadURL(baseURL, team.ValueString, postID),
			"assigned_to":        assigned.Value(),
			"product_name":       product.Value(),
			"tag_name":           tag.Value(),
			"note_count":         noteCount,
		})
	}
	if err := rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "recent threads unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items, "meta": gin.H{"limit": limit, "count": len(items)}})
}
