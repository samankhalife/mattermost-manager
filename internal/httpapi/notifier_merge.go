package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type notifierMergeInput struct {
	SourceIDs []int64 `json:"source_ids"`
}

type notifierMergeRow struct {
	ID         int64
	UserID     sql.NullString
	TeamID     sql.NullString
	MergedInto sql.NullInt64
}

func normalizeMergeIDs(targetID int64, sourceIDs []int64) ([]int64, error) {
	if targetID < 1 || len(sourceIDs) == 0 {
		return nil, errors.New("source_ids are required")
	}
	seen := map[int64]struct{}{targetID: {}}
	ids := make([]int64, 0, len(sourceIDs)+1)
	ids = append(ids, targetID)
	for _, id := range sourceIDs {
		if id < 1 {
			return nil, errors.New("source_ids must contain positive integers")
		}
		if _, exists := seen[id]; exists {
			return nil, errors.New("source_ids must be distinct and cannot include the target")
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (h handler) mergeNotifierThreads(c *gin.Context) {
	if !h.manageNotifier(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	targetID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || targetID < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	var input notifierMergeInput
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid request"})
		return
	}
	ids, err := normalizeMergeIDs(targetID, input.SourceIDs)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": err.Error()})
		return
	}
	principal, _ := h.browserPrincipal(c.Request)
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
		return
	}
	defer tx.Rollback()

	rowsByID := make(map[int64]notifierMergeRow, len(ids))
	// Deterministic row locking prevents overlapping merge requests from deadlocking.
	for _, id := range ids {
		var row notifierMergeRow
		err = tx.QueryRowContext(c.Request.Context(), `SELECT id,mattermost_user_id,mattermost_team_id,merged_into_notification_id FROM channel_notifications WHERE id=$1 FOR UPDATE`, id).Scan(&row.ID, &row.UserID, &row.TeamID, &row.MergedInto)
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"message": "notification not found", "notification_id": id})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
			return
		}
		rowsByID[id] = row
	}
	target := rowsByID[targetID]
	if target.MergedInto.Valid {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "target must be a canonical notification"})
		return
	}
	userID := strings.TrimSpace(target.UserID.String)
	if !target.UserID.Valid || userID == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "target has no stable Mattermost user identity"})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `SELECT pg_advisory_xact_lock(hashtext($1))`, "notifier-merge:"+userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
		return
	}

	merged := make([]int64, 0, len(input.SourceIDs))
	for _, sourceID := range input.SourceIDs {
		source := rowsByID[sourceID]
		if source.MergedInto.Valid {
			if source.MergedInto.Int64 == targetID {
				continue
			}
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "source is already merged into another notification", "notification_id": sourceID})
			return
		}
		if !source.UserID.Valid || strings.TrimSpace(source.UserID.String) != userID {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "all notifications must belong to the same Mattermost user"})
			return
		}
		if source.TeamID.String != target.TeamID.String || source.TeamID.Valid != target.TeamID.Valid {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "all notifications must belong to the same Mattermost team"})
			return
		}
		var hasChildren bool
		if err = tx.QueryRowContext(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE merged_into_notification_id=$1)`, sourceID).Scan(&hasChildren); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
			return
		}
		if hasChildren {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "source must be a canonical notification without merged threads", "notification_id": sourceID})
			return
		}
		merged = append(merged, sourceID)
	}

	for _, sourceID := range merged {
		if _, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET merged_into_notification_id=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, targetID, sourceID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
			return
		}
		if _, err = tx.ExecContext(c.Request.Context(), `INSERT INTO notifier_thread_merges(source_notification_id,target_notification_id,merged_by_agent_id) VALUES($1,$2,$3) ON CONFLICT (source_notification_id) DO NOTHING`, sourceID, targetID, principal.AgentID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not record notification merge"})
			return
		}
	}
	if len(merged) > 0 {
		if _, err = tx.ExecContext(c.Request.Context(), `UPDATE channel_notifications SET updated_at=CURRENT_TIMESTAMP WHERE id=$1`, targetID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
			return
		}
		if err = enqueueNotifierUpdate(c.Request.Context(), tx, targetID, "post_edited", "merged"); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not publish notification merge"})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not merge notifications"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": gin.H{"target_id": targetID, "merged_source_ids": merged, "merged_count": len(merged)}})
}
