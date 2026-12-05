package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type pageMeta struct {
	Page       int  `json:"page"`
	PerPage    int  `json:"per_page"`
	Count      int  `json:"count"`
	Total      int  `json:"total"`
	TotalPages int  `json:"total_pages"`
	From       int  `json:"from"`
	To         int  `json:"to"`
	HasMore    bool `json:"has_more"`
}

func parseListPage(c *gin.Context) (int, int, bool) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "page must be a positive integer"})
		return 0, 0, false
	}
	perPage, err := strconv.Atoi(c.DefaultQuery("per_page", "25"))
	if err != nil || perPage < 1 || perPage > 200 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "per_page must be between 1 and 200"})
		return 0, 0, false
	}
	return page, perPage, true
}

func newPageMeta(page, perPage, total, count int) pageMeta {
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	from, to := 0, 0
	if count > 0 {
		from = (page-1)*perPage + 1
		to = from + count - 1
	}
	return pageMeta{Page: page, PerPage: perPage, Count: count, Total: total, TotalPages: totalPages, From: from, To: to, HasMore: page < totalPages}
}
