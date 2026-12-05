package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

func (h handler) notifierRows(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	query := `SELECT n.id,n.sender_username,n.sender_name,n.team_name,n.message,n.new_messages_count,n.channel_name,n.posted_at,n.is_read,n.is_archived,n.assigned_at,n.acknowledged_at,n.mattermost_post_id,aa.name,ak.name,p.name,pt.name,(SELECT COUNT(*) FROM acknowledgment_logs l WHERE l.channel_notification_id=n.id AND l.action='commented' AND l.deleted_at IS NULL) FROM channel_notifications n LEFT JOIN agents aa ON aa.id=n.assigned_to_agent_id LEFT JOIN agents ak ON ak.id=n.acknowledged_by LEFT JOIN products p ON p.id=n.acknowledge_product_id LEFT JOIN product_tags pt ON pt.id=n.acknowledge_tag_id WHERE n.merged_into_notification_id IS NULL ORDER BY n.posted_at DESC LIMIT 100`
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query)
	if err != nil {
		c.JSON(500, gin.H{"message": "notifications unavailable"})
		return
	}
	defer rows.Close()
	items := []gin.H{}
	baseURL := h.notifierMattermostBaseURL(c.Request.Context(), c.Request)
	for rows.Next() {
		var id int64
		var username, name, team, message, channel, postID string
		var count, comments int
		var read, archived bool
		var posted nullableTime
		var assignedAt, ackAt nullableTime
		var assigned, acknowledged, product, tag nullableStringScan
		if err := rows.Scan(&id, &username, &name, &team, &message, &count, &channel, &posted, &read, &archived, &assignedAt, &ackAt, &postID, &assigned, &acknowledged, &product, &tag, &comments); err != nil {
			c.JSON(500, gin.H{"message": "notifications unavailable"})
			return
		}
		threadURL := notifierThreadURL(baseURL, team, postID)
		items = append(items, gin.H{"id": id, "sender_username": username, "sender_name": name, "team_name": team, "message": message, "new_messages_count": count, "channel_name": channel, "posted_at": posted.Value(), "is_read": read, "is_archived": archived, "assigned_to": assigned.Value(), "assigned_at": assignedAt.Value(), "acknowledged_by": acknowledged.Value(), "acknowledged_at": ackAt.Value(), "product": product.Value(), "tag": tag.Value(), "comments_count": comments, "thread_url": threadURL})
	}
	if err := rows.Err(); err != nil {
		c.JSON(500, gin.H{"message": "notifications unavailable"})
		return
	}
	c.JSON(200, gin.H{"data": items, "meta": gin.H{"total": len(items)}})
}
func (h handler) notifierConversation(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	var sender, channel string
	var mergedInto sql.NullInt64
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COALESCE(NULLIF(sender_name,''),sender_username),COALESCE(channel_name,''),merged_into_notification_id FROM channel_notifications WHERE id=$1`, id).Scan(&sender, &channel, &mergedInto); err != nil {
		c.JSON(404, gin.H{"message": "notification not found"})
		return
	}
	if mergedInto.Valid {
		c.JSON(http.StatusConflict, gin.H{"message": "notification was merged", "target_id": mergedInto.Int64})
		return
	}
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT id,mattermost_post_id FROM channel_notifications WHERE id=$1 OR merged_into_notification_id=$1 ORDER BY posted_at NULLS LAST,id`, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "conversation unavailable"})
		return
	}
	defer rows.Close()
	type root struct {
		notificationID int64
		postID         string
	}
	roots := make([]root, 0, 1)
	for rows.Next() {
		var item root
		if err := rows.Scan(&item.notificationID, &item.postID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "conversation unavailable"})
			return
		}
		roots = append(roots, item)
	}
	if err := rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "conversation unavailable"})
		return
	}
	api, ok := h.d.MM.(interface {
		GetPostThread(context.Context, string) (mattermost.Thread, error)
	})
	if !ok {
		c.JSON(503, gin.H{"message": "Mattermost conversation is unavailable"})
		return
	}
	messages := make([]gin.H, 0)
	users := map[string]mattermost.User{}
	for _, item := range roots {
		thread, threadErr := api.GetPostThread(c.Request.Context(), item.postID)
		if threadErr != nil {
			c.JSON(502, gin.H{"message": "Mattermost conversation is unavailable"})
			return
		}
		for _, post := range thread.Posts {
			if _, exists := users[post.UserID]; !exists {
				if user, userErr := h.d.MM.GetUser(c.Request.Context(), post.UserID); userErr == nil {
					users[post.UserID] = user
				}
			}
		}
		for _, postID := range thread.Order {
			post, exists := thread.Posts[postID]
			if !exists {
				continue
			}
			user := users[post.UserID]
			messages = append(messages, gin.H{"id": post.ID, "user_id": post.UserID, "username": user.Username, "message": post.Message, "create_at": post.CreateAt, "is_root": post.RootID == "", "source_notification_id": item.notificationID})
		}
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i]["create_at"].(int64) < messages[j]["create_at"].(int64) })
	c.JSON(200, gin.H{"data": gin.H{"notification": gin.H{"id": id, "sender": sender, "channel_name": channel, "merged_thread_count": len(roots)}, "messages": messages}})
}

