package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

func TestHealth(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/health", nil)
	res := httptest.NewRecorder()
	NewHandler().ServeHTTP(res, req)
	if res.Code != 200 {
		t.Fatalf("status = %d", res.Code)
	}
	var body struct {
		Status    string `json:"status"`
		Timestamp string `json:"timestamp"`
		Service   string `json:"service"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ok" || body.Service != "Mattermost Manager API" {
		t.Fatalf("unexpected response: %+v", body)
	}
	if _, err := time.Parse(time.RFC3339, body.Timestamp); err != nil {
		t.Fatalf("timestamp is not RFC3339: %v", err)
	}
}
func TestUnavailableMattermostAdapter(t *testing.T) {
	_, err := (mattermost.UnavailableClient{}).CreateTeam(context.Background(), "a", "a", "", "I")
	if err != mattermost.ErrUnavailable {
		t.Fatalf("err = %v", err)
	}
}
