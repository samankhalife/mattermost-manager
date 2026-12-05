package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

type profileNameRequest struct {
	Name string `json:"name"`
}

type profileEmailRequest struct {
	CurrentPassword string `json:"current_password"`
	Email           string `json:"email"`
}

type profilePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
	ConfirmPassword string `json:"confirm_password"`
}

func (h handler) updateProfile(c *gin.Context) {
	principal, ok := requestPrincipal(c.Request)
	if !ok || h.d.Auth == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return
	}
	var input profileNameRequest
	if c.ShouldBindJSON(&input) != nil || strings.TrimSpace(input.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "valid name is required"})
		return
	}
	value, err := h.d.Auth.UpdateProfile(c.Request.Context(), principal.AgentID, input.Name)
	if err != nil {
		profileFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, profileResponse(value))
}

func (h handler) changeProfileEmail(c *gin.Context) {
	principal, ok := requestPrincipal(c.Request)
	if !ok || h.d.Auth == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return
	}
	var input profileEmailRequest
	if c.ShouldBindJSON(&input) != nil || input.CurrentPassword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "current password and valid email are required"})
		return
	}
	value, err := h.d.Auth.ChangeEmail(c.Request.Context(), principal.AgentID, input.CurrentPassword, input.Email)
	if err != nil {
		profileFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, profileResponse(value))
}

func (h handler) changeProfilePassword(c *gin.Context) {
	principal, ok := requestPrincipal(c.Request)
	if !ok || h.d.Auth == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return
	}
	var input profilePasswordRequest
	if c.ShouldBindJSON(&input) != nil || input.CurrentPassword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "current password is required"})
		return
	}
	if input.NewPassword != input.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"message": "password confirmation does not match"})
		return
	}
	if len(input.NewPassword) < 12 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "new password must be at least 12 characters"})
		return
	}
	if err := h.d.Auth.ChangePassword(c.Request.Context(), principal.AgentID, input.CurrentPassword, input.NewPassword); err != nil {
		profileFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password changed; sign in again"})
}

func profileResponse(value auth.Principal) gin.H {
	return gin.H{"id": value.AgentID, "name": value.Name, "email": value.Email, "is_super_admin": value.SuperAdmin, "permissions": value.PermissionList()}
}

func profileFailure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		c.JSON(http.StatusUnauthorized, gin.H{"message": "current password is incorrect"})
	case errors.Is(err, auth.ErrEmailConflict):
		c.JSON(http.StatusConflict, gin.H{"message": "email is already in use"})
	case errors.Is(err, auth.ErrSamePassword):
		c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	case errors.Is(err, sql.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"message": "profile not found"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "profile update failed"})
	}
}