func (h handler) notifierHistory(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	var exists bool
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)`, id).Scan(&exists); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "history unavailable"})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	}
	var postedAt nullableTime
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT posted_at FROM channel_notifications WHERE id=$1`, id).Scan(&postedAt); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "history unavailable"})
		return
	}
	principal, _ := requestPrincipal(c.Request)
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `
SELECT l.id,l.action,l.agent_id,a.name,l.subject_agent_id,sa.name,l.previous_agent_id,pa.name,
       l.acknowledge_product_id,p.name,l.acknowledge_tag_id,pt.name,
       l.previous_product_id,pp.name,l.previous_tag_id,ppt.name,
       COALESCE((SELECT r.previous_notes FROM acknowledgment_log_revisions r WHERE r.acknowledgment_log_id=l.id ORDER BY r.created_at ASC,r.id ASC LIMIT 1),l.acknowledge_notes),
       NULL::text,l.changes,l.created_at,l.edited_at,l.deleted_at
FROM acknowledgment_logs l
LEFT JOIN agents a ON a.id=l.agent_id
LEFT JOIN agents sa ON sa.id=l.subject_agent_id
LEFT JOIN agents pa ON pa.id=l.previous_agent_id
LEFT JOIN products p ON p.id=l.acknowledge_product_id
LEFT JOIN product_tags pt ON pt.id=l.acknowledge_tag_id
LEFT JOIN products pp ON pp.id=l.previous_product_id
LEFT JOIN product_tags ppt ON ppt.id=l.previous_tag_id
WHERE l.channel_notification_id=$1
UNION ALL
SELECT -r.id,CASE r.operation WHEN 'edited' THEN 'note_edited' ELSE 'commented_deleted' END,
       r.actor_agent_id,a.name,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,
       r.previous_notes,r.new_notes,'{}'::jsonb,r.created_at,NULL,NULL
FROM acknowledgment_log_revisions r
JOIN acknowledgment_logs l ON l.id=r.acknowledgment_log_id
LEFT JOIN agents a ON a.id=r.actor_agent_id
WHERE l.channel_notification_id=$1
ORDER BY created_at ASC,id ASC`, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "history unavailable"})
		return
	}
	defer rows.Close()
	items := []gin.H{{"id": 0, "action": "started", "created_at": postedAt.Value(), "can_edit": false, "can_delete": false}}
	for rows.Next() {
		var logID int64
		var agentID, subjectID, previousAgentID, productID, tagID, previousProductID, previousTagID sql.NullInt64
		var action string
		var agent, subject, previousAgent, product, tag, previousProduct, previousTag, notes, newNotes nullableStringScan
		var changes []byte
		var createdAt, editedAt, deletedAt nullableTime
		if err := rows.Scan(&logID, &action, &agentID, &agent, &subjectID, &subject, &previousAgentID, &previousAgent, &productID, &product, &tagID, &tag, &previousProductID, &previousProduct, &previousTagID, &previousTag, &notes, &newNotes, &changes, &createdAt, &editedAt, &deletedAt); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "history unavailable"})
			return
		}
		canModify := action == "commented" && !deletedAt.Valid && agentID.Valid && (principal.AgentID == agentID.Int64 || principal.HasPermission("operations.notifier.manage"))
		items = append(items, gin.H{
			"id": logID, "action": action, "agent_id": nullableInt(agentID), "agent_name": agent.Value(),
			"actor_id": nullableInt(agentID), "actor_name": agent.Value(), "subject_agent_id": nullableInt(subjectID), "subject_name": subject.Value(),
			"previous_agent_id": nullableInt(previousAgentID), "previous_agent_name": previousAgent.Value(),
			"product_id": nullableInt(productID), "product_name": product.Value(), "tag_id": nullableInt(tagID), "tag_name": tag.Value(),
			"previous_product_id": nullableInt(previousProductID), "previous_product_name": previousProduct.Value(),
			"previous_tag_id": nullableInt(previousTagID), "previous_tag_name": previousTag.Value(),
			"notes": notes.Value(), "new_notes": newNotes.Value(), "changes": json.RawMessage(changes), "created_at": createdAt.Value(), "edited_at": editedAt.Value(), "deleted_at": deletedAt.Value(),
			"can_edit": canModify, "can_delete": canModify,
		})
	}
	if err := rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "history unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (h handler) assignNotificationMe(c *gin.Context) {
	p, ok := h.browserPrincipal(c.Request)
	if !ok {
		c.JSON(401, gin.H{"message": "unauthenticated"})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not assign notification"})
		return
	}
	defer tx.Rollback()
	var previousAgentID sql.NullInt64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT assigned_to_agent_id FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&previousAgentID); err != nil {
		c.JSON(404, gin.H{"message": "notification not found"})
		return
	}
	if previousAgentID.Valid && previousAgentID.Int64 == p.AgentID {
		if err = tx.Commit(); err != nil {
			c.JSON(500, gin.H{"message": "could not assign notification"})
			return
		}
		c.JSON(200, gin.H{"status": "success"})
		return
	}
	_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET assigned_to_agent_id=$1,assigned_at=CURRENT_TIMESTAMP,first_assigned_to_agent_id=COALESCE(first_assigned_to_agent_id,$1),first_assigned_at=COALESCE(first_assigned_at,CURRENT_TIMESTAMP),updated_at=CURRENT_TIMESTAMP WHERE id=$2`, p.AgentID, id)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not assign notification"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,subject_agent_id,previous_agent_id,created_at,updated_at) VALUES($1,$2,'assigned',$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, p.AgentID, nullableInt(previousAgentID)); err != nil {
		c.JSON(500, gin.H{"message": "could not record assignment"})
		return
	}
	if err = enqueueNotifierUpdate(c.Request.Context(), tx, id, "post_edited", "assigned"); err != nil {
		c.JSON(500, gin.H{"message": "could not publish assignment"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not assign notification"})
		return
	}
	c.JSON(200, gin.H{"status": "success"})
}
func (h handler) updateNotificationOperational(c *gin.Context) {
	if !h.manageNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	principal, _ := h.browserPrincipal(c.Request)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	var input struct {
		AssignedTo *int64  `json:"assigned_to_agent_id"`
		Status     *string `json:"status"`
		ProductID  *int64  `json:"product_id"`
		TagID      *int64  `json:"tag_id"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(422, gin.H{"message": "invalid request"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not update notification"})
		return
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)`, id).Scan(&exists); err != nil {
		c.JSON(500, gin.H{"message": "could not update notification"})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	}
	var previousAssigned, previousProduct, previousTag sql.NullInt64
	var previousStatus string
	var previousArchived, previousIncident bool
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT assigned_to_agent_id,acknowledge_product_id,acknowledge_tag_id,workflow_status,is_archived,is_incident FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&previousAssigned, &previousProduct, &previousTag, &previousStatus, &previousArchived, &previousIncident); err != nil {
		c.JSON(500, gin.H{"message": "could not update notification"})
		return
	}
	if input.AssignedTo != nil && ((!previousAssigned.Valid && *input.AssignedTo > 0) || (previousAssigned.Valid && previousAssigned.Int64 != *input.AssignedTo)) {
		if *input.AssignedTo > 0 {
			var active int
			_ = tx.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM agents WHERE id=$1 AND status='active'`, *input.AssignedTo).Scan(&active)
			if active == 0 {
				c.JSON(422, gin.H{"message": "active agent not found"})
				return
			}
			_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET assigned_to_agent_id=$1,assigned_at=CURRENT_TIMESTAMP,first_assigned_to_agent_id=COALESCE(first_assigned_to_agent_id,$1),first_assigned_at=COALESCE(first_assigned_at,CURRENT_TIMESTAMP),updated_at=CURRENT_TIMESTAMP WHERE id=$2`, *input.AssignedTo, id)
		} else {
			_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET assigned_to_agent_id=NULL,assigned_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
		}
		if err != nil {
			c.JSON(500, gin.H{"message": "could not update assignment"})
			return
		}
		action := "unassigned"
		var subject any
		if *input.AssignedTo > 0 {
			action = "assigned"
			subject = *input.AssignedTo
		}
		if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,subject_agent_id,previous_agent_id,created_at,updated_at) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, principal.AgentID, action, subject, nullableInt(previousAssigned)); err != nil {
			c.JSON(500, gin.H{"message": "could not record assignment"})
			return
		}
	}
	statusChanged := input.Status != nil && (*input.Status != previousStatus || previousArchived || (*input.Status == "incident") != previousIncident)
	if statusChanged {
		switch *input.Status {
		case "active":
			_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET is_archived=FALSE,is_incident=FALSE,workflow_status='active',updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
		case "waiting":
			_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET is_archived=FALSE,is_incident=FALSE,workflow_status='waiting',assigned_to_agent_id=NULL,assigned_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
		case "incident":
			_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET is_archived=FALSE,is_incident=TRUE,workflow_status='incident',updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id)
		default:
			c.JSON(422, gin.H{"message": "invalid status"})
			return
		}
		if err != nil {
			c.JSON(500, gin.H{"message": "could not update status"})
			return
		}
		action := "status_changed"
		if *input.Status == "incident" {
			action = "incident_flagged"
		} else if previousIncident {
			action = "incident_unflagged"
		}
		changes, marshalErr := json.Marshal(map[string]any{
			"workflow_status": map[string]any{"previous": previousStatus, "current": *input.Status},
			"incident_status": map[string]any{"previous": previousIncident, "current": *input.Status == "incident"},
			"archive_status":  map[string]any{"previous": previousArchived, "current": false},
		})
		if marshalErr != nil {
			c.JSON(500, gin.H{"message": "could not record status change"})
			return
		}
		if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,changes,created_at,updated_at) VALUES($1,$2,$3,$4,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, principal.AgentID, action, changes); err != nil {
			c.JSON(500, gin.H{"message": "could not record status change"})
			return
		}
	}
	if input.ProductID != nil || input.TagID != nil {
		if input.ProductID == nil || input.TagID == nil || *input.ProductID < 1 || *input.TagID < 1 {
			c.JSON(422, gin.H{"message": "product_id and tag_id are required"})
			return
		}
		var valid int
		_ = tx.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM product_tags pt JOIN products p ON p.id=pt.product_id WHERE p.id=$1 AND pt.id=$2 AND p.is_active=TRUE AND pt.is_active=TRUE`, *input.ProductID, *input.TagID).Scan(&valid)
		if valid == 0 {
			c.JSON(422, gin.H{"message": "invalid product tag"})
			return
		}
		if previousProduct.Valid && previousTag.Valid && previousProduct.Int64 == *input.ProductID && previousTag.Int64 == *input.TagID {
			input.ProductID = nil
			input.TagID = nil
		}
	}
	if input.ProductID != nil && input.TagID != nil {
		_, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET acknowledged_by=$1,acknowledged_at=CURRENT_TIMESTAMP,acknowledge_product_id=$2,acknowledge_tag_id=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$4`, principal.AgentID, *input.ProductID, *input.TagID, id)
		if err != nil {
			c.JSON(500, gin.H{"message": "could not update product tag"})
			return
		}
		if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,acknowledge_product_id,acknowledge_tag_id,previous_product_id,previous_tag_id,created_at,updated_at) VALUES($1,$2,'product_tag_changed',$3,$4,$5,$6,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, principal.AgentID, *input.ProductID, *input.TagID, nullableInt(previousProduct), nullableInt(previousTag)); err != nil {
			c.JSON(500, gin.H{"message": "could not record product tag change"})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not update notification"})
		return
	}
	c.JSON(200, gin.H{"status": "success"})
}

func (h handler) acknowledgeNotification(c *gin.Context) {
	if !h.manageNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	principal, _ := h.browserPrincipal(c.Request)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	var input struct {
		ProductID int64 `json:"product_id"`
		TagID     int64 `json:"tag_id"`
	}
	if c.ShouldBindJSON(&input) != nil || input.ProductID < 1 || input.TagID < 1 {
		c.JSON(422, gin.H{"message": "product_id and tag_id are required"})
		return
	}
	var valid int
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM product_tags pt JOIN products p ON p.id=pt.product_id WHERE p.id=$1 AND pt.id=$2 AND p.is_active=TRUE AND pt.is_active=TRUE`, input.ProductID, input.TagID).Scan(&valid); err != nil || valid == 0 {
		c.JSON(422, gin.H{"message": "active product tag does not belong to product"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not acknowledge notification"})
		return
	}
	defer tx.Rollback()
	var previousAgent, previousProduct, previousTag sql.NullInt64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT acknowledged_by,acknowledge_product_id,acknowledge_tag_id FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&previousAgent, &previousProduct, &previousTag); errors.Is(err, sql.ErrNoRows) {
		c.JSON(404, gin.H{"message": "notification not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "could not acknowledge notification"})
		return
	}
	if previousAgent.Valid && previousAgent.Int64 == principal.AgentID && previousProduct.Valid && previousProduct.Int64 == input.ProductID && previousTag.Valid && previousTag.Int64 == input.TagID {
		if err = tx.Commit(); err != nil {
			c.JSON(500, gin.H{"message": "could not acknowledge notification"})
			return
		}
		c.JSON(200, gin.H{"status": "success"})
		return
	}
	result, err := tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET acknowledged_by=$1,acknowledged_at=CURRENT_TIMESTAMP,acknowledge_product_id=$2,acknowledge_tag_id=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$4`, principal.AgentID, input.ProductID, input.TagID, id)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not acknowledge notification"})
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		c.JSON(404, gin.H{"message": "notification not found"})
		return
	}
	changes, marshalErr := json.Marshal(map[string]any{
		"acknowledged_by": map[string]any{"previous": nil, "current": principal.Name},
		"product":         map[string]any{"previous": nullableInt(previousProduct), "current": input.ProductID},
		"tag":             map[string]any{"previous": nullableInt(previousTag), "current": input.TagID},
	})
	if marshalErr != nil {
		c.JSON(500, gin.H{"message": "could not record acknowledgment"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,acknowledge_product_id,acknowledge_tag_id,previous_product_id,previous_tag_id,changes,created_at,updated_at) VALUES($1,$2,'acknowledged',$3,$4,$5,$6,$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, principal.AgentID, input.ProductID, input.TagID, nullableInt(previousProduct), nullableInt(previousTag), changes); err != nil {
		c.JSON(500, gin.H{"message": "could not record acknowledgment"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not acknowledge notification"})
		return
	}
	c.JSON(200, gin.H{"status": "success"})
}

func (h handler) commentNotification(c *gin.Context) {
	p, ok := h.browserPrincipal(c.Request)
	if !ok {
		c.JSON(401, gin.H{"message": "unauthenticated"})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var input struct {
		Comment string `json:"comment"`
	}
	if c.ShouldBindJSON(&input) != nil || strings.TrimSpace(input.Comment) == "" {
		c.JSON(422, gin.H{"message": "comment is required"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not add comment"})
		return
	}
	defer tx.Rollback()
	var exists int64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT id FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "could not add comment"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,acknowledge_notes,created_at,updated_at) VALUES($1,$2,'commented',$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, p.AgentID, strings.TrimSpace(input.Comment)); err != nil {
		c.JSON(500, gin.H{"message": "could not add comment"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not add comment"})
		return
	}
	c.JSON(201, gin.H{"status": "success"})
}

func (h handler) updateNotificationComment(c *gin.Context) {
	h.mutateNotificationComment(c, false)
}

func (h handler) deleteNotificationComment(c *gin.Context) {
	h.mutateNotificationComment(c, true)
}

func (h handler) mutateNotificationComment(c *gin.Context, deleting bool) {
	principal, ok := requestPrincipal(c.Request)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return
	}
	notificationID, notificationErr := strconv.ParseInt(c.Param("id"), 10, 64)
	commentID, commentErr := strconv.ParseInt(c.Param("commentId"), 10, 64)
	if notificationErr != nil || commentErr != nil || notificationID < 1 || commentID < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	comment := ""
	if !deleting {
		var input struct {
			Comment string `json:"comment"`
		}
		if c.ShouldBindJSON(&input) != nil || strings.TrimSpace(input.Comment) == "" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "comment is required"})
			return
		}
		comment = strings.TrimSpace(input.Comment)
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update note"})
		return
	}
	defer tx.Rollback()
	var parentID int64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT id FROM channel_notifications WHERE id=$1 FOR UPDATE`, notificationID).Scan(&parentID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"message": "notification not found"})
		return
	}
	var authorID int64
	var previous string
	err = tx.QueryRowContext(c.Request.Context(), `SELECT agent_id,COALESCE(acknowledge_notes,'') FROM acknowledgment_logs WHERE id=$1 AND channel_notification_id=$2 AND action='commented' AND deleted_at IS NULL FOR UPDATE`, commentID, notificationID).Scan(&authorID, &previous)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"message": "note not found"})
		return
	}
	if principal.AgentID != authorID && !principal.HasPermission("operations.notifier.manage") {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	operation := "edited"
	var next any = comment
	if deleting {
		operation = "deleted"
		next = nil
	} else if previous == comment {
		if err = tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update note"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": commentID, "notes": comment, "is_edited": true}})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO acknowledgment_log_revisions(acknowledgment_log_id,actor_agent_id,operation,previous_notes,new_notes) VALUES($1,$2,$3,$4,$5)`, commentID, principal.AgentID, operation, previous, next); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not record note revision"})
		return
	}
	if deleting {
		_, err = tx.ExecContext(c.Request.Context(), `UPDATE acknowledgment_logs SET deleted_at=CURRENT_TIMESTAMP,deleted_by=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, commentID, principal.AgentID)
	} else {
		_, err = tx.ExecContext(c.Request.Context(), `UPDATE acknowledgment_logs SET acknowledge_notes=$2,edited_at=CURRENT_TIMESTAMP,edited_by=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, commentID, comment, principal.AgentID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update note"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update note"})
		return
	}
	if deleting {
		c.Status(http.StatusNoContent)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": commentID, "notes": comment, "is_edited": true}})
}

type nullableStringScan struct {
	ValueString string
	Valid       bool
}

func (s *nullableStringScan) Scan(v any) error {
	if v == nil {
		s.Valid = false
		return nil
	}
	s.Valid = true
	if b, ok := v.([]byte); ok {
		s.ValueString = string(b)
	} else {
		s.ValueString = v.(string)
	}
	return nil
}
func (s nullableStringScan) Value() any {
	if s.Valid {
		return s.ValueString
	}
	return nil
}

type nullableTime struct {
	Time  string
	Valid bool
}

func (t *nullableTime) Scan(v any) error {
	if v == nil {
		return nil
	}
	t.Valid = true
	t.Time = v.(time.Time).UTC().Format(time.RFC3339)
	return nil
}
func (t nullableTime) Value() any {
	if t.Valid {
		return t.Time
	}
	return nil
}

var _ = http.StatusOK
