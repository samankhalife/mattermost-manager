package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/integrations"
)

type fakeIntegrationSettings struct {
	values         map[int64]integrations.Integration
	created        integrations.CreateInput
	updated        integrations.UpdateInput
	credentialType integrations.CredentialType
	secret         string
	deletedID      int64
	err            error
}

func (f *fakeIntegrationSettings) Create(_ context.Context, input integrations.CreateInput) (integrations.Integration, error) {
	f.created = input
	if f.err != nil {
		return integrations.Integration{}, f.err
	}
	value := integrations.Integration{ID: 8, Name: input.Name, Provider: input.Provider, BaseURL: input.BaseURL, PublicURL: input.PublicURL, Enabled: input.Enabled, Status: integrations.StatusUnknown, Configuration: input.Configuration, CreatedBy: input.ActorID, UpdatedBy: input.ActorID, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if f.values == nil {
		f.values = map[int64]integrations.Integration{}
	}
	f.values[value.ID] = value
	return value, nil
}
func (f *fakeIntegrationSettings) Get(_ context.Context, id int64) (integrations.Integration, error) {
	if f.err != nil {
		return integrations.Integration{}, f.err
	}
	value, ok := f.values[id]
	if !ok {
		return integrations.Integration{}, sql.ErrNoRows
	}
	return value, nil
}
func (f *fakeIntegrationSettings) List(context.Context) ([]integrations.Integration, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]integrations.Integration, 0, len(f.values))
	for _, value := range f.values {
		out = append(out, value)
	}
	return out, nil
}
func (f *fakeIntegrationSettings) Update(_ context.Context, id int64, input integrations.UpdateInput) (integrations.Integration, error) {
	f.updated = input
	if f.err != nil {
		return integrations.Integration{}, f.err
	}
	value, ok := f.values[id]
	if !ok {
		return integrations.Integration{}, sql.ErrNoRows
	}
	value.Name, value.BaseURL, value.PublicURL, value.Enabled, value.Configuration = input.Name, input.BaseURL, input.PublicURL, input.Enabled, input.Configuration
	f.values[id] = value
	return value, nil
}
func (f *fakeIntegrationSettings) Delete(_ context.Context, id, _ int64) error {
	f.deletedID = id
	if f.err != nil {
		return f.err
	}
	if _, ok := f.values[id]; !ok {
		return sql.ErrNoRows
	}
	delete(f.values, id)
	return nil
}
func (f *fakeIntegrationSettings) SetCredential(_ context.Context, id, actorID int64, _ integrations.Provider, typ integrations.CredentialType, secret string) (integrations.CredentialDTO, error) {
	f.credentialType, f.secret = typ, secret
	if f.err != nil {
		return integrations.CredentialDTO{}, f.err
	}
	credential := integrations.CredentialDTO{Type: typ, Configured: true, Hint: "••••cret", KeyVersion: 1, UpdatedBy: actorID}
	value := f.values[id]
	value.Credentials = []integrations.CredentialDTO{credential}
	f.values[id] = value
	return credential, nil
}
func (f *fakeIntegrationSettings) RemoveCredential(_ context.Context, id, _ int64, typ integrations.CredentialType) error {
	f.credentialType = typ
	if f.err != nil {
		return f.err
	}
	value, ok := f.values[id]
	if !ok {
		return sql.ErrNoRows
	}
	value.Credentials = nil
	f.values[id] = value
	return nil
}

func integrationContext(method, path, body string, principal auth.Principal, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	context.Request = withPrincipal(request, principal)
	context.Params = params
	return context, recorder
}

func integrationPrincipal(permissions ...string) auth.Principal {
	principal := auth.Principal{AgentID: 42, Permissions: map[string]struct{}{}}
	for _, permission := range permissions {
		principal.Permissions[permission] = struct{}{}
	}
	return principal
}

