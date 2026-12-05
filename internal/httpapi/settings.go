package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type defaultSettingsInput struct {
	DefaultChannel        string `json:"default_channel"`
	SyncIntervalMinutes   int    `json:"sync_interval_minutes"`
	SyncLookbackMinutes   int    `json:"sync_lookback_minutes"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	RetryCount            int    `json:"retry_count"`
	AutoAssignAgents      bool   `json:"auto_assign_agents"`
	CreateDefaultChannels bool   `json:"create_default_channels"`
}
type settingsInput struct {
	ServerURL       string               `json:"server_url"`
	PublicURL       string               `json:"public_url"`
	APIToken        string               `json:"api_token"`
	DefaultSettings defaultSettingsInput `json:"default_settings"`
	IsActive        bool                 `json:"is_active"`
}

func (h handler) getSettings(c *gin.Context) {
	if !h.authorizedSettings(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	config, err := h.loadSettings(c.Request.Context())
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"server_url": "", "public_url": "", "default_settings": gin.H{}, "is_active": false, "token_configured": false}})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "settings unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": safeSettings(config)})
}

func (h handler) updateSettings(c *gin.Context) {
	if !h.manageSettings(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return
	}
	var input settingsInput
	if c.ShouldBindJSON(&input) != nil || !validHTTPURL(input.ServerURL) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "validation failed", "errors": gin.H{"server_url": []string{"A valid server URL is required."}}})
		return
	}
	current, err := h.loadSettings(c.Request.Context())
	if errors.Is(err, sql.ErrNoRows) {
		current = nil
	} else if err != nil {
		c.JSON(500, gin.H{"message": "settings unavailable"})
		return
	}
	token := strings.TrimSpace(input.APIToken)
	if token == "" && current != nil {
		token = current.APIToken
	}
	if token == "" {
		c.JSON(422, gin.H{"message": "validation failed", "errors": gin.H{"api_token": []string{"API token is required."}}})
		return
	}
	applySettingsDefaults(&input.DefaultSettings)
	if err := validateSettingsDefaults(input.DefaultSettings); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": err.Error()})
		return
	}
	settings, _ := json.Marshal(input.DefaultSettings)
	publicURL := nullableString(input.PublicURL)
	var id int64
	if current == nil {
		e := h.d.DB.QueryRowContext(c.Request.Context(), `INSERT INTO mattermost_configs(server_url,public_url,api_token,default_settings,is_active,created_at,updated_at) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id`, input.ServerURL, publicURL, token, settings, input.IsActive).Scan(&id)
		if e != nil {
			c.JSON(500, gin.H{"message": "could not save settings"})
			return
		}
	} else {
		id = current.ID
		_, err = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_configs SET server_url=$1,public_url=$2,api_token=$3,default_settings=$4,is_active=$5,updated_at=CURRENT_TIMESTAMP WHERE id=$6`, input.ServerURL, publicURL, token, settings, input.IsActive, id)
		if err != nil {
			c.JSON(500, gin.H{"message": "could not save settings"})
			return
		}
	}
	if input.IsActive {
		_, _ = h.d.DB.ExecContext(c.Request.Context(), `UPDATE mattermost_configs SET is_active=FALSE,updated_at=CURRENT_TIMESTAMP WHERE id<>$1 AND is_active=TRUE`, id)
	}
	if h.d.MMProvider != nil {
		h.d.MMProvider.Invalidate()
	}
	saved, loadErr := h.loadSettingsByID(c.Request.Context(), id)
	if loadErr != nil || saved == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "settings were written but could not be reloaded"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": safeSettings(saved), "message": "Settings saved successfully"})
}

func (h handler) testSettings(c *gin.Context) {
	if !h.authorizedSettings(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	var input settingsInput
	_ = c.ShouldBindJSON(&input)
	current, _ := h.loadSettings(c.Request.Context())
	if strings.TrimSpace(input.ServerURL) == "" && current != nil {
		input.ServerURL = current.ServerURL
	}
	if strings.TrimSpace(input.APIToken) == "" && current != nil {
		input.APIToken = current.APIToken
	}
	if !validHTTPURL(input.ServerURL) || strings.TrimSpace(input.APIToken) == "" {
		c.JSON(422, gin.H{"connected": false, "message": "Server URL and API token are required."})
		return
	}
	client, err := mattermost.New(mattermost.Config{URL: input.ServerURL, Token: input.APIToken, Timeout: 5 * time.Second, RetryCount: 0})
	if err != nil {
		c.JSON(422, gin.H{"connected": false, "message": "Invalid Mattermost URL."})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()
	_, err = client.GetUser(ctx, "me")
	if err != nil {
		c.JSON(200, gin.H{"connected": false, "message": "Mattermost connection failed."})
		return
	}
	c.JSON(200, gin.H{"connected": true, "message": "Mattermost connection succeeded."})
}

type settingsRecord struct {
	ID                   int64
	ServerURL            string
	PublicURL            sql.NullString
	APIToken             string
	DefaultSettings      []byte
	IsActive             bool
	CreatedAt, UpdatedAt sql.NullTime
}

func (h handler) loadSettings(ctx context.Context) (*settingsRecord, error) {
	row := h.d.DB.QueryRowContext(ctx, `SELECT id,server_url,public_url,api_token,COALESCE(default_settings, '{}'::jsonb),is_active,created_at,updated_at FROM mattermost_configs ORDER BY is_active DESC,updated_at DESC,id DESC LIMIT 1`)
	return scanSettings(row)
}
func (h handler) loadSettingsByID(ctx context.Context, id int64) (*settingsRecord, error) {
	return scanSettings(h.d.DB.QueryRowContext(ctx, `SELECT id,server_url,public_url,api_token,COALESCE(default_settings, '{}'::jsonb),is_active,created_at,updated_at FROM mattermost_configs WHERE id=$1`, id))
}
func scanSettings(row interface{ Scan(...any) error }) (*settingsRecord, error) {
	var r settingsRecord
	err := row.Scan(&r.ID, &r.ServerURL, &r.PublicURL, &r.APIToken, &r.DefaultSettings, &r.IsActive, &r.CreatedAt, &r.UpdatedAt)
	return &r, err
}
func safeSettings(r *settingsRecord) gin.H {
	var defaults any = gin.H{}
	_ = json.Unmarshal(r.DefaultSettings, &defaults)
	return gin.H{"id": r.ID, "server_url": r.ServerURL, "public_url": nullable(r.PublicURL), "default_settings": defaults, "is_active": r.IsActive, "token_configured": r.APIToken != "", "created_at": nullableTimeValue(r.CreatedAt), "updated_at": nullableTimeValue(r.UpdatedAt)}
}
func (h handler) authorizedSettings(r *http.Request) bool {
	return h.hasSectionPermission(r, "settings.mattermost.view")
}
func (h handler) manageSettings(r *http.Request) bool {
	return h.hasSectionPermission(r, "settings.mattermost.manage")
}
func validHTTPURL(value string) bool {
	u, err := url.ParseRequestURI(strings.TrimSpace(value))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
func nullableTimeValue(value sql.NullTime) any {
	if value.Valid {
		return value.Time
	}
	return nil
}
func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}
