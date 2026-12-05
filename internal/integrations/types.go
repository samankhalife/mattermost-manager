// Package integrations manages external provider connections without exposing credentials.
package integrations

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type Provider string

const (
	ProviderJiraCloud      Provider = "jira_cloud"
	ProviderJiraDataCenter Provider = "jira_data_center"
	ProviderMattermost     Provider = "mattermost"
)

type Status string

const (
	StatusUnknown   Status = "unknown"
	StatusConnected Status = "connected"
	StatusDegraded  Status = "degraded"
	StatusFailed    Status = "failed"
)

type CredentialType string

const (
	CredentialJiraAPIToken    CredentialType = "jira_api_token"
	CredentialMattermostToken CredentialType = "mattermost_token"
	CredentialWebhookSecret   CredentialType = "webhook_secret"
)

type Integration struct {
	ID               int64           `json:"id"`
	Name             string          `json:"name"`
	Provider         Provider        `json:"provider"`
	BaseURL          string          `json:"base_url"`
	PublicURL        string          `json:"public_url,omitempty"`
	Enabled          bool            `json:"enabled"`
	Status           Status          `json:"status"`
	Configuration    json.RawMessage `json:"configuration"`
	LastTestedAt     *time.Time      `json:"last_tested_at,omitempty"`
	LastSuccessAt    *time.Time      `json:"last_success_at,omitempty"`
	LastErrorCode    string          `json:"last_error_code,omitempty"`
	LastErrorMessage string          `json:"last_error_message,omitempty"`
	CreatedBy        int64           `json:"created_by"`
	UpdatedBy        int64           `json:"updated_by"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	DeletedAt        *time.Time      `json:"-"`
	Credentials      []CredentialDTO `json:"credentials,omitempty"`
}

type CredentialDTO struct {
	Type       CredentialType `json:"type"`
	Configured bool           `json:"configured"`
	Hint       string         `json:"hint,omitempty"`
	KeyVersion int            `json:"key_version,omitempty"`
	RotatedAt  *time.Time     `json:"rotated_at,omitempty"`
	UpdatedBy  int64          `json:"updated_by,omitempty"`
}

type CreateInput struct {
	Name          string
	Provider      Provider
	BaseURL       string
	PublicURL     string
	Enabled       bool
	Configuration json.RawMessage
	ActorID       int64
}

type UpdateInput struct {
	Name          string
	BaseURL       string
	PublicURL     string
	Enabled       bool
	Configuration json.RawMessage
	ActorID       int64
}

type EncryptedCredential struct {
	Ciphertext []byte
	Nonce      []byte
	KeyVersion int
	Hint       string
}

func (p Provider) Valid() bool {
	return p == ProviderJiraCloud || p == ProviderJiraDataCenter || p == ProviderMattermost
}

func (c CredentialType) ValidFor(provider Provider) bool {
	switch provider {
	case ProviderJiraCloud, ProviderJiraDataCenter:
		return c == CredentialJiraAPIToken || c == CredentialWebhookSecret
	case ProviderMattermost:
		return c == CredentialMattermostToken || c == CredentialWebhookSecret
	default:
		return false
	}
}

func NormalizeHTTPSURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return "", errors.New("integration URL must be an absolute HTTPS URL")
	}
	if parsed.User != nil {
		return "", errors.New("integration URL must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("integration URL must not contain a query or fragment")
	}
	parsed.Path = strings.TrimRight(parsed.EscapedPath(), "/")
	parsed.RawPath = ""
	return parsed.String(), nil
}

func ValidateCreate(input *CreateInput) error {
	if input == nil {
		return errors.New("integration input is required")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 120 {
		return errors.New("integration name must be between 1 and 120 characters")
	}
	if !input.Provider.Valid() {
		return errors.New("integration provider is invalid")
	}
	if input.ActorID < 1 {
		return errors.New("integration actor is required")
	}
	base, err := NormalizeHTTPSURL(input.BaseURL)
	if err != nil {
		return err
	}
	input.BaseURL = base
	if strings.TrimSpace(input.PublicURL) != "" {
		publicURL, err := NormalizeHTTPSURL(input.PublicURL)
		if err != nil {
			return fmt.Errorf("public URL: %w", err)
		}
		input.PublicURL = publicURL
	}
	if len(input.Configuration) == 0 {
		input.Configuration = json.RawMessage(`{}`)
	}
	if !json.Valid(input.Configuration) {
		return errors.New("integration configuration must be valid JSON")
	}
	return nil
}

func ValidateUpdate(input *UpdateInput) error {
	if input == nil {
		return errors.New("integration input is required")
	}
	create := CreateInput{Name: input.Name, Provider: ProviderJiraCloud, BaseURL: input.BaseURL, PublicURL: input.PublicURL, Configuration: input.Configuration, ActorID: input.ActorID}
	if err := ValidateCreate(&create); err != nil {
		return err
	}
	input.Name, input.BaseURL, input.PublicURL, input.Configuration = create.Name, create.BaseURL, create.PublicURL, create.Configuration
	return nil
}
