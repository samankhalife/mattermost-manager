package httpapi

import "github.com/gin-gonic/gin"

func (h handler) notifierFilterOptions(c *gin.Context) {
	if !h.authorizedNotifier(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	c.JSON(200, gin.H{"data": gin.H{
		"teams":    h.optionRows(c, "SELECT DISTINCT mattermost_team_id,COALESCE(team_name,mattermost_team_id) FROM channel_notifications WHERE mattermost_team_id IS NOT NULL ORDER BY 2"),
		"channels": h.optionRows(c, "SELECT DISTINCT mattermost_channel_id,COALESCE(channel_name,mattermost_channel_id) FROM channel_notifications ORDER BY 2"),
		"agents":   h.optionRows(c, "SELECT id,name FROM agents WHERE status='active' ORDER BY name"),
		"products": h.optionRows(c, "SELECT id,name FROM products WHERE is_active=TRUE ORDER BY sort_order,name"),
		"tags":     h.optionRows(c, "SELECT id,name FROM product_tags WHERE is_active=TRUE ORDER BY product_id,sort_order,name"),
	}})
}
func (h handler) optionRows(c *gin.Context, query string) []gin.H {
	rows, err := h.d.DB.QueryContext(c.Request.Context(), query)
	if err != nil {
		return []gin.H{}
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var value any
		var label string
		if err := rows.Scan(&value, &label); err != nil {
			return []gin.H{}
		}
		if b, ok := value.([]byte); ok {
			value = string(b)
		}
		out = append(out, gin.H{"value": value, "label": label})
	}
	if rows.Err() != nil {
		return []gin.H{}
	}
	return out
}
