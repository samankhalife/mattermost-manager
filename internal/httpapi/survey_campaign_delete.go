package httpapi

import (
	"database/sql"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
	"net/http"
)

func (h handler) deleteSurveyCampaign(c *gin.Context) {
	s, ok := h.surveyService(c, "surveys.campaigns.manage")
	if !ok {
		return
	}
	id, ok := surveyID(c)
	if !ok {
		return
	}
	if err := s.DeleteCampaign(c.Request.Context(), id); err != nil {
		if errors.Is(err, surveys.ErrNotFound) {
			c.JSON(404, gin.H{"message": "campaign not found"})
			return
		}
		if errors.Is(err, surveys.ErrConflict) {
			c.JSON(409, gin.H{"message": err.Error()})
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(404, gin.H{"message": "campaign not found"})
			return
		}
		c.JSON(500, gin.H{"message": "unable to delete campaign"})
		return
	}
	c.Status(http.StatusNoContent)
}
