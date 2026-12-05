package providers

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tlsClient(server *httptest.Server) *http.Client {
	client := server.Client()
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: nil, InsecureSkipVerify: true} // Test server only.
	return client
}

func TestJiraDataCenterDefaultsToV2AndBearer(t *testing.T) {
	var path, authorization string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"displayName":"Data Center User","name":"dc-user","serverVersion":"9.12.1","deploymentType":"Data Center"}`))
	}))
	defer server.Close()
	result, err := NewTester(tlsClient(server), time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: server.URL, Secret: "pat-secret", AuthMode: AuthBearer})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/rest/api/2/myself" || authorization != "Bearer pat-secret" {
		t.Fatalf("path=%q authorization=%q", path, authorization)
	}
	if result.Identity != "Data Center User" {
		t.Fatalf("result=%+v", result)
	}
}

func TestJiraDataCenterLatestAndBasic(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/latest/myself" {
			t.Errorf("path=%q", r.URL.Path)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("operator:password"))
		if got := r.Header.Get("Authorization"); got != want {
			t.Errorf("authorization=%q", got)
		}
		_, _ = w.Write([]byte(`{"displayName":"Operator","name":"operator"}`))
	}))
	defer server.Close()
	_, err := NewTester(tlsClient(server), time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: server.URL, Username: "operator", Secret: "password", AuthMode: AuthBasic, APIVersion: "latest"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestJiraCloudAndMattermostEndpoints(t *testing.T) {
	for _, test := range []struct {
		provider Provider
		path     string
		user     string
		body     string
	}{
		{ProviderJiraCloud, "/rest/api/3/myself", "email@example.test", `{"displayName":"Cloud User","accountId":"abc"}`},
		{ProviderMattermost, "/api/v4/users/me", "", `{"username":"bot","id":"u1"}`},
	} {
		t.Run(string(test.provider), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != test.path {
					t.Errorf("path=%q", r.URL.Path)
				}
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			_, err := NewTester(tlsClient(server), time.Second).Test(context.Background(), Request{Provider: test.provider, BaseURL: server.URL, Username: test.user, Secret: "secret"})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProviderErrorsAreSanitized(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "12")
		http.Error(w, "secret provider body", http.StatusTooManyRequests)
	}))
	defer server.Close()
	_, err := NewTester(tlsClient(server), time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: server.URL, Secret: "top-secret"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.RetryAfter != 12*time.Second {
		t.Fatalf("err=%v", err)
	}
	if strings.Contains(err.Error(), "top-secret") || strings.Contains(err.Error(), "secret provider body") {
		t.Fatalf("error leaked sensitive data: %v", err)
	}
}

func TestRejectsUnsafeURLRedirectAndOversizedBody(t *testing.T) {
	if _, err := NewTester(nil, time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: "http://jira.internal", Secret: "secret"}); err == nil {
		t.Fatal("expected HTTP URL rejection")
	}
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, "https://example.com/rest/api/2/myself", http.StatusFound)
	}))
	defer redirect.Close()
	if _, err := NewTester(tlsClient(redirect), time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: redirect.URL, Secret: "secret"}); err == nil {
		t.Fatal("expected cross-origin redirect rejection")
	}
	large := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"displayName":"` + strings.Repeat("x", maxResponseBytes) + `"}`))
	}))
	defer large.Close()
	_, err := NewTester(tlsClient(large), time.Second).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: large.URL, Secret: "secret"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "response_too_large" {
		t.Fatalf("err=%v", err)
	}
}

func TestTimeout(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"displayName":"slow"}`))
	}))
	defer server.Close()
	_, err := NewTester(tlsClient(server), 10*time.Millisecond).Test(context.Background(), Request{Provider: ProviderJiraDataCenter, BaseURL: server.URL, Secret: "secret"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "timeout" {
		t.Fatalf("err=%v", err)
	}
}
