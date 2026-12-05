package mattermost

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPClientCreatesUserAndAuthenticates(t *testing.T) {
	var gotAuth string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/v4/users" {
			t.Errorf("path=%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"u1","username":"alice"}`))
	}))
	defer s.Close()
	c, e := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	id, e := c.CreateUser(context.Background(), "alice", "a@example.test", "not-secret", "Alice", false)
	if e != nil || id != "u1" {
		t.Fatalf("id=%q err=%v", id, e)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth=%q", gotAuth)
	}
}
func TestHTTPClientCreatesDirectoryUser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v4/users" {
			t.Fatalf("request=%s %s", r.Method, r.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["username"] != "alice" || payload["email"] != "alice@example.test" || payload["password"] != "not-secret" || payload["first_name"] != "Alice" || payload["last_name"] != "Example" || payload["is_bot"] != false {
			t.Fatalf("payload=%v", payload)
		}
		_, _ = w.Write([]byte(`{"id":"u1","username":"alice","email":"alice@example.test","first_name":"Alice","last_name":"Example"}`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.CreateDirectoryUser(context.Background(), CreateUserInput{Username: "alice", Email: "alice@example.test", Password: "not-secret", FirstName: "Alice", LastName: "Example"})
	if err != nil || user.ID != "u1" || user.LastName != "Example" {
		t.Fatalf("user=%+v err=%v", user, err)
	}
}

func TestHTTPClientSetsUserEmail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.EscapedPath() != "/api/v4/users/user%2Fone/patch" {
			t.Fatalf("request=%s %s", r.Method, r.URL.EscapedPath())
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["email"] != "new@example.test" || len(payload) != 1 {
			t.Fatalf("payload=%v", payload)
		}
		_, _ = w.Write([]byte(`{"id":"user/one","username":"alice","email":"new@example.test"}`))
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.SetUserEmail(context.Background(), "user/one", "new@example.test")
	if err != nil || user.Email != "new@example.test" {
		t.Fatalf("user=%+v err=%v", user, err)
	}
}

func TestHTTPClientSetsUserPassword(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.EscapedPath() != "/api/v4/users/user%2Fone/password" {
			t.Fatalf("request=%s %s", r.Method, r.URL.EscapedPath())
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["new_password"] != "new-secret" || len(payload) != 1 {
			t.Fatalf("payload=%v", payload)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client, err := New(Config{URL: server.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetUserPassword(context.Background(), "user/one", "new-secret"); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPClientListsUsersWithPagination(t *testing.T) {
	var gotAuth string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/v4/users" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "200" {
			t.Fatalf("request=%s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"id":"u1","username":"alice","email":"alice@example.test"}]`))
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	users, err := client.ListUsers(context.Background(), 2, 500)
	if err != nil || len(users) != 1 || users[0].Username != "alice" {
		t.Fatalf("users=%+v err=%v", users, err)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth=%q", gotAuth)
	}
}

func TestHTTPClientRetriesServerFailure(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(502)
			_, _ = w.Write([]byte(`{"message":"bad gateway"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"u1"}`))
	}))
	defer s.Close()
	c, _ := New(Config{URL: s.URL, Timeout: time.Second, RetryCount: 1, RetryDelay: time.Millisecond})
	_, e := c.GetUser(context.Background(), "u1")
	if e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls=%d", calls.Load())
	}
}
func TestHTTPClientDoesNotRetryUnsafeMutation(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"ambiguous mutation"}`))
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Timeout: time.Second, RetryCount: 3, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreatePost(context.Background(), Post{ChannelID: "channel-1", Message: "hello"}); err == nil {
		t.Fatal("expected mutation failure")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestHTTPClientRecreatesBodyForSafeRetries(t *testing.T) {
	var calls atomic.Int32
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, string(body))
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Timeout: time.Second, RetryCount: 1, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]bool
	if err = client.request(context.Background(), http.MethodGet, "retry-body", map[string]string{"cursor": "next"}, &response); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || bodies[0] == "" || bodies[1] != bodies[0] {
		t.Fatalf("bodies=%q", bodies)
	}
}

func TestHTTPClientListsCurrentUserVisibleChannels(t *testing.T) {
	requests := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.URL.Path {
		case "/api/v4/users/me/teams":
			if r.URL.Query().Get("page") != "0" || r.URL.Query().Get("per_page") != "200" {
				t.Fatalf("teams query=%s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":"t1","name":"team"}]`))
		case "/api/v4/users/me/teams/t1/channels":
			if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("per_page") != "200" {
				t.Fatalf("channels query=%s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":"c-private","team_id":"t1","type":"P"}]`))
		default:
			t.Fatalf("path=%s", r.URL.Path)
		}
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	teams, err := client.ListMyTeams(context.Background(), 0, 500)
	if err != nil || len(teams) != 1 || teams[0].ID != "t1" {
		t.Fatalf("teams=%+v err=%v", teams, err)
	}
	channels, err := client.ListMyTeamChannels(context.Background(), "t1", 1, 500)
	if err != nil || len(channels) != 1 || channels[0].Type != "P" {
		t.Fatalf("channels=%+v err=%v", channels, err)
	}
	if requests != 2 {
		t.Fatalf("requests=%d", requests)
	}
}

func TestHTTPClientListsTeamMembers(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/teams/team-1/members" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "200" {
			t.Fatalf("request=%s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"user_id":"user-1"}]`))
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	members, err := client.ListTeamMembers(context.Background(), "team-1", 2, 500)
	if err != nil || len(members) != 1 || members[0].UserID != "user-1" {
		t.Fatalf("members=%+v err=%v", members, err)
	}
}

