package mattermost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultReconnectDelay    = 100 * time.Millisecond
	defaultMaxReconnectDelay = 30 * time.Second
	defaultReadTimeout       = 60 * time.Second
	defaultPingInterval      = 50 * time.Second
)

// PostEventType identifies a Mattermost post WebSocket event.
type PostEventType string

const (
	PostPosted  PostEventType = "posted"
	PostEdited  PostEventType = "post_edited"
	PostDeleted PostEventType = "post_deleted"
)

// PostEvent is a typed representation of a Mattermost post WebSocket event.
type PostEvent struct {
	Type       PostEventType
	Post       Post
	ChannelID  string
	TeamID     string
	SenderName string
}

// EventHandler receives supported Mattermost WebSocket events. It is called
// synchronously; handlers should return promptly so the connection can be kept alive.
type EventHandler func(context.Context, PostEvent)

// ConnectionEventType identifies a WebSocket connection lifecycle transition.
type ConnectionEventType string

const (
	ConnectionConnected    ConnectionEventType = "connected"
	ConnectionDisconnected ConnectionEventType = "disconnected"
)

// ConnectionEvent reports authenticated connections and retryable failures.
type ConnectionEvent struct {
	Type  ConnectionEventType
	Error error
}

// ConnectionHandler receives lifecycle events independently of the socket reader.
type ConnectionHandler func(ConnectionEvent)

// WebSocketClient subscribes to Mattermost's v4 WebSocket event stream.
type WebSocketClient struct {
	endpoint string
	token    string
	dialer   *websocket.Dialer

	reconnectDelay    time.Duration
	maxReconnectDelay time.Duration
	readTimeout       time.Duration
	pingInterval      time.Duration

	randomMu sync.Mutex
	random   *rand.Rand

	connectionHandler ConnectionHandler
}

// NewWebSocketClient creates a WebSocket client from the same server settings
// used by the HTTP client. HTTP and HTTPS URLs are converted to WS and WSS.
func NewWebSocketClient(cfg Config) (*WebSocketClient, error) {
	endpoint, err := websocketEndpoint(cfg.URL)
	if err != nil {
		return nil, err
	}
	if cfg.Token == "" {
		return nil, errors.New("Mattermost WebSocket token is required")
	}
	delay := cfg.RetryDelay
	if delay <= 0 {
		delay = defaultReconnectDelay
	}
	return &WebSocketClient{
		endpoint: endpoint,
		token:    cfg.Token,
		dialer: func() *websocket.Dialer {
			dialer := *websocket.DefaultDialer
			if cfg.Timeout > 0 {
				dialer.HandshakeTimeout = cfg.Timeout
			}
			return &dialer
		}(),
		reconnectDelay:    delay,
		maxReconnectDelay: defaultMaxReconnectDelay,
		readTimeout:       defaultReadTimeout,
		pingInterval:      defaultPingInterval,
		random:            rand.New(rand.NewSource(time.Now().UnixNano())),
	}, nil
}

// SetConnectionHandler configures lifecycle reporting before Run is called.
func (c *WebSocketClient) SetConnectionHandler(handler ConnectionHandler) {
	c.connectionHandler = handler
}

func websocketEndpoint(serverURL string) (string, error) {
	u, err := url.Parse(strings.TrimRight(serverURL, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid Mattermost URL")
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("invalid Mattermost URL scheme")
	}
	u.Path = path.Join(u.Path, "api/v4/websocket")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

// Run connects, authenticates, and delivers post events until ctx is cancelled.
// Transient disconnects are retried with jittered exponential backoff whose delay
// is capped at maxReconnectDelay. A cancelled context always returns ctx.Err().
func (c *WebSocketClient) Run(ctx context.Context, handler EventHandler) error {
	if handler == nil {
		return errors.New("Mattermost WebSocket event handler is required")
	}
	attempt := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := c.runConnection(ctx, handler)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			attempt = 0
			continue
		}
		c.notifyConnection(ConnectionEvent{Type: ConnectionDisconnected, Error: err})
		if err := c.wait(ctx, c.backoff(attempt)); err != nil {
			return err
		}
		attempt++
	}
}

