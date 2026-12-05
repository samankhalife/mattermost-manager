package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/integrations"
)

type integrationSettingsService interface {
	Create(context.Context, integrations.CreateInput) (integrations.Integration, error)
	Get(context.Context, int64) (integrations.Integration, error)
	List(context.Context) ([]integrations.Integration, error)
	Update(context.Context, int64, integrations.UpdateInput) (integrations.Integration, error)
	Delete(context.Context, int64, int64) error
	SetCredential(context.Context, int64, int64, integrations.Provider, integrations.CredentialType, string) (integrations.CredentialDTO, error)
	RemoveCredential(context.Context, int64, int64, integrations.CredentialType) error
}

type integrationConnectionTester interface {
	TestIntegration(context.Context, *integrations.Integration, integrationRequest) (any, error)
}

type integrationHTTP struct {
	service integrationSettingsService
	tester  integrationConnectionTester
}

type integrationCredentialsRequest struct {
	Email         string `json:"email"`
	Username      string `json:"username"`
	APIToken      string `json:"api_token"`
	PersonalToken string `json:"personal_token"`
	Password      string `json:"password"`
	Token         string `json:"token"`
	WebhookSecret string `json:"webhook_secret"`
}

type integrationRequest struct {
	Name          string                        `json:"name"`
	Provider      integrations.Provider         `json:"provider"`
	BaseURL       string                        `json:"base_url"`
	PublicURL     string                        `json:"public_url"`
	Enabled       *bool                         `json:"enabled"`
	Configuration json.RawMessage               `json:"configuration"`
	Credentials   integrationCredentialsRequest `json:"credentials"`
}

type credentialRequest struct {
	Type   integrations.CredentialType `json:"type"`
	Secret string                      `json:"secret"`
}

func integrationHTTPForHandler(h handler) *integrationHTTP {
	if h.d.Integrations == nil {
		return nil
	}
	return &integrationHTTP{service: h.d.Integrations, tester: h.d.IntegrationTester}
}

func (h handler) integrationList(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.list(c)
}

func (h handler) integrationCreate(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.create(c)
}

func (h handler) integrationGet(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.get(c)
}

func (h handler) integrationUpdate(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.update(c)
}

func (h handler) integrationDelete(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.delete(c)
}

func (h handler) integrationSetCredential(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.setCredential(c)
}

func (h handler) integrationRemoveCredential(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.removeCredential(c)
}

func (h handler) integrationTest(c *gin.Context) {
	api := integrationHTTPForHandler(h)
	if api == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integrations unavailable"})
		return
	}
	api.test(c)
}

func (api *integrationHTTP) list(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.view") {
		return
	}
	values, err := api.service.List(c.Request.Context())
	if err != nil {
		integrationFailure(c, err)
		return
	}
	if values == nil {
		values = []integrations.Integration{}
	}
	c.JSON(http.StatusOK, gin.H{"data": integrationResponses(values)})
}

func (api *integrationHTTP) get(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.view") {
		return
	}
	id, ok := integrationID(c)
	if !ok {
		return
	}
	value, err := api.service.Get(c.Request.Context(), id)
	if err != nil {
		integrationFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": integrationResponse(value)})
}

