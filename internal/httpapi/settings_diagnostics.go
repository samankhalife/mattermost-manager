package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

func applySettingsDefaults(v *defaultSettingsInput) {
	if v.DefaultChannel == "" {
		v.DefaultChannel = "announcement"
	}
	if v.SyncIntervalMinutes == 0 {
		v.SyncIntervalMinutes = 5
	}
	if v.SyncLookbackMinutes == 0 {
		v.SyncLookbackMinutes = 30
	}
	if v.RequestTimeoutSeconds == 0 {
		v.RequestTimeoutSeconds = 10
	}
}
func validateSettingsDefaults(v defaultSettingsInput) error {
	if v.SyncIntervalMinutes < 1 || v.SyncIntervalMinutes > 1440 {
		return fmt.Errorf("sync interval must be between 1 and 1440 minutes")
	}
	if v.SyncLookbackMinutes < 1 || v.SyncLookbackMinutes > 10080 {
		return fmt.Errorf("sync lookback must be between 1 and 10080 minutes")
	}
	if v.RequestTimeoutSeconds < 1 || v.RequestTimeoutSeconds > 120 {
		return fmt.Errorf("request timeout must be between 1 and 120 seconds")
	}
	if v.RetryCount < 0 || v.RetryCount > 10 {
		return fmt.Errorf("retry count must be between 0 and 10")
	}
	return nil
}
func (h handler) testServerURL(c *gin.Context) {
	if !h.authorizedSettings(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var input settingsInput
	_ = c.ShouldBindJSON(&input)
	current, _ := h.loadSettings(c.Request.Context())
	if input.ServerURL == "" && current != nil {
		input.ServerURL = current.ServerURL
	}
	if input.APIToken == "" && current != nil {
		input.APIToken = current.APIToken
	}
	if !validHTTPURL(input.ServerURL) {
		c.JSON(422, gin.H{"message": "invalid server URL"})
		return
	}
	started := time.Now()
	result := gin.H{"url": input.ServerURL, "reachable": false, "token_valid": false, "latency_ms": nil, "status": "unreachable", "checked_at": time.Now().UTC()}
	client, err := mattermost.New(mattermost.Config{URL: input.ServerURL, Token: input.APIToken, Timeout: 5 * time.Second, RetryCount: 0})
	if err == nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
		defer cancel()
		user, e := client.GetUser(ctx, "me")
		result["latency_ms"] = time.Since(started).Milliseconds()
		if e == nil {
			result["reachable"] = true
			result["token_valid"] = true
			result["status"] = "connected"
			result["user"] = gin.H{"id": user.ID, "username": user.Username, "email": user.Email}
		} else {
			result["reachable"] = true
			result["status"] = "invalid_token"
		}
	}
	c.JSON(200, result)
}
func (h handler) testPublicURL(c *gin.Context) {
	if !h.authorizedSettings(c.Request) {
		c.JSON(403, gin.H{"message": "forbidden"})
		return
	}
	var input settingsInput
	_ = c.ShouldBindJSON(&input)
	current, _ := h.loadSettings(c.Request.Context())
	if input.PublicURL == "" && current != nil && current.PublicURL.Valid {
		input.PublicURL = current.PublicURL.String
	}
	if !validHTTPURL(input.PublicURL) {
		c.JSON(422, gin.H{"message": "invalid public URL"})
		return
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(input.PublicURL, "/")+"/api/v4/system/ping", nil)
	response, err := http.DefaultClient.Do(request)
	result := gin.H{"url": input.PublicURL, "reachable": false, "latency_ms": time.Since(started).Milliseconds(), "status": "unreachable", "checked_at": time.Now().UTC()}
	if err == nil {
		defer response.Body.Close()
		result["http_status"] = response.StatusCode
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			result["reachable"] = true
			result["status"] = "connected"
		} else {
			result["status"] = "http_error"
		}
	}
	c.JSON(200, result)
}