func (c *WebSocketClient) runConnection(ctx context.Context, handler EventHandler) error {
	conn, _, err := c.dialer.DialContext(ctx, c.endpoint, nil)
	if err != nil {
		return fmt.Errorf("dial Mattermost WebSocket: %w", err)
	}
	defer conn.Close()

	if err := conn.SetWriteDeadline(time.Now().Add(c.readTimeout)); err != nil {
		return err
	}
	if err := conn.WriteJSON(struct {
		Seq    int            `json:"seq"`
		Action string         `json:"action"`
		Data   map[string]any `json:"data"`
	}{Seq: 1, Action: "authentication_challenge", Data: map[string]any{"token": c.token}}); err != nil {
		return fmt.Errorf("authenticate Mattermost WebSocket: %w", err)
	}
	_ = conn.SetWriteDeadline(time.Time{})

	if err := conn.SetReadDeadline(time.Now().Add(c.readTimeout)); err != nil {
		return err
	}
	if err := c.awaitAuthentication(conn, 1); err != nil {
		return err
	}
	c.notifyConnection(ConnectionEvent{Type: ConnectionConnected})

	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(c.readTimeout))
	})

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer close(done)

	pingDone := make(chan struct{})
	go c.ping(ctx, conn, pingDone)
	defer close(pingDone)

	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		event, ok, err := parsePostEvent(payload)
		if err != nil {
			// A malformed or unsupported server event must not take down the stream.
			continue
		}
		if ok {
			handler(ctx, event)
		}
	}
}

func (c *WebSocketClient) awaitAuthentication(conn *websocket.Conn, seq int) error {
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read Mattermost WebSocket authentication response: %w", err)
		}
		var response struct {
			Status   string `json:"status"`
			Error    string `json:"error"`
			SeqReply int    `json:"seq_reply"`
		}
		if err := json.Unmarshal(payload, &response); err != nil {
			return fmt.Errorf("decode Mattermost WebSocket authentication response: %w", err)
		}
		if response.SeqReply != seq {
			continue
		}
		if response.Status == "OK" {
			return nil
		}
		if response.Error != "" {
			return fmt.Errorf("Mattermost WebSocket authentication rejected: %s", response.Error)
		}
		return errors.New("Mattermost WebSocket authentication rejected")
	}
}

func (c *WebSocketClient) notifyConnection(event ConnectionEvent) {
	if c.connectionHandler != nil {
		c.connectionHandler(event)
	}
}

func (c *WebSocketClient) ping(ctx context.Context, conn *websocket.Conn, done <-chan struct{}) {
	ticker := time.NewTicker(c.pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(c.readTimeout))
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(c.readTimeout)); err != nil {
				return
			}
			_ = conn.SetWriteDeadline(time.Time{})
		}
	}
}

func (c *WebSocketClient) backoff(attempt int) time.Duration {
	delay := c.reconnectDelay
	for i := 0; i < attempt && delay < c.maxReconnectDelay; i++ {
		delay *= 2
		if delay > c.maxReconnectDelay {
			delay = c.maxReconnectDelay
		}
	}
	// Full jitter prevents many clients reconnecting in lockstep.
	c.randomMu.Lock()
	jitter := time.Duration(c.random.Int63n(int64(delay) + 1))
	c.randomMu.Unlock()
	return jitter
}

func (c *WebSocketClient) wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parsePostEvent(payload []byte) (PostEvent, bool, error) {
	var envelope struct {
		Event string `json:"event"`
		Data  struct {
			Post       json.RawMessage `json:"post"`
			ChannelID  string          `json:"channel_id"`
			TeamID     string          `json:"team_id"`
			SenderName string          `json:"sender_name"`
		} `json:"data"`
		Broadcast struct {
			ChannelID string `json:"channel_id"`
			TeamID    string `json:"team_id"`
		} `json:"broadcast"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return PostEvent{}, false, err
	}
	eventType := PostEventType(envelope.Event)
	if eventType != PostPosted && eventType != PostEdited && eventType != PostDeleted {
		return PostEvent{}, false, nil
	}
	var postJSON string
	if err := json.Unmarshal(envelope.Data.Post, &postJSON); err != nil {
		return PostEvent{}, false, fmt.Errorf("decode Mattermost event post: %w", err)
	}
	var post Post
	if err := json.Unmarshal([]byte(postJSON), &post); err != nil {
		return PostEvent{}, false, fmt.Errorf("decode Mattermost event post: %w", err)
	}
	channelID := envelope.Data.ChannelID
	if channelID == "" {
		channelID = envelope.Broadcast.ChannelID
	}
	if channelID == "" {
		channelID = post.ChannelID
	}
	teamID := envelope.Data.TeamID
	if teamID == "" {
		teamID = envelope.Broadcast.TeamID
	}
	return PostEvent{Type: eventType, Post: post, ChannelID: channelID, TeamID: teamID, SenderName: envelope.Data.SenderName}, true, nil
}
