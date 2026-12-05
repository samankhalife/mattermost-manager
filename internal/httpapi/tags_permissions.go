package httpapi

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gin-gonic/gin"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

type tagInput struct {
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	Color         string  `json:"color"`
	PermissionIDs []int64 `json:"permission_ids"`
}
type permissionInput struct {
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description string  `json:"description"`
	TagIDs      []int64 `json:"tag_ids"`
}

func (h handler) canViewTags(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.roles.view")
}
func (h handler) canManageTags(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.roles.manage")
}
func (h handler) canViewPermissions(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.permissions.view")
}
func (h handler) canManagePermissions(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.permissions.manage")
}
func (h handler) isSuperAdmin(r *http.Request) bool {
	p, ok := h.browserPrincipal(r)
	return ok && p.SuperAdmin
}
func (h handler) listRolesFocused(c *gin.Context) {
	if !h.canViewTags(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT t.id,t.name,t.description,t.color,(SELECT COUNT(*) FROM agent_tag a WHERE a.tag_id=t.id),(SELECT COUNT(*) FROM permission_tag p WHERE p.tag_id=t.id) FROM tags t ORDER BY t.name`)
	if err != nil {
		c.JSON(500, gin.H{"message": "tags unavailable"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id int64
		var name string
		var desc, color sql.NullString
		var agents, permissions int
		if rows.Scan(&id, &name, &desc, &color, &agents, &permissions) == nil {
			permissionIDs, _ := h.rolePermissionIDs(c.Request.Context(), id)
			out = append(out, gin.H{"id": id, "name": name, "description": nullable(desc), "color": nullable(color), "count": agents, "permissions_count": permissions, "permission_ids": permissionIDs})
		}
	}
	c.JSON(200, gin.H{"data": out, "meta": gin.H{"total": len(out)}})
}
func (h handler) listTagsFocused(c *gin.Context) { h.listRolesFocused(c) }
func (h handler) createTag(c *gin.Context)       { h.mutateTag(c, 0) }
func (h handler) updateTag(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	h.mutateTag(c, id)
}
func (h handler) mutateTag(c *gin.Context, id int64) {
	if !h.canManageTags(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var in tagInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || (in.Color != "" && !hexColor.MatchString(in.Color)) {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	var err error
	id, err = h.saveTag(c.Request.Context(), id, in)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(404, gin.H{"message": "tag not found"})
		} else {
			c.JSON(409, gin.H{"message": "tag already exists"})
		}
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"id": id, "name": in.Name, "description": in.Description, "color": in.Color, "permission_ids": in.PermissionIDs}})
}
func (h handler) saveTag(ctx context.Context, id int64, in tagInput) (int64, error) {
	tx, err := h.d.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO tags(name,description,color,created_at,updated_at) VALUES($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, in.Name, nullableString(in.Description), nullableString(in.Color)).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `UPDATE tags SET name=$1,description=$2,color=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$4 RETURNING id`, in.Name, nullableString(in.Description), nullableString(in.Color), id).Scan(&id)
	}
	if err != nil {
		return 0, err
	}
	if err = replacePivotTx(ctx, tx, "permission_tag", "tag_id", "permission_id", id, in.PermissionIDs); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (h handler) deleteTag(c *gin.Context) {
	if !h.canManageTags(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not delete tag"})
		return
	}
	defer tx.Rollback()
	var locked int64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT id FROM tags WHERE id=$1 FOR UPDATE`, id).Scan(&locked); errors.Is(err, sql.ErrNoRows) {
		c.JSON(404, gin.H{"message": "tag not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "could not delete tag"})
		return
	}
	var count int
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM agent_tag WHERE tag_id=$1`, id).Scan(&count); err != nil {
		c.JSON(500, gin.H{"message": "could not delete tag"})
		return
	}
	if count > 0 {
		c.JSON(409, gin.H{"message": "tag is referenced", "references": count})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `DELETE FROM tags WHERE id=$1`, id); err != nil {
		c.JSON(409, gin.H{"message": "tag is referenced"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not delete tag"})
		return
	}
	c.Status(204)
}
func (h handler) listPermissionsFocused(c *gin.Context) {
	if !h.canViewPermissions(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT id,name,slug,description FROM permissions ORDER BY name`)
	if err != nil {
		c.JSON(500, gin.H{"message": "permissions unavailable"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id int64
		var name, slug string
		var desc sql.NullString
		if rows.Scan(&id, &name, &slug, &desc) == nil {
			tags, _ := h.permissionTags(c.Request.Context(), id)
			out = append(out, gin.H{"id": id, "name": name, "slug": slug, "description": nullable(desc), "tags": tags})
		}
	}
	c.JSON(200, gin.H{"data": out, "meta": gin.H{"total": len(out)}})
}
func (h handler) createPermission(c *gin.Context) { h.mutatePermission(c, 0) }
func (h handler) updatePermission(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	h.mutatePermission(c, id)
}
func (h handler) mutatePermission(c *gin.Context, id int64) {
	if !h.canManagePermissions(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var in permissionInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Slug) == "" {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	var err error
	id, err = h.savePermission(c.Request.Context(), id, in)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(404, gin.H{"message": "permission not found"})
		} else {
			c.JSON(409, gin.H{"message": "permission already exists"})
		}
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"id": id, "name": in.Name, "slug": in.Slug, "description": in.Description, "tag_ids": in.TagIDs}})
}
func (h handler) savePermission(ctx context.Context, id int64, in permissionInput) (int64, error) {
	tx, err := h.d.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO permissions(name,slug,description,created_at,updated_at) VALUES($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, in.Name, in.Slug, nullableString(in.Description)).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `UPDATE permissions SET name=$1,slug=$2,description=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$4 RETURNING id`, in.Name, in.Slug, nullableString(in.Description), id).Scan(&id)
	}
	if err != nil {
		return 0, err
	}
	if err = replacePivotTx(ctx, tx, "permission_tag", "permission_id", "tag_id", id, in.TagIDs); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (h handler) deletePermission(c *gin.Context) {
	if !h.canManagePermissions(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tx, err := h.d.DB.BeginTx(c.Request.Context(), nil)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not delete permission"})
		return
	}
	defer tx.Rollback()
	var locked int64
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT id FROM permissions WHERE id=$1 FOR UPDATE`, id).Scan(&locked); errors.Is(err, sql.ErrNoRows) {
		c.JSON(404, gin.H{"message": "permission not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"message": "could not delete permission"})
		return
	}
	var count int
	if err = tx.QueryRowContext(c.Request.Context(), `SELECT (SELECT COUNT(*) FROM agent_permission WHERE permission_id=$1)+(SELECT COUNT(*) FROM permission_tag WHERE permission_id=$2)`, id, id).Scan(&count); err != nil {
		c.JSON(500, gin.H{"message": "could not delete permission"})
		return
	}
	if count > 0 {
		c.JSON(409, gin.H{"message": "permission is referenced", "references": count})
		return
	}
	if _, err = tx.ExecContext(c.Request.Context(), `DELETE FROM permissions WHERE id=$1`, id); err != nil {
		c.JSON(409, gin.H{"message": "permission is referenced"})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"message": "could not delete permission"})
		return
	}
	c.Status(204)
}
func (h handler) rolePermissionIDs(ctx context.Context, roleID int64) ([]int64, error) {
	rows, err := h.d.DB.QueryContext(ctx, `SELECT permission_id FROM permission_tag WHERE tag_id=$1 ORDER BY permission_id`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}
func (h handler) syncPermissionTagsForRole(ctx context.Context, roleID int64, permissionIDs []int64) error {
	return syncPivot(ctx, h.d.DB, "permission_tag", "tag_id", "permission_id", roleID, permissionIDs)
}
func (h handler) permissionTags(ctx context.Context, id int64) ([]gin.H, error) {
	rows, err := h.d.DB.QueryContext(ctx, `SELECT t.id,t.name,t.color FROM tags t JOIN permission_tag p ON p.tag_id=t.id WHERE p.permission_id=$1 ORDER BY t.name`, id)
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
func (h handler) syncPermissionTags(ctx context.Context, id int64, tags []int64) error {
	tx, err := h.d.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var locked int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM permissions WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
		return err
	}
	if err = replacePivotTx(ctx, tx, "permission_tag", "permission_id", "tag_id", id, tags); err != nil {
		return err
	}
	return tx.Commit()
}

func replacePivotTx(ctx context.Context, tx *sql.Tx, table, parentCol, itemCol string, parent int64, values []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+parentCol+`=$1`, parent); err != nil {
		return err
	}
	seen := map[int64]struct{}{}
	for _, value := range values {
		if value < 1 {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+`(`+parentCol+`,`+itemCol+`,created_at,updated_at) VALUES($1,$2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, parent, value); err != nil {
			return err
		}
	}
	return nil
}

var _ = time.Now
