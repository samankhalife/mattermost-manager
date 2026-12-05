package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type notifierBulkInput struct {
	IDs     []int64 `json:"ids"`
	Action  string  `json:"action"`
	AgentID *int64  `json:"agent_id"`
}

func notifierSLAWhere(value string) string {
	switch value {
	case "first_reply_breached", "breached":
		return " AND EXISTS (SELECT 1 FROM analytics_conversation_facts af WHERE af.notification_id=n.id AND af.first_reply_sla_breached=TRUE)"
	case "resolution_breached":
		return " AND EXISTS (SELECT 1 FROM analytics_conversation_facts af WHERE af.notification_id=n.id AND af.resolution_sla_breached=TRUE)"
	default:
		return ""
	}
}

func notifierSectionWhere(section string) string {
	switch section {
	case "all":
		return ""
	case "archived":
		return " AND n.is_archived=TRUE AND n.is_incident=FALSE"
	case "incident":
		return " AND n.is_archived=FALSE AND n.is_incident=TRUE"
	case "waiting":
		return " AND n.is_archived=FALSE AND n.workflow_status='waiting'"
	default:
		return " AND n.is_archived=FALSE AND n.workflow_status='active'"
	}
}

func (h handler) advancedNotifierRows(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	page := positiveInt(c.Query("page"), 1)
	perPage := positiveInt(c.Query("per_page"), 25)
	if perPage != 25 && perPage != 50 && perPage != 100 {
		perPage = 25
	}
	offset := (page - 1) * perPage
	section := c.DefaultQuery("section", "normal")
	search := strings.TrimSpace(c.Query("search"))
	threadID := strings.TrimSpace(c.Query("thread_id"))
	if len(threadID) > 191 {
		c.JSON(422, gin.H{"message": "thread_id cannot exceed 191 characters"})
		return
	}
	var notificationID int64
	if raw := strings.TrimSpace(c.Query("notification_id")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 {
			c.JSON(422, gin.H{"message": "notification_id must be a positive integer"})
			return
		}
		notificationID = parsed
	}
	var dateFrom, dateTo *time.Time
	rawDateFrom := strings.TrimSpace(c.Query("date_from"))
	rawDateTo := strings.TrimSpace(c.Query("date_to"))
	if rawDateFrom != "" || rawDateTo != "" {
		location, err := time.LoadLocation(c.DefaultQuery("timezone", "UTC"))
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "timezone is invalid"})
			return
		}
		if rawDateFrom != "" {
			parsed, parseErr := time.ParseInLocation("2006-01-02", rawDateFrom, location)
			if parseErr != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "date_from must use YYYY-MM-DD"})
				return
			}
			dateFrom = &parsed
		}
		if rawDateTo != "" {
			parsed, parseErr := time.ParseInLocation("2006-01-02", rawDateTo, location)
			if parseErr != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "date_to must use YYYY-MM-DD"})
				return
			}
			dateTo = &parsed
		}
		if dateFrom != nil && dateTo != nil && dateFrom.After(*dateTo) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "date_from must not be after date_to"})
			return
		}
	}
	where := " WHERE n.merged_into_notification_id IS NULL"
	args := []any{}
	placeholder := func() string { return fmt.Sprintf("$%d", len(args)+1) }
	where += notifierSectionWhere(section)
	if c.Query("unread_only") == "true" {
		where += " AND n.is_read=FALSE"
	}
	if value := c.Query("team_id"); value != "" {
		where += " AND n.mattermost_team_id=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("channel_id"); value != "" {
		where += " AND n.mattermost_channel_id=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("acknowledged"); value == "true" {
		where += " AND n.acknowledged_by IS NOT NULL"
	} else if value == "false" {
		where += " AND n.acknowledged_by IS NULL"
	}
	if value := c.Query("acknowledged_by"); value != "" {
		where += " AND n.acknowledged_by=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("archived"); value == "true" {
		where += " AND n.is_archived=TRUE"
	} else if value == "false" {
		where += " AND n.is_archived=FALSE"
	}
	if value := c.Query("incident"); value == "true" {
		where += " AND n.is_incident=TRUE"
	} else if value == "false" {
		where += " AND n.is_incident=FALSE"
	}
	if value := c.Query("product_id"); value != "" {
		where += " AND n.acknowledge_product_id=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("tag_id"); value != "" {
		where += " AND n.acknowledge_tag_id=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("assigned_to"); value != "" {
		where += " AND n.assigned_to_agent_id=" + placeholder()
		args = append(args, value)
	}
	if value := c.Query("unread"); value == "true" {
		where += " AND (n.is_read=FALSE OR n.new_messages_count>0)"
	} else if value == "false" {
		where += " AND n.is_read=TRUE AND n.new_messages_count=0"
	}
	if value := c.Query("first_reply_sla"); value != "" {
		if value != "first_reply_breached" && value != "resolution_breached" && value != "breached" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "first_reply_sla must be first_reply_breached or resolution_breached"})
			return
		}
		where += notifierSLAWhere(value)
	}
	if notificationID > 0 {
		where += " AND n.id=" + placeholder()
		args = append(args, notificationID)
	}
	if threadID != "" {
		where += " AND n.mattermost_post_id=" + placeholder()
		args = append(args, threadID)
	}
	if dateFrom != nil {
		where += " AND n.posted_at >= " + placeholder()
		args = append(args, dateFrom.UTC())
	}
	if dateTo != nil {
		end := dateTo.AddDate(0, 0, 1)
		where += " AND n.posted_at < " + placeholder()
		args = append(args, end.UTC())
	}
	if search != "" {
		like := "%" + search + "%"
		conditions := make([]string, 8)
		for i := range conditions {
			conditions[i] = "ILIKE " + placeholder()
			args = append(args, like)
		}
		where += " AND (COALESCE(n.sender_username, '') " + conditions[0] +
			" OR COALESCE(n.sender_name, '') " + conditions[1] +
			" OR COALESCE(n.team_name, '') " + conditions[2] +
			" OR COALESCE(n.channel_name, '') " + conditions[3] +
			" OR COALESCE(n.message, '') " + conditions[4] +
			" OR EXISTS (SELECT 1 FROM notifier_messages m WHERE (m.mattermost_post_id=n.mattermost_post_id OR m.root_post_id=n.mattermost_post_id) AND m.is_deleted=FALSE AND (COALESCE(m.message, '') " + conditions[5] +
			" OR COALESCE(m.sender_username, '') " + conditions[6] +
			" OR COALESCE(m.sender_name, '') " + conditions[7] + ")) )"
	}
	var total int
	_ = h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM channel_notifications n`+where, args...).Scan(&total)
	query := `SELECT n.id,n.sender_username,n.sender_name,n.team_name,n.message,n.new_messages_count,n.channel_name,n.posted_at,n.is_read,n.is_archived,n.is_incident,n.workflow_status,n.assigned_at,n.acknowledged_at,n.mattermost_post_id,n.acknowledge_notes,n.assigned_to_agent_id,n.acknowledge_product_id,n.acknowledge_tag_id,aa.name,ak.name,n.first_assigned_at,p.name,pt.name,(SELECT COUNT(*) FROM acknowledgment_logs l WHERE l.channel_notification_id=n.id AND l.action='commented' AND l.deleted_at IS NULL),latest.message,latest.create_at_ms FROM channel_notifications n LEFT JOIN agents aa ON aa.id=n.assigned_to_agent_id LEFT JOIN agents ak ON ak.id=n.acknowledged_by LEFT JOIN products p ON p.id=n.acknowledge_product_id LEFT JOIN product_tags pt ON pt.id=n.acknowledge_tag_id LEFT JOIN LATERAL (SELECT m.message,m.create_at_ms FROM notifier_messages m WHERE (m.mattermost_post_id=n.mattermost_post_id OR m.root_post_id=n.mattermost_post_id) AND m.is_deleted=FALSE ORDER BY m.create_at_ms DESC,m.id DESC LIMIT 1) latest ON TRUE` + where + ` ORDER BY n.posted_at DESC LIMIT ` + fmt.Sprintf("$%d", len(args)+1) + ` OFFSET ` + fmt.Sprintf("$%d", len(args)+2)
	qargs := append(append([]any{}, args...), perPage, offset)
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query, qargs...)
	if err != nil {
		c.JSON(500, gin.H{"message": "notifications unavailable"})
		return
	}
	defer rows.Close()
	items := []gin.H{}
	baseURL := h.notifierMattermostBaseURL(c.Request.Context(), c.Request)
	for rows.Next() {
		var id int64
		var message, postID string
		var username, name, team, channel nullableStringScan
		var count, comments int
		var assignedID, productID, tagID sql.NullInt64
		var read, archived, incident bool
		var workflowStatus string
		var posted nullableTime
		var assignedAt, ackAt, firstAssignedAt nullableTime
		var notes, assigned, acknowledged, product, tag, latestMessage nullableStringScan
		var latestCreateAt sql.NullInt64
		if err := rows.Scan(&id, &username, &name, &team, &message, &count, &channel, &posted, &read, &archived, &incident, &workflowStatus, &assignedAt, &ackAt, &postID, &notes, &assignedID, &productID, &tagID, &assigned, &acknowledged, &firstAssignedAt, &product, &tag, &comments, &latestMessage, &latestCreateAt); err != nil {
			c.JSON(500, gin.H{"message": "notifications unavailable"})
			return
		}
		threadURL := notifierThreadURL(baseURL, team.ValueString, postID)
		var latestAt any
		if latestCreateAt.Valid {
			latestAt = time.UnixMilli(latestCreateAt.Int64).UTC()
		}
		items = append(items, gin.H{"id": id, "sender_username": username.Value(), "sender_name": name.Value(), "team_name": team.Value(), "message": message, "new_messages_count": count, "channel_name": channel.Value(), "posted_at": posted.Value(), "is_read": read, "is_archived": archived, "is_incident": incident, "workflow_status": workflowStatus, "assigned_to": assigned.Value(), "assigned_to_agent_id": nullableInt(assignedID), "assigned_at": assignedAt.Value(), "acknowledged_by": acknowledged.Value(), "acknowledged_at": ackAt.Value(), "product": product.Value(), "product_id": nullableInt(productID), "tag": tag.Value(), "tag_id": nullableInt(tagID), "notes": notes.Value(), "comments_count": comments, "thread_url": threadURL, "last_message_preview": latestMessage.Value(), "last_message_at": latestAt})
	}
	if err := rows.Err(); err != nil {
		c.JSON(500, gin.H{"message": "notifications unavailable"})
		return
	}
	counts := h.notifierSectionCounts(c)
	pages := (total + perPage - 1) / perPage
	from := 0
	to := 0
	if total > 0 {
		from = offset + 1
		to = offset + len(items)
	}
	c.JSON(200, gin.H{"data": items, "meta": gin.H{"total": total, "page": page, "per_page": perPage, "total_pages": pages, "from": from, "to": to, "counts": counts}})
}
func (h handler) notifierAgents(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT a.id,a.name,a.email,COALESCE(a.mattermost_user_id,''),COALESCE(t.name,''),COALESCE(t.color,'') FROM agents a LEFT JOIN LATERAL (SELECT t.name,t.color FROM tags t JOIN agent_tag at ON at.tag_id=t.id WHERE at.agent_id=a.id ORDER BY t.id LIMIT 1) t ON TRUE WHERE a.status='active' ORDER BY a.name`)
	if err != nil {
		c.JSON(500, gin.H{"message": "agents unavailable"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id int64
		var name, email, mattermostUserID, roleName, roleColor string
		if err := rows.Scan(&id, &name, &email, &mattermostUserID, &roleName, &roleColor); err != nil {
			c.JSON(500, gin.H{"message": "agents unavailable"})
			return
		}
		out = append(out, gin.H{"id": id, "name": name, "email": email, "mattermost_user_id": mattermostUserID, "role_name": roleName, "role_color": roleColor})
	}
	if err := rows.Err(); err != nil {
		c.JSON(500, gin.H{"message": "agents unavailable"})
		return
	}
	c.JSON(200, gin.H{"data": out})
}
func (h handler) notifierAction(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, ok := h.browserPrincipal(c.Request)
		if !ok {
			c.JSON(401, gin.H{"message": "unauthenticated"})
			return
		}
		id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
		var input struct {
			AgentID int64 `json:"agent_id"`
		}
		_ = c.ShouldBindJSON(&input)
		if err := h.applyNotifierAction(c.Request.Context(), p.AgentID, []int64{id}, action, input.AgentID); err != nil {
			c.JSON(422, gin.H{"message": err.Error()})
			return
		}
		c.JSON(200, gin.H{"status": "success"})
	}
}
func (h handler) notifierBulk(c *gin.Context) {
	p, ok := h.browserPrincipal(c.Request)
	if !ok {
		c.JSON(401, gin.H{"message": "unauthenticated"})
		return
	}
	var input notifierBulkInput
	if c.ShouldBindJSON(&input) != nil || len(input.IDs) == 0 {
		c.JSON(422, gin.H{"message": "ids are required"})
		return
	}
	agentID := int64(0)
	if input.AgentID != nil {
		agentID = *input.AgentID
	}
	if err := h.applyNotifierAction(c.Request.Context(), p.AgentID, input.IDs, input.Action, agentID); err != nil {
		c.JSON(422, gin.H{"message": err.Error()})
		return
	}
	c.JSON(200, gin.H{"status": "success", "updated": len(input.IDs)})
}
func (h handler) applyNotifierAction(ctx context.Context, actor int64, ids []int64, action string, agentID int64) error {
	tx, err := h.d.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var set, logAction string
	var args func(int64) []any
	switch action {
	case "archive":
		set = "is_archived=TRUE,is_incident=FALSE"
		logAction = "archived"
		args = func(id int64) []any { return []any{id} }
	case "restore":
		set = "is_archived=FALSE"
		logAction = "unarchived"
		args = func(id int64) []any { return []any{id} }
	case "unacknowledge":
		set = "acknowledged_by=NULL,acknowledged_at=NULL,acknowledge_product_id=NULL,acknowledge_tag_id=NULL,acknowledge_notes=NULL"
		logAction = "unacknowledged"
		args = func(id int64) []any { return []any{id} }
	case "assign":
		if agentID < 1 {
			return errors.New("agent_id is required")
		}
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agents WHERE id=$1 AND status='active'`, agentID).Scan(&active); err != nil || active == 0 {
			return errors.New("active agent not found")
		}
		set = "assigned_to_agent_id=$1,assigned_at=CURRENT_TIMESTAMP,first_assigned_to_agent_id=COALESCE(first_assigned_to_agent_id,$1),first_assigned_at=COALESCE(first_assigned_at,CURRENT_TIMESTAMP)"
		logAction = "assigned"
		args = func(id int64) []any { return []any{agentID, id} }
	case "unassign":
		set = "assigned_to_agent_id=NULL,assigned_at=NULL"
		logAction = "unassigned"
		args = func(id int64) []any { return []any{id} }
	case "incident":
		set = "is_incident=TRUE,workflow_status='incident'"
		logAction = "incident_flagged"
		args = func(id int64) []any { return []any{id} }
	case "unincident":
		set = "is_incident=FALSE"
		logAction = "incident_unflagged"
		args = func(id int64) []any { return []any{id} }
	case "active":
		set = "is_incident=FALSE,workflow_status='active'"
		logAction = "status_changed"
		args = func(id int64) []any { return []any{id} }
	case "waiting":
		set = "is_incident=FALSE,workflow_status='waiting'"
		logAction = "status_changed"
		args = func(id int64) []any { return []any{id} }
	default:
		return errors.New("unsupported action")
	}
	for _, id := range ids {
		var previousAssigned, previousAcknowledged, previousProduct, previousTag sql.NullInt64
		var previousStatus string
		var previousArchived, previousIncident bool
		if err = tx.QueryRowContext(ctx, `SELECT assigned_to_agent_id,acknowledged_by,acknowledge_product_id,acknowledge_tag_id,workflow_status,is_archived,is_incident FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&previousAssigned, &previousAcknowledged, &previousProduct, &previousTag, &previousStatus, &previousArchived, &previousIncident); errors.Is(err, sql.ErrNoRows) {
			return errors.New("notification not found")
		} else if err != nil {
			return err
		}
		updateArgs := args(id)
		result, updateErr := tx.ExecContext(ctx, `UPDATE channel_notifications SET `+set+`,updated_at=CURRENT_TIMESTAMP WHERE id=$`+strconv.Itoa(len(updateArgs))+` AND (`+notifierActionChangePredicate(action, len(updateArgs))+`)`, updateArgs...)
		if updateErr != nil {
			return updateErr
		}
		affected, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return rowsErr
		}
		if affected == 0 {
			continue
		}
		changes := map[string]map[string]any{}
		var subject, previousAgent any
		switch action {
		case "assign":
			subject = agentID
			previousAgent = nullableInt(previousAssigned)
		case "unassign":
			previousAgent = nullableInt(previousAssigned)
		case "unacknowledge":
			changes["acknowledged_by"] = map[string]any{"previous": "Acknowledged", "current": nil}
			changes["product"] = map[string]any{"previous": nullableInt(previousProduct), "current": nil}
			changes["tag"] = map[string]any{"previous": nullableInt(previousTag), "current": nil}
		case "archive":
			changes["archive_status"] = map[string]any{"previous": previousArchived, "current": true}
			if previousIncident {
				changes["incident_status"] = map[string]any{"previous": true, "current": false}
			}
		case "restore":
			changes["archive_status"] = map[string]any{"previous": previousArchived, "current": false}
		case "incident", "unincident":
			changes["incident_status"] = map[string]any{"previous": previousIncident, "current": action == "incident"}
			if action == "incident" {
				changes["workflow_status"] = map[string]any{"previous": previousStatus, "current": "incident"}
			}
		case "active", "waiting":
			changes["workflow_status"] = map[string]any{"previous": previousStatus, "current": action}
			if previousIncident {
				changes["incident_status"] = map[string]any{"previous": true, "current": false}
			}
		}
		body, marshalErr := json.Marshal(changes)
		if marshalErr != nil {
			return marshalErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO acknowledgment_logs(channel_notification_id,agent_id,action,subject_agent_id,previous_agent_id,previous_product_id,previous_tag_id,changes,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, id, actor, logAction, subject, previousAgent, nullableInt(previousProduct), nullableInt(previousTag), body); err != nil {
			return err
		}
		if err = enqueueNotifierUpdate(ctx, tx, id, "post_edited", action); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func notifierActionChangePredicate(action string, idPlaceholder int) string {
	switch action {
	case "archive":
		return "is_archived IS DISTINCT FROM TRUE"
	case "restore":
		return "is_archived IS DISTINCT FROM FALSE"
	case "unacknowledge":
		return "acknowledged_by IS NOT NULL OR acknowledged_at IS NOT NULL OR acknowledge_product_id IS NOT NULL OR acknowledge_tag_id IS NOT NULL OR acknowledge_notes IS NOT NULL"
	case "assign":
		return "assigned_to_agent_id IS DISTINCT FROM $1"
	case "unassign":
		return "assigned_to_agent_id IS NOT NULL"
	case "incident":
		return "is_incident IS DISTINCT FROM TRUE OR workflow_status IS DISTINCT FROM 'incident'"
	case "unincident":
		return "is_incident IS DISTINCT FROM FALSE"
	case "active":
		return "is_incident IS DISTINCT FROM FALSE OR workflow_status IS DISTINCT FROM 'active'"
	case "waiting":
		return "is_incident IS DISTINCT FROM FALSE OR workflow_status IS DISTINCT FROM 'waiting'"
	default:
		return fmt.Sprintf("id=$%d", idPlaceholder)
	}
}

func (h handler) notifierSectionCounts(c *gin.Context) gin.H {
	result := gin.H{}
	for key, query := range map[string]string{"normal": `SELECT COUNT(*) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='active'`, "waiting": `SELECT COUNT(*) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='waiting'`, "archived": `SELECT COUNT(*) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=TRUE AND is_incident=FALSE`, "incident": `SELECT COUNT(*) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND is_incident=TRUE`} {
		var n int
		_ = h.d.DB.QueryRowContext(c.Request.Context(), query).Scan(&n)
		result[key] = n
	}
	return result
}
func positiveInt(value string, fallback int) int {
	n, _ := strconv.Atoi(value)
	if n < 1 {
		return fallback
	}
	return n
}
