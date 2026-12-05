// Package providers verifies external integration credentials without exposing secrets.
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 1 << 20

type Provider string

const (
	ProviderJiraCloud      Provider = "jira_cloud"
	ProviderJiraDataCenter Provider = "jira_data_center"
	ProviderMattermost     Provider = "mattermost"
)

type AuthMode string

const (
	AuthBearer AuthMode = "bearer"
	AuthBasic  AuthMode = "basic"
)

// Request contains ephemeral credentials used only for one connection test.
type Request struct {
	Provider   Provider
	BaseURL    string
	Username   string
	Secret     string
	AuthMode   AuthMode
	APIVersion string
}

type Result struct {
	Status         string        `json:"status"`
	Identity       string        `json:"identity,omitempty"`
	AccountID      string        `json:"account_id,omitempty"`
	ServerVersion  string        `json:"server_version,omitempty"`
	DeploymentType string        `json:"deployment_type,omitempty"`
	Latency        time.Duration `json:"-"`
	LatencyMS      int64         `json:"latency_ms"`
}

// ProviderError is safe to return to callers and never includes credentials or response bodies.
type ProviderError struct {
	Code       string
	StatusCode int
	RetryAfter time.Duration
}

func (e *ProviderError) Error() string {
	if e == nil {
		return "integration connection test failed"
	}
	return "integration connection test failed: " + e.Code
}

type Tester struct {
	Client  *http.Client
	Timeout time.Duration
}

func NewTester(client *http.Client, timeout time.Duration) *Tester {
	if client == nil {
		client = &http.Client{}
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Tester{Client: client, Timeout: timeout}
}

func (t *Tester) Test(ctx context.Context, input Request) (Result, error) {
	base, err := normalizeBaseURL(input.BaseURL)
	if err != nil {
		return Result{}, err
	}
	path, err := testPath(input.Provider, input.APIVersion)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(input.Secret) == "" {
		return Result{}, errors.New("integration credential is required")
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return Result{}, errors.New("create integration test request")
	}
	applyAuth(req, input)
	client := *t.Client
	client.Timeout = t.Timeout
	client.CheckRedirect = sameOriginRedirect(req.URL)
	started := time.Now()
	response, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Result{}, &ProviderError{Code: "timeout"}
		}
		return Result{}, &ProviderError{Code: "request_failed"}
	}
	defer response.Body.Close()
	latency := time.Since(started)
	if response.StatusCode != http.StatusOK {
		providerErr := &ProviderError{Code: statusCode(response.StatusCode), StatusCode: response.StatusCode}
		if response.StatusCode == http.StatusTooManyRequests {
			providerErr.RetryAfter = parseRetryAfter(response.Header.Get("Retry-After"))
		}
		return Result{}, providerErr
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return Result{}, &ProviderError{Code: "invalid_response"}
	}
	if len(body) > maxResponseBytes {
		return Result{}, &ProviderError{Code: "response_too_large"}
	}
	result, err := decodeIdentity(input.Provider, body)
	if err != nil {
		return Result{}, &ProviderError{Code: "invalid_response"}
	}
	result.Status = "connected"
	result.Latency = latency
	result.LatencyMS = latency.Milliseconds()
	return result, nil
}

func normalizeBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return "", errors.New("integration base URL must be an absolute HTTPS URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("integration base URL must not contain query or fragment")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed.String(), nil
}

func testPath(provider Provider, version string) (string, error) {
	switch provider {
	case ProviderJiraCloud:
		return "/rest/api/3/myself", nil
	case ProviderJiraDataCenter:
		switch strings.TrimSpace(version) {
		case "", "2":
			return "/rest/api/2/myself", nil
		case "latest":
			return "/rest/api/latest/myself", nil
		default:
			return "", errors.New("Jira Data Center API version must be 2 or latest")
		}
	case ProviderMattermost:
		return "/api/v4/users/me", nil
	default:
		return "", errors.New("unsupported integration provider")
	}
}

func applyAuth(req *http.Request, input Request) {
	if input.Provider == ProviderJiraCloud || input.AuthMode == AuthBasic {
		req.SetBasicAuth(input.Username, input.Secret)
		return
	}
	req.Header.Set("Authorization", "Bearer "+input.Secret)
}

func sameOriginRedirect(origin *url.URL) func(*http.Request, []*http.Request) error {
	return func(next *http.Request, _ []*http.Request) error {
		if next.URL.Scheme != "https" || !strings.EqualFold(next.URL.Host, origin.Host) {
			return errors.New("integration redirect rejected")
		}
		return nil
	}
}

func statusCode(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusTooManyRequests:
		return "rate_limited"
	default:
		if status >= 500 {
			return "provider_unavailable"
		}
		return "unexpected_status"
	}
}

func parseRetryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return time.Until(at).Round(time.Second)
	}
	return 0
}

func decodeIdentity(provider Provider, body []byte) (Result, error) {
	var source map[string]any
	if err := json.Unmarshal(body, &source); err != nil {
		return Result{}, err
	}
	stringValue := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := source[key].(string); ok && value != "" {
				return value
			}
		}
		return ""
	}
	result := Result{Identity: stringValue("displayName", "username", "name", "email")}
	if provider == ProviderMattermost {
		result.AccountID = stringValue("id")
	} else {
		result.AccountID = stringValue("accountId", "key", "name")
	}
	result.ServerVersion = stringValue("serverVersion", "version")
	result.DeploymentType = stringValue("deploymentType")
	if result.Identity == "" && result.AccountID == "" {
		return Result{}, fmt.Errorf("provider identity is missing")
	}
	return result, nil
}
