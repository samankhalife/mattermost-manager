package mattermost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPClientGetsUserByUsername(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v4/users/username/survey-bot" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"bot-1","username":"survey-bot","is_bot":true}`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.GetUserByUsername(context.Background(), "survey-bot")
	if err != nil || user.ID != "bot-1" || !user.IsBot {
		t.Fatalf("user=%+v err=%v", user, err)
	}
}

func TestHTTPClientCreatesInteractiveSurveyPost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v4/posts" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		props, ok := payload["props"].(map[string]any)
		if !ok || props["attachments"] == nil {
			t.Fatalf("payload=%v", payload)
		}
		_, _ = w.Write([]byte(`{"id":"post-1","channel_id":"channel-1"}`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	post, err := client.CreatePost(context.Background(), Post{ChannelID: "channel-1", Message: "Rate us", Props: map[string]any{"attachments": []any{map[string]any{"actions": []any{map[string]any{"name": "⭐ 5"}}}}}})
	if err != nil || post.ID != "post-1" {
		t.Fatalf("post=%+v err=%v", post, err)
	}
}

func TestHTTPClientUpdatesPost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v4/posts/post-1" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["id"] != "post-1" || payload["message"] != "thanks" {
			t.Fatalf("payload=%v", payload)
		}
		_, _ = w.Write([]byte(`{"id":"post-1","message":"thanks"}`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	post, err := client.UpdatePost(context.Background(), Post{ID: "post-1", Message: "thanks", Props: map[string]any{"from_manager_bot": true}})
	if err != nil || post.ID != "post-1" {
		t.Fatalf("post=%+v err=%v", post, err)
	}
}

func TestHTTPClientListsChannelMembers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v4/channels/channel-1/members" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "200" {
			t.Fatalf("request=%s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"user_id":"user-1","channel_id":"channel-1","roles":"channel_user"}]`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	members, err := client.ListChannelMembers(context.Background(), "channel-1", 2, 500)
	if err != nil || len(members) != 1 || members[0].UserID != "user-1" {
		t.Fatalf("members=%+v err=%v", members, err)
	}
}
