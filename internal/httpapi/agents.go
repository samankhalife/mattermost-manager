package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"golang.org/x/crypto/bcrypt"
)

type agentInput struct {
	MattermostUserID string  `json:"mattermost_user_id"`
	Status           string  `json:"status"`
	IsSuperAdmin     bool    `json:"is_super_admin"`
	RoleID           int64   `json:"role_id"`
	TagIDs           []int64 `json:"tag_ids"`
	PermissionIDs    []int64 `json:"permission_ids"`
}

func (h handler) canViewAgents(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.agents.view")
}
func (h handler) canManageAgents(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.agents.manage")
}

func (h handler) listAgentsManaged(c *gin.Context) {
	if !h.canViewAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	page, perPage, ok := parseListPage(c)
	if !ok {
		return
	}
	where := ` WHERE 1=1`
	args := []any{}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		where += ` AND (name LIKE $` + fmt.Sprint(len(args)+1) + ` OR email LIKE $` + fmt.Sprint(len(args)+2) + `)`
		like := "%" + search + "%"
		args = append(args, like, like)
	}
	if status := c.Query("status"); status == "active" || status == "inactive" {
		where += ` AND status=$` + fmt.Sprint(len(args)+1)
		args = append(args, status)
	}
	if super := c.Query("super_admin"); super == "true" || super == "false" {
		where += ` AND is_super_admin=$` + fmt.Sprint(len(args)+1)
		args = append(args, super == "true")
	}
	if roleID := c.Query("role_id"); roleID != "" {
		where += ` AND EXISTS(SELECT 1 FROM agent_tag at WHERE at.agent_id=agents.id AND at.tag_id=$` + fmt.Sprint(len(args)+1) + `)`
		args = append(args, roleID)
	}
	var total int
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM agents`+where, args...).Scan(&total); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "agents unavailable"})
		return
	}
	queryArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT id,name,email,mattermost_user_id,is_super_admin,status FROM agents`+where+` ORDER BY id LIMIT $`+fmt.Sprint(len(args)+1)+` OFFSET $`+fmt.Sprint(len(args)+2), queryArgs...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "agents unavailable"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id int64
		var name, email, status string
		var mattermostUserID sql.NullString
		var super bool
		if rows.Scan(&id, &name, &email, &mattermostUserID, &super, &status) == nil {
			tags, _ := h.agentTags(c.Request.Context(), id)
			permissions, _ := h.agentPermissions(c.Request.Context(), id)
			out = append(out, gin.H{"id": id, "name": name, "username": name, "email": email, "mattermost_user_id": nullable(mattermostUserID), "is_super_admin": super, "status": status, "tags": tags, "roles": tags, "permissions": permissions})
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": out, "meta": newPageMeta(page, perPage, total, len(out))})
}

func (h handler) createAgentManaged(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return
	}
	var in agentInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.MattermostUserID) == "" || in.RoleID < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "mattermost_user_id and role_id are required"})
		return
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "inactive" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid status"})
		return
	}
	actor, _ := h.browserPrincipal(c.Request)
	if !actor.SuperAdmin {
		in.IsSuperAdmin = false
		in.PermissionIDs = nil
	}
	user, err := h.d.MM.GetUser(c.Request.Context(), strings.TrimSpace(in.MattermostUserID))
	if err != nil {
		var apiErr *mattermost.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "Mattermost user was not found"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost user lookup failed"})
		return
	}
	if user.ID == "" || user.Username == "" || user.Email == "" || user.IsBot {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "Mattermost user is not eligible"})
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("mattermost:"+user.ID), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not create local agent"})
		return
	}
	var id int64
	err = h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO agents(name,email,password,mattermost_user_id,is_super_admin,status,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, user.Username, user.Email, string(passwordHash), user.ID, in.IsSuperAdmin, in.Status).Scan(&id)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"message": "Mattermost user is already assigned as an agent"})
		return
	}
	if err := h.syncAgentTags(c.Request.Context(), id, []int64{in.RoleID}); err != nil {
		_, _ = h.d.DB.ExecContext(c.Request.Context(), `DELETE FROM agents WHERE id=$1`, id)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not assign roles"})
		return
	}
	if err := h.syncAgentPermissions(c.Request.Context(), id, in.PermissionIDs); err != nil {
		_, _ = h.d.DB.ExecContext(c.Request.Context(), `DELETE FROM agents WHERE id=$1`, id)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not assign permissions"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": gin.H{"id": id, "name": user.Username, "username": user.Username, "email": user.Email, "mattermost_user_id": user.ID, "is_super_admin": in.IsSuperAdmin, "status": in.Status}})
}