func TestIntegrationListRequiresViewPermission(t *testing.T) {
	api := &integrationHTTP{service: &fakeIntegrationSettings{}}
	context, response := integrationContext(http.MethodGet, "/", "", integrationPrincipal(), nil)
	api.list(context)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestIntegrationCreateStoresWriteOnlyCredentialAndRedactsResponse(t *testing.T) {
	service := &fakeIntegrationSettings{}
	api := &integrationHTTP{service: service}
	context, response := integrationContext(http.MethodPost, "/", `{"name":"Jira","provider":"jira_cloud","base_url":"https://company.atlassian.net","enabled":true,"configuration":{"preview_enabled":true},"credentials":{"api_token":"top-secret"}}`, integrationPrincipal("settings.integrations.manage"), nil)
	api.create(context)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if service.created.ActorID != 42 || service.credentialType != integrations.CredentialJiraAPIToken || service.secret != "top-secret" {
		t.Fatalf("create=%+v credential=%s secret=%q", service.created, service.credentialType, service.secret)
	}
	body := response.Body.String()
	for _, forbidden := range []string{"top-secret", "ciphertext", "nonce"} {
		if bytes.Contains([]byte(body), []byte(forbidden)) {
			t.Fatalf("response leaked %q: %s", forbidden, body)
		}
	}
	if !bytes.Contains([]byte(body), []byte(`"credentials_configured":true`)) {
		t.Fatalf("missing redacted credential state: %s", body)
	}
}

func TestIntegrationUpdatePreservesCredentialAndRejectsProviderChange(t *testing.T) {
	service := &fakeIntegrationSettings{values: map[int64]integrations.Integration{8: {ID: 8, Name: "Jira", Provider: integrations.ProviderJiraCloud, BaseURL: "https://old.example", Enabled: true, Configuration: json.RawMessage(`{}`)}}}
	api := &integrationHTTP{service: service}
	params := gin.Params{{Key: "id", Value: "8"}}
	context, response := integrationContext(http.MethodPatch, "/8", `{"name":"Updated","provider":"mattermost","base_url":"https://new.example"}`, integrationPrincipal("settings.integrations.manage"), params)
	api.update(context)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if service.secret != "" {
		t.Fatal("empty credential should not be stored")
	}
}

func TestIntegrationGetMapsNotFoundAndServerErrorsWithoutLeaking(t *testing.T) {
	api := &integrationHTTP{service: &fakeIntegrationSettings{values: map[int64]integrations.Integration{}}}
	params := gin.Params{{Key: "id", Value: "9"}}
	context, response := integrationContext(http.MethodGet, "/9", "", integrationPrincipal("settings.integrations.view"), params)
	api.get(context)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}

	api.service = &fakeIntegrationSettings{err: errors.New("database contains top-secret")}
	context, response = integrationContext(http.MethodGet, "/9", "", integrationPrincipal("settings.integrations.view"), params)
	api.get(context)
	if response.Code != http.StatusInternalServerError || bytes.Contains(response.Body.Bytes(), []byte("top-secret")) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestIntegrationCredentialRotationUsesDedicatedPermission(t *testing.T) {
	service := &fakeIntegrationSettings{values: map[int64]integrations.Integration{8: {ID: 8, Provider: integrations.ProviderMattermost}}}
	api := &integrationHTTP{service: service}
	params := gin.Params{{Key: "id", Value: "8"}}
	context, response := integrationContext(http.MethodPost, "/8/credentials", `{"type":"mattermost_token","secret":"token-value"}`, integrationPrincipal("settings.integrations.manage"), params)
	api.setCredential(context)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	context, response = integrationContext(http.MethodPost, "/8/credentials", `{"type":"mattermost_token","secret":"token-value"}`, integrationPrincipal("settings.integrations.credentials.rotate"), params)
	api.setCredential(context)
	if response.Code != http.StatusOK || service.secret != "token-value" {
		t.Fatalf("status=%d body=%s secret=%q", response.Code, response.Body.String(), service.secret)
	}
	if bytes.Contains(response.Body.Bytes(), []byte("token-value")) {
		t.Fatalf("response leaked secret: %s", response.Body.String())
	}
}

func TestIntegrationTestFailsClosedUntilTesterIsWired(t *testing.T) {
	api := &integrationHTTP{service: &fakeIntegrationSettings{}}
	context, response := integrationContext(http.MethodPost, "/test", `{}`, integrationPrincipal("settings.integrations.sync"), nil)
	api.test(context)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