func (api *integrationHTTP) create(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.manage") {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	var input integrationRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		integrationBadRequest(c, "invalid integration request")
		return
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	value, err := api.service.Create(c.Request.Context(), integrations.CreateInput{Name: input.Name, Provider: input.Provider, BaseURL: input.BaseURL, PublicURL: input.PublicURL, Enabled: enabled, Configuration: input.Configuration, ActorID: principal.AgentID})
	if err != nil {
		integrationBadRequest(c, err.Error())
		return
	}
	if err := api.persistInlineCredentials(c.Request.Context(), &value, principal.AgentID, input.Credentials); err != nil {
		integrationFailure(c, err)
		return
	}
	value, err = api.service.Get(c.Request.Context(), value.ID)
	if err != nil {
		integrationFailure(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": integrationResponse(value)})
}

func (api *integrationHTTP) update(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.manage") {
		return
	}
	id, ok := integrationID(c)
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	current, err := api.service.Get(c.Request.Context(), id)
	if err != nil {
		integrationFailure(c, err)
		return
	}
	var input integrationRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		integrationBadRequest(c, "invalid integration request")
		return
	}
	if input.Provider != "" && input.Provider != current.Provider {
		integrationBadRequest(c, "integration provider cannot be changed")
		return
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = current.Name
	}
	if strings.TrimSpace(input.BaseURL) == "" {
		input.BaseURL = current.BaseURL
	}
	if input.PublicURL == "" {
		input.PublicURL = current.PublicURL
	}
	if len(input.Configuration) == 0 {
		input.Configuration = current.Configuration
	}
	enabled := current.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	value, err := api.service.Update(c.Request.Context(), id, integrations.UpdateInput{Name: input.Name, BaseURL: input.BaseURL, PublicURL: input.PublicURL, Enabled: enabled, Configuration: input.Configuration, ActorID: principal.AgentID})
	if err != nil {
		integrationBadRequest(c, err.Error())
		return
	}
	if err := api.persistInlineCredentials(c.Request.Context(), &value, principal.AgentID, input.Credentials); err != nil {
		integrationFailure(c, err)
		return
	}
	value, err = api.service.Get(c.Request.Context(), id)
	if err != nil {
		integrationFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": integrationResponse(value)})
}

func (api *integrationHTTP) delete(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.manage") {
		return
	}
	id, ok := integrationID(c)
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	if err := api.service.Delete(c.Request.Context(), id, principal.AgentID); err != nil {
		integrationFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (api *integrationHTTP) setCredential(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.credentials.rotate") {
		return
	}
	id, ok := integrationID(c)
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	value, err := api.service.Get(c.Request.Context(), id)
	if err != nil {
		integrationFailure(c, err)
		return
	}
	var input credentialRequest
	if c.ShouldBindJSON(&input) != nil || strings.TrimSpace(input.Secret) == "" {
		integrationBadRequest(c, "credential type and secret are required")
		return
	}
	credential, err := api.service.SetCredential(c.Request.Context(), id, principal.AgentID, value.Provider, input.Type, input.Secret)
	if err != nil {
		integrationBadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": credential})
}

func (api *integrationHTTP) removeCredential(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.credentials.rotate") {
		return
	}
	id, ok := integrationID(c)
	if !ok {
		return
	}
	principal, _ := requestPrincipal(c.Request)
	typ := integrations.CredentialType(strings.TrimSpace(c.Param("type")))
	if typ == "" {
		integrationBadRequest(c, "credential type is required")
		return
	}
	if err := api.service.RemoveCredential(c.Request.Context(), id, principal.AgentID, typ); err != nil {
		integrationFailure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (api *integrationHTTP) test(c *gin.Context) {
	if !requireIntegrationPermission(c, "settings.integrations.sync") {
		return
	}
	if api.tester == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "integration connection testing is unavailable"})
		return
	}
	var input integrationRequest
	if err := c.ShouldBindJSON(&input); err != nil && c.Request.ContentLength != 0 {
		integrationBadRequest(c, "invalid integration test request")
		return
	}
	var current *integrations.Integration
	if rawID := strings.TrimSpace(c.Param("id")); rawID != "" {
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id < 1 {
			integrationBadRequest(c, "invalid integration ID")
			return
		}
		value, err := api.service.Get(c.Request.Context(), id)
		if err != nil {
			integrationFailure(c, err)
			return
		}
		current = &value
	}
	result, err := api.tester.TestIntegration(c.Request.Context(), current, input)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"status": "failed", "message": "connection test failed"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func (api *integrationHTTP) persistInlineCredentials(ctx context.Context, value *integrations.Integration, actorID int64, input integrationCredentialsRequest) error {
	var credentials []struct {
		typ    integrations.CredentialType
		secret string
	}
	switch value.Provider {
	case integrations.ProviderJiraCloud:
		credentials = append(credentials, struct {
			typ    integrations.CredentialType
			secret string
		}{integrations.CredentialJiraAPIToken, input.APIToken})
	case integrations.ProviderJiraDataCenter:
		secret := input.PersonalToken
		if strings.TrimSpace(secret) == "" {
			secret = input.Password
		}
		credentials = append(credentials, struct {
			typ    integrations.CredentialType
			secret string
		}{integrations.CredentialJiraAPIToken, secret})
	case integrations.ProviderMattermost:
		credentials = append(credentials, struct {
			typ    integrations.CredentialType
			secret string
		}{integrations.CredentialMattermostToken, input.Token})
	}
	credentials = append(credentials, struct {
		typ    integrations.CredentialType
		secret string
	}{integrations.CredentialWebhookSecret, input.WebhookSecret})
	for _, item := range credentials {
		if strings.TrimSpace(item.secret) == "" {
			continue
		}
		if _, err := api.service.SetCredential(ctx, value.ID, actorID, value.Provider, item.typ, item.secret); err != nil {
			return err
		}
	}
	return nil
}

func integrationResponses(values []integrations.Integration) []gin.H {
	out := make([]gin.H, 0, len(values))
	for _, value := range values {
		out = append(out, integrationResponse(value))
	}
	return out
}

func integrationResponse(value integrations.Integration) gin.H {
	response := gin.H{
		"id": value.ID, "name": value.Name, "provider": value.Provider,
		"base_url": value.BaseURL, "public_url": value.PublicURL,
		"enabled": value.Enabled, "status": value.Status,
		"configuration": value.Configuration, "last_tested_at": value.LastTestedAt,
		"last_success_at": value.LastSuccessAt, "last_error_code": value.LastErrorCode,
		"last_error_message": value.LastErrorMessage, "created_at": value.CreatedAt,
		"updated_at": value.UpdatedAt, "credentials": value.Credentials,
	}
	if len(value.Credentials) > 0 {
		response["credentials_configured"] = true
		response["credential_hint"] = value.Credentials[0].Hint
		response["credentials_updated_at"] = value.Credentials[0].RotatedAt
	} else {
		response["credentials_configured"] = false
	}
	return response
}

func requireIntegrationPermission(c *gin.Context, permission string) bool {
	principal, ok := requestPrincipal(c.Request)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return false
	}
	if !principal.HasPermission(permission) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return false
	}
	return true
}

func integrationID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id < 1 {
		integrationBadRequest(c, "invalid integration ID")
		return 0, false
	}
	return id, true
}

func integrationBadRequest(c *gin.Context, message string) {
	c.JSON(http.StatusBadRequest, gin.H{"message": message})
}

func integrationFailure(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "integration not found"})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"message": "integration operation failed"})
}
