package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCanonicalSettingsRoutesRequireJWT(t *testing.T) {
	h := NewHandler(Dependencies{})
	for _, path := range []string{
		"/api/v1/settings/mattermost",
		"/api/v1/settings/realtime-ingestion",
		"/api/v1/settings/system-health",
	} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
}

func TestLegacySettingsRoutesRemainRegistered(t *testing.T) {
	h := NewHandler(Dependencies{})
	for _, path := range []string{"/api/v1/settings", "/api/v1/system/runtime-health"} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
}