func (h handler) updateAgentManaged(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid id"})
		return
	}
	var in agentInput
	if c.ShouldBindJSON(&in) != nil || (in.Status != "active" && in.Status != "inactive") || in.RoleID < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "status and role_id are required"})
		return
	}
	actor, _ := h.browserPrincipal(c.Request)
	if !actor.SuperAdmin {
		var current bool
		if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT is_super_admin FROM agents WHERE id=$1`, id).Scan(&current); err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"message": "agent not found"})
			return
		}
		in.IsSuperAdmin = current
		in.PermissionIDs = nil
	}
	result, err := h.d.DB.ExecContext(c.Request.Context(), `UPDATE agents SET is_super_admin=$1,status=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$3`, in.IsSuperAdmin, in.Status, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update agent"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"message": "agent not found"})
		return
	}
	if err := h.syncAgentTags(c.Request.Context(), id, []int64{in.RoleID}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not assign role"})
		return
	}
	if actor.SuperAdmin {
		if err := h.syncAgentPermissions(c.Request.Context(), id, in.PermissionIDs); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not assign permissions"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": id, "is_super_admin": in.IsSuperAdmin, "status": in.Status}})
}

func (h handler) resetAgentPasswordManaged(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	actor, _ := h.browserPrincipal(c.Request)
	var targetSuper bool
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT is_super_admin FROM agents WHERE id=$1`, id).Scan(&targetSuper); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"message": "agent not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "agent unavailable"})
		return
	}
	if targetSuper && !actor.SuperAdmin {
		c.JSON(http.StatusForbidden, gin.H{"message": "only a super admin can reset this password"})
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	_ = c.ShouldBindJSON(&input)
	password := strings.TrimSpace(input.Password)
	generated := false
	if password == "" {
		token, tokenErr := secureToken()
		if tokenErr != nil {
			c.JSON(500, gin.H{"message": "could not generate password"})
			return
		}
		password = token[:20] + "!Aa1"
		generated = true
	}
	if len(password) < 12 {
		c.JSON(422, gin.H{"message": "password must be at least 12 characters"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not hash password"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not reset password"})
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(c.Request.Context(), `UPDATE agents SET password=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, string(hash), id); err != nil {
		c.JSON(500, gin.H{"message": "could not reset password"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not reset password"})
		return
	}
	if err = h.d.Auth.RevokeAgentTokens(c.Request.Context(), id, "password_reset"); err != nil {
		c.JSON(500, gin.H{"message": "could not invalidate credentials"})
		return
	}
	data := gin.H{"id": id}
	if generated {
		data["password"] = password
	}
	c.JSON(200, gin.H{"message": "Password reset successfully", "data": data})
}

func (h handler) deleteAgentManaged(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	actor, _ := h.browserPrincipal(c.Request)
	if actor.AgentID == id {
		c.JSON(http.StatusConflict, gin.H{"message": "you cannot delete your own agent"})
		return
	}
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "agent unavailable"})
		return
	}
	defer tx.Rollback()
	var super, protected bool
	var status string
	if err := tx.QueryRowContext(c.Request.Context(), `SELECT is_super_admin,is_bootstrap_admin,status FROM agents WHERE id=$1 FOR UPDATE`, id).Scan(&super, &protected, &status); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"message": "agent not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "agent unavailable"})
		return
	}
	if protected {
		c.JSON(http.StatusConflict, gin.H{"message": "bootstrap administrator is protected"})
		return
	}
	if super && status == "active" {
		var count int
		if err := tx.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM agents WHERE is_super_admin=TRUE AND status='active'`).Scan(&count); err != nil {
			c.JSON(500, gin.H{"message": "agent unavailable"})
			return
		}
		if count <= 1 {
			c.JSON(http.StatusConflict, gin.H{"message": "cannot delete the last active super administrator"})
			return
		}
	}
	if _, err := tx.ExecContext(c.Request.Context(), `DELETE FROM agents WHERE id=$1`, id); err != nil {
		c.JSON(500, gin.H{"message": "could not delete agent"})
		return
	}
	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not delete agent"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h handler) agentStatusManaged(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.canManageAgents(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var in struct {
		Status string `json:"status"`
	}
	if err != nil || c.ShouldBindJSON(&in) != nil || (in.Status != "active" && in.Status != "inactive") {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid status"})
		return
	}
	result, err := h.d.DB.ExecContext(c.Request.Context(), `UPDATE agents SET status=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, in.Status, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update status"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"message": "agent not found"})
		return
	}
	if in.Status == "inactive" {
		if err := h.d.Auth.RevokeAgentTokens(c.Request.Context(), id, "agent_inactive"); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not invalidate credentials"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "status": in.Status})
}

func (h handler) agentTags(ctx context.Context, id int64) ([]gin.H, error) {
	rows, err := h.d.DB.QueryContext(ctx, `SELECT t.id,t.name,t.color FROM tags t JOIN agent_tag a ON a.tag_id=t.id WHERE a.agent_id=$1 ORDER BY t.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var tid int64
		var name string
		var color sql.NullString
		if rows.Scan(&tid, &name, &color) == nil {
			out = append(out, gin.H{"id": tid, "name": name, "color": nullable(color)})
		}
	}
	return out, rows.Err()
}

func (h handler) agentPermissions(ctx context.Context, id int64) ([]gin.H, error) {
	rows, err := h.d.DB.QueryContext(ctx, `SELECT p.id,p.name,p.slug FROM permissions p JOIN agent_permission a ON a.permission_id=p.id WHERE a.agent_id=$1 ORDER BY p.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var pid int64
		var name, slug string
		if rows.Scan(&pid, &name, &slug) == nil {
			out = append(out, gin.H{"id": pid, "name": name, "slug": slug})
		}
	}
	return out, rows.Err()
}

func (h handler) syncAgentTags(ctx context.Context, id int64, values []int64) error {
	return syncPivot(ctx, h.d.DB, "agent_tag", "agent_id", "tag_id", id, values)
}
func (h handler) syncAgentPermissions(ctx context.Context, id int64, values []int64) error {
	return syncPivot(ctx, h.d.DB, "agent_permission", "agent_id", "permission_id", id, values)
}
func syncPivot(ctx context.Context, db *sql.DB, table, parentCol, itemCol string, parent int64, values []int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+parentCol+`=$1`, parent); err != nil {
		return err
	}
	for _, value := range values {
		if _, err = tx.ExecContext(ctx, `INSERT INTO `+table+`(`+parentCol+`,`+itemCol+`,created_at,updated_at) VALUES($1,$2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, parent, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var _ = time.Now
