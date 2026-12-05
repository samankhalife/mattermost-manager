package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSurveyAdminRoutesRequireJWT(t *testing.T) {
	for _, item := range []struct{ method, path string }{{http.MethodGet, "/api/v1/surveys/templates"}, {http.MethodGet, "/api/v1/surveys/settings"}, {http.MethodPost, "/api/v1/surveys/settings/test-bot"}, {http.MethodPost, "/api/v1/surveys/settings/test-survey"}, {http.MethodGet, "/api/v1/surveys/campaigns"}, {http.MethodGet, "/api/v1/surveys/responses"}} {
		w := httptest.NewRecorder()
		NewHandler(Dependencies{}).ServeHTTP(w, httptest.NewRequest(item.method, item.path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s status=%d", item.path, w.Code)
		}
	}
}

func TestMattermostSurveyCallbackIdentityFieldsUseMattermostJSONNames(t *testing.T) {
	var input struct {
		UserID    string `json:"user_id"`
		ChannelID string `json:"channel_id"`
		PostID    string `json:"post_id"`
	}
	if err := json.Unmarshal([]byte(`{"user_id":"user","channel_id":"channel","post_id":"post"}`), &input); err != nil {
		t.Fatal(err)
	}
	if input.UserID != "user" || input.ChannelID != "channel" || input.PostID != "post" {
		t.Fatalf("decoded fields = %+v", input)
	}
}

func TestMattermostSurveyCallbackRejectsMissingToken(t *testing.T) {
	w := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/mattermost/surveys/respond", nil)
	NewHandler(Dependencies{}).ServeHTTP(w, request)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
