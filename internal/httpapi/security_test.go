package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthMiddlewareExcludesOperationalEndpoints(t *testing.T) {
	h := NewHandler(Dependencies{})
	for _, path := range []string{"/api/health", "/metrics"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d", path, w.Code)
		}
	}
}

func TestAuthMiddlewareRejectsMissingToken(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler(Dependencies{}).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/agents/", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestWebhookSecretIsIndependent(t *testing.T) {
	h := NewHandler(Dependencies{WebhookSecret: "webhook-secret", WebhookSecretRequired: true})
	request := httptest.NewRequest(http.MethodPost, "/api/mattermost/webhook", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, request)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("missing secret status=%d", w.Code)
	}
	request.Header.Set("X-Webhook-Secret", "webhook-secret")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, request)
	if w.Code == http.StatusUnauthorized {
		t.Fatal("valid webhook secret rejected")
	}
}
