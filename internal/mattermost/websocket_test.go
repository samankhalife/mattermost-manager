package mattermost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

var testUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

func TestWebSocketClientAuthenticatesAndParsesPostEvents(t *testing.T) {
	authenticated := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/websocket" {
			t.Errorf("path = %s", r.URL.Path)
			return
		}
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var auth struct {
			Seq    int            `json:"seq"`
			Action string         `json:"action"`
			Data   map[string]any `json:"data"`
		}
		if err := conn.ReadJSON(&auth); err != nil {
			t.Error(err)
			return
		}
		if auth.Seq != 1 || auth.Action != "authentication_challenge" || auth.Data["token"] != "token-value" {
			t.Errorf("authentication = %#v", auth)
		}
		_ = conn.WriteJSON(map[string]any{"event": "hello", "data": map[string]any{"server_version": "test"}})
		_ = conn.WriteJSON(map[string]any{"status": "OK", "seq_reply": 1})
		authenticated <- struct{}{}
		post, _ := json.Marshal(Post{ID: "post-1", ChannelID: "channel-1", Message: "hello", CreateAt: 42})
		for _, eventType := range []string{"posted", "post_edited", "post_deleted"} {
			_ = conn.WriteJSON(map[string]any{"event": eventType, "data": map[string]any{"post": string(post), "channel_id": "channel-1", "team_id": "team-1", "sender_name": "alice"}})
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "token-value"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan PostEvent, 3)
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(_ context.Context, event PostEvent) { events <- event }) }()

	select {
	case <-authenticated:
	case <-time.After(time.Second):
		t.Fatal("did not receive authentication")
	}
	for _, wantType := range []PostEventType{PostPosted, PostEdited, PostDeleted} {
		select {
		case event := <-events:
			if event.Type != wantType || event.Post.ID != "post-1" || event.ChannelID != "channel-1" || event.TeamID != "team-1" || event.SenderName != "alice" {
				t.Fatalf("event = %+v", event)
			}
		case <-time.After(time.Second):
			t.Fatal("did not receive event")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}

func TestWebSocketClientReconnects(t *testing.T) {
	var connections atomic.Int32
	eventSent := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]any
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"status": "OK", "seq_reply": 1})
		if connections.Add(1) == 1 {
			return // force a reconnect after authentication
		}
		post, _ := json.Marshal(Post{ID: "post-2", Message: "after reconnect"})
		_ = conn.WriteJSON(map[string]any{"event": "posted", "data": map[string]any{"post": string(post)}})
		eventSent <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "token", RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	got := make(chan PostEvent, 1)
	go func() { done <- client.Run(ctx, func(_ context.Context, event PostEvent) { got <- event }) }()
	select {
	case <-eventSent:
	case <-time.After(time.Second):
		t.Fatal("client did not reconnect")
	}
	select {
	case event := <-got:
		if event.Post.ID != "post-2" || event.Type != PostPosted {
			t.Fatalf("event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("did not receive reconnected event")
	}
	if connections.Load() < 2 {
		t.Fatalf("connections = %d, want at least 2", connections.Load())
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestWebSocketClientReportsLifecycle(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]any
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"status": "OK", "seq_reply": 1})
		connections.Add(1)
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "token", RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := make(chan ConnectionEvent, 4)
	client.SetConnectionHandler(func(event ConnectionEvent) { lifecycle <- event })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(context.Context, PostEvent) {}) }()

	select {
	case event := <-lifecycle:
		if event.Type != ConnectionConnected || event.Error != nil {
			t.Fatalf("first lifecycle event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("did not report connection")
	}
	select {
	case event := <-lifecycle:
		if event.Type != ConnectionDisconnected || event.Error == nil {
			t.Fatalf("second lifecycle event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("did not report disconnection")
	}
	cancel()
	<-done
}

func TestWebSocketClientAuthenticatesAfterHello(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]any
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"event": "hello"})
		_ = conn.WriteJSON(map[string]any{"status": "OK", "seq_reply": 1})
		<-r.Context().Done()
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	connected := make(chan ConnectionEvent, 1)
	client.SetConnectionHandler(func(event ConnectionEvent) { connected <- event })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(context.Context, PostEvent) {}) }()
	select {
	case event := <-connected:
		if event.Type != ConnectionConnected || event.Error != nil {
			t.Fatalf("lifecycle event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("did not authenticate after hello")
	}
	cancel()
	<-done
}

func TestWebSocketClientReportsAuthenticationFailureAfterHelloWithoutToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]any
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"event": "hello"})
		_ = conn.WriteJSON(map[string]any{"status": "FAIL", "seq_reply": 1, "error": "invalid credentials"})
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "secret-token", RetryDelay: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := make(chan ConnectionEvent, 1)
	client.SetConnectionHandler(func(event ConnectionEvent) { lifecycle <- event })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(context.Context, PostEvent) {}) }()

	select {
	case event := <-lifecycle:
		if event.Type != ConnectionDisconnected || event.Error == nil {
			t.Fatalf("lifecycle event = %+v", event)
		}
		if strings.Contains(event.Error.Error(), "secret-token") {
			t.Fatalf("lifecycle error leaked token: %v", event.Error)
		}
	case <-time.After(time.Second):
		t.Fatal("did not report authentication failure")
	}
	cancel()
	<-done
}

func TestWebSocketClientAuthenticationTimesOutAfterHello(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var auth map[string]any
		if err := conn.ReadJSON(&auth); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"event": "hello"})
		<-r.Context().Done()
	}))
	defer server.Close()

	client, err := NewWebSocketClient(Config{URL: server.URL, Token: "secret-token", RetryDelay: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	client.readTimeout = 20 * time.Millisecond
	lifecycle := make(chan ConnectionEvent, 1)
	client.SetConnectionHandler(func(event ConnectionEvent) { lifecycle <- event })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(context.Context, PostEvent) {}) }()
	select {
	case event := <-lifecycle:
		if event.Type != ConnectionDisconnected || event.Error == nil || !strings.Contains(event.Error.Error(), "authentication response") {
			t.Fatalf("lifecycle event = %+v", event)
		}
		if strings.Contains(event.Error.Error(), "secret-token") {
			t.Fatalf("lifecycle error leaked token: %v", event.Error)
		}
	case <-time.After(time.Second):
		t.Fatal("did not report authentication timeout")
	}
	cancel()
	<-done
}

func TestWebSocketClientCancellationDuringReconnect(t *testing.T) {
	client, err := NewWebSocketClient(Config{URL: "http://127.0.0.1:1", Token: "not-logged", RetryDelay: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, func(context.Context, PostEvent) {}) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v", err)
		}
		if strings.Contains(err.Error(), "not-logged") {
			t.Fatalf("error leaked token: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop during reconnect")
	}
}

func TestNewWebSocketClientUsesConfiguredHandshakeTimeout(t *testing.T) {
	client, err := NewWebSocketClient(Config{URL: "https://mattermost.test", Token: "token", Timeout: 17 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if client.dialer == websocket.DefaultDialer {
		t.Fatal("client shares the global WebSocket dialer")
	}
	if got, want := client.dialer.HandshakeTimeout, 17*time.Second; got != want {
		t.Fatalf("HandshakeTimeout = %s, want %s", got, want)
	}
}

func TestWebsocketEndpoint(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"http://mattermost.test", "ws://mattermost.test/api/v4/websocket"},
		{"https://mattermost.test/base/", "wss://mattermost.test/base/api/v4/websocket"},
	} {
		got, err := websocketEndpoint(test.input)
		if err != nil || got != test.want {
			t.Errorf("websocketEndpoint(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
}