func TestHTTPClientUpdatesChannelHeader(t *testing.T) {
	var payload map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/channels/c1":
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`{"id":"c1","name":"off-topic","display_name":"Old","team_id":"t1","purpose":"local purpose","header":"old header","type":"O"}`))
				return
			}
			if r.Method != http.MethodPut {
				t.Fatalf("method=%s", r.Method)
			}
		default:
			t.Fatalf("path=%s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"id":"c1","display_name":"Announcement","header":"new header"}`))
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	channel, err := client.UpdateChannelHeader(context.Background(), "c1", "Announcement", "new header")
	if err != nil {
		t.Fatal(err)
	}
	if payload["id"] != "c1" || payload["name"] != "off-topic" || payload["team_id"] != "t1" || payload["type"] != "O" || payload["display_name"] != "Announcement" || payload["header"] != "new header" {
		t.Fatalf("payload=%v", payload)
	}
	if payload["purpose"] != "local purpose" {
		t.Fatalf("existing Mattermost purpose must be preserved: payload=%v", payload)
	}
	if channel.Header != "new header" {
		t.Fatalf("channel=%+v", channel)
	}
}

func TestHTTPClientRemovesTeamMember(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Fatalf("method=%s", r.Method)
		}
		if r.URL.Path != "/api/v4/teams/team-1/members/user-1" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	client, err := New(Config{URL: s.URL, Token: "secret", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveTeamMember(context.Background(), "team-1", "user-1"); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPClientCreatesChannelWithoutInternalNote(t *testing.T) {
	var payload map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v4/channels" {
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"id":"c2","name":"devops","display_name":"DevOps","team_id":"t1","header":"remote header","type":"O"}`))
	}))
	defer s.Close()
	c, _ := New(Config{URL: s.URL, Timeout: time.Second})
	channel, err := c.CreateChannel(context.Background(), CreateChannelInput{TeamID: "t1", Name: "DevOps", DisplayName: "DevOps", Header: "remote header", Visibility: ChannelVisibilityPublic})
	if err != nil || channel.ID != "c2" {
		t.Fatalf("channel=%+v err=%v", channel, err)
	}
	if payload["team_id"] != "t1" || payload["name"] != "devops" || payload["header"] != "remote header" {
		t.Fatalf("payload=%v", payload)
	}
	if _, exists := payload["purpose"]; exists {
		t.Fatalf("internal note must not be sent: %v", payload)
	}
}

func TestHTTPClientChannelLookup(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/teams/t1/channels/name/support" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"c1","name":"support","team_id":"t1"}`))
	}))
	defer s.Close()
	c, _ := New(Config{URL: s.URL, Timeout: time.Second})
	channel, err := c.GetChannelByName(context.Background(), "t1", "support")
	if err != nil || channel.ID != "c1" {
		t.Fatalf("channel=%+v err=%v", channel, err)
	}
}
func TestHTTPClientTypedErrorDoesNotExposeToken(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"id":"bad","message":"invalid input"}`))
	}))
	defer s.Close()
	c, _ := New(Config{URL: s.URL, Token: "top-secret", Timeout: time.Second})
	_, e := c.GetUser(context.Background(), "u1")
	var api *APIError
	if !errors.As(e, &api) || api.StatusCode != 400 {
		t.Fatalf("error=%T %v", e, e)
	}
	if api.Redacted() == "" || api.Redacted() == "top-secret" {
		t.Fatal("bad redaction")
	}
}
