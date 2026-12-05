package httpapi

import (
	"context"
	"database/sql"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type productInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsActive    bool   `json:"is_active"`
	SortOrder   int    `json:"sort_order"`
}

func (h handler) authorizedProducts(r *http.Request, write bool) bool {
	if write {
		return h.hasSectionPermission(r, "catalog.products.manage")
	}
	return h.hasSectionPermission(r, "catalog.products.view")
}
func productSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	dash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
func (h handler) listProductsManaged(c *gin.Context) {
	if !h.authorizedProducts(c.Request, false) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	page, perPage, ok := parseListPage(c)
	if !ok {
		return
	}
	where := ` WHERE 1=1`
	args := []any{}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		where += ` AND (p.name LIKE $1 OR p.slug LIKE $2 OR p.description LIKE $3 OR EXISTS(SELECT 1 FROM product_tags pt WHERE pt.product_id=p.id AND pt.name LIKE $4))`
		like := "%" + search + "%"
		args = append(args, like, like, like, like)
	}
	var total int
	if err := h.d.DB.QueryRowContext(c.Request.Context(), `SELECT COUNT(*) FROM products p`+where, args...).Scan(&total); err != nil {
		c.JSON(500, gin.H{"message": "products unavailable"})
		return
	}
	queryArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)
	rows, err := h.d.DB.QueryContext(c.Request.Context(), `SELECT p.id,p.name,p.slug,p.description,p.is_active,p.sort_order,p.created_at,p.updated_at FROM products p`+where+` ORDER BY p.sort_order,p.id LIMIT $`+strconv.Itoa(len(args)+1)+` OFFSET $`+strconv.Itoa(len(args)+2), queryArgs...)
	if err != nil {
		c.JSON(500, gin.H{"message": "products unavailable"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		item, err := scanProduct(rows)
		if err != nil {
			continue
		}
		item["tags"], _ = h.productTags(c.Request.Context(), item["id"].(int64))
		out = append(out, item)
	}
	c.JSON(200, gin.H{"data": out, "meta": newPageMeta(page, perPage, total, len(out))})
}
func (h handler) createProduct(c *gin.Context) {
	if !h.authorizedProducts(c.Request, true) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	var in productInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || in.SortOrder < 0 {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	var id int64
	err := h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO products(name,slug,description,is_active,sort_order,created_at,updated_at) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, in.Name, productSlug(in.Name), nullableString(in.Description), in.IsActive, in.SortOrder).Scan(&id)
	if err != nil {
		c.JSON(409, gin.H{"message": "product already exists"})
		return
	}
	item, _ := h.productByID(c.Request.Context(), id)
	c.JSON(201, gin.H{"data": item})
}
func (h handler) updateProduct(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.authorizedProducts(c.Request, true) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var in productInput
	if err != nil || c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || in.SortOrder < 0 {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	result, err := h.d.DB.ExecContext(c.Request.Context(), `UPDATE products SET name=$1,slug=$2,description=$3,is_active=$4,sort_order=$5,updated_at=CURRENT_TIMESTAMP WHERE id=$6`, in.Name, productSlug(in.Name), nullableString(in.Description), in.IsActive, in.SortOrder, id)
	if err != nil {
		c.JSON(409, gin.H{"message": "product already exists"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"message": "product not found"})
		return
	}
	item, _ := h.productByID(c.Request.Context(), id)
	c.JSON(200, gin.H{"data": item})
}
func (h handler) deleteProduct(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.authorizedProducts(c.Request, true) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid id"})
		return
	}
	result, err := h.d.DB.ExecContext(c.Request.Context(), `DELETE FROM products WHERE id=$1`, id)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not delete product"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"message": "product not found"})
		return
	}
	c.Status(204)
}
func (h handler) listProductTags(c *gin.Context) {
	if !h.authorizedProducts(c.Request, false) {
		c.JSON(401, gin.H{"message": "unauthenticated"})
		return
	}
	pid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(422, gin.H{"message": "invalid product id"})
		return
	}
	tags, err := h.productTags(c.Request.Context(), pid)
	if err != nil {
		c.JSON(500, gin.H{"message": "tags unavailable"})
		return
	}
	c.JSON(200, gin.H{"data": tags, "meta": gin.H{"total": len(tags)}})
}
func (h handler) createProductTag(c *gin.Context) { h.mutateProductTag(c, 0) }
func (h handler) updateProductTag(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("tagId"), 10, 64)
	h.mutateProductTag(c, id)
}
func (h handler) mutateProductTag(c *gin.Context, id int64) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.authorizedProducts(c.Request, true) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	pid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var in productInput
	if err != nil || c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || in.SortOrder < 0 {
		c.JSON(422, gin.H{"message": "validation failed"})
		return
	}
	if id == 0 {
		e := h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO product_tags(product_id,name,slug,is_active,sort_order,created_at,updated_at) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, pid, in.Name, productSlug(in.Name), in.IsActive, in.SortOrder).Scan(&id)
		if e != nil {
			c.JSON(409, gin.H{"message": "tag already exists"})
			return
		}
	} else {
		result, e := h.d.DB.ExecContext(c.Request.Context(), `UPDATE product_tags SET name=$1,slug=$2,is_active=$3,sort_order=$4,updated_at=CURRENT_TIMESTAMP WHERE id=$5 AND product_id=$6`, in.Name, productSlug(in.Name), in.IsActive, in.SortOrder, id, pid)
		if e != nil {
			c.JSON(409, gin.H{"message": "tag already exists"})
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			c.JSON(404, gin.H{"message": "tag not found"})
			return
		}
	}
	tag, _ := h.productTagByID(c.Request.Context(), pid, id)
	c.JSON(map[bool]int{id > 0: 200}[true], gin.H{"data": tag})
}
func (h handler) deleteProductTag(c *gin.Context) {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(403, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	if !h.authorizedProducts(c.Request, true) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	pid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	id, _ := strconv.ParseInt(c.Param("tagId"), 10, 64)
	result, err := h.d.DB.ExecContext(c.Request.Context(), `DELETE FROM product_tags WHERE id=$1 AND product_id=$2`, id, pid)
	if err != nil {
		c.JSON(500, gin.H{"message": "could not delete tag"})
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"message": "tag not found"})
		return
	}
	c.Status(204)
}
func (h handler) productByID(ctx context.Context, id int64) (gin.H, error) {
	item, err := scanProduct(h.d.DB.QueryRowContext(ctx, `SELECT id,name,slug,description,is_active,sort_order,created_at,updated_at FROM products WHERE id=$1`, id))
	if err == nil {
		item["tags"], _ = h.productTags(ctx, id)
	}
	return item, err
}
func scanProduct(row interface{ Scan(...any) error }) (gin.H, error) {
	var id int64
	var name, slug string
	var desc sql.NullString
	var active bool
	var order int
	var created, updated time.Time
	err := row.Scan(&id, &name, &slug, &desc, &active, &order, &created, &updated)
	return gin.H{"id": id, "name": name, "slug": slug, "description": nullable(desc), "is_active": active, "sort_order": order, "created_at": created, "updated_at": updated}, err
}
func (h handler) productTags(ctx context.Context, pid int64) ([]gin.H, error) {
	rows, err := h.d.DB.QueryContext(ctx, `SELECT id,product_id,name,slug,is_active,sort_order,created_at,updated_at FROM product_tags WHERE product_id=$1 ORDER BY sort_order,id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, productID int64
		var name, slug string
		var active bool
		var order int
		var created, updated time.Time
		if rows.Scan(&id, &productID, &name, &slug, &active, &order, &created, &updated) == nil {
			out = append(out, gin.H{"id": id, "product_id": productID, "name": name, "slug": slug, "is_active": active, "sort_order": order, "created_at": created, "updated_at": updated})
		}
	}
	return out, rows.Err()
}
func (h handler) productTagByID(ctx context.Context, pid, id int64) (gin.H, error) {
	var productID int64
	var name, slug string
	var active bool
	var order int
	var created, updated time.Time
	err := h.d.DB.QueryRowContext(ctx, `SELECT id,product_id,name,slug,is_active,sort_order,created_at,updated_at FROM product_tags WHERE product_id=$1 AND id=$2`, pid, id).Scan(&id, &productID, &name, &slug, &active, &order, &created, &updated)
	return gin.H{"id": id, "product_id": productID, "name": name, "slug": slug, "is_active": active, "sort_order": order, "created_at": created, "updated_at": updated}, err
}
