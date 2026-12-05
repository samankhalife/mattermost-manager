package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

const (
	realtimeSendQueue = 32
	realtimePongWait  = 60 * time.Second
	realtimePingEvery = 45 * time.Second
	realtimeWriteWait = 10 * time.Second
)

var (
	ErrRealtimeInvalidTopic   = errors.New("invalid realtime topic")
	ErrRealtimeForbiddenTopic = errors.New("forbidden realtime topic")
	ErrRealtimeSlowClient     = errors.New("realtime client send queue is full")
)

// RealtimeEvent is the typed event published by application components. Data must
// contain a JSON value; publishers can use NewRealtimeEvent for ordinary values.
type RealtimeEvent struct {
	Topic string          `json:"topic"`
	Type  string          `json:"type"`
	Data  json.RawMessage `json:"data,omitempty"`
	At    time.Time       `json:"at"`
}

// RealtimePublisher is the interface future outbox dispatchers use to deliver a
// browser event without depending on WebSocket connection details.
type RealtimePublisher interface {
	Publish(context.Context, RealtimeEvent) error
}

// NewRealtimeEvent marshals payload into a typed realtime event.
func NewRealtimeEvent(topic, eventType string, payload any) (RealtimeEvent, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return RealtimeEvent{}, err
	}
	return RealtimeEvent{Topic: topic, Type: eventType, Data: data, At: time.Now().UTC()}, nil
}

// RealtimeHub manages authenticated browser WebSocket clients.
type RealtimeHub struct {
	mu      sync.RWMutex
	clients map[*realtimeClient]struct{}
}

type realtimeClient struct {
	hub           *RealtimeHub
	conn          *websocket.Conn
	principal     auth.Principal
	send          chan RealtimeEvent
	done          chan struct{}
	closeOnce     sync.Once
	subscriptions map[string]struct{}
	mu            sync.RWMutex
}

// NewRealtimeHub creates a hub that may be passed as Dependencies.Realtime.
func NewRealtimeHub() *RealtimeHub {
	return &RealtimeHub{clients: make(map[*realtimeClient]struct{})}
}

func (h *RealtimeHub) register(conn *websocket.Conn, principal auth.Principal) *realtimeClient {
	client := &realtimeClient{
		hub: h, conn: conn, principal: principal, send: make(chan RealtimeEvent, realtimeSendQueue),
		done: make(chan struct{}), subscriptions: make(map[string]struct{}),
	}
	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()
	return client
}

func (h *RealtimeHub) unregister(client *realtimeClient) {
	if client == nil {
		return
	}
	client.closeOnce.Do(func() {
		h.mu.Lock()
		delete(h.clients, client)
		h.mu.Unlock()
		close(client.done)
		if client.conn != nil {
			_ = client.conn.Close()
		}
	})
}

// Publish delivers an event only to clients subscribed to its topic. A full client
// send queue causes that individual connection to close rather than stalling the
// publisher or other clients.
func (h *RealtimeHub) Publish(_ context.Context, event RealtimeEvent) error {
	if !validRealtimeTopic(event.Topic) || strings.TrimSpace(event.Type) == "" {
		return ErrRealtimeInvalidTopic
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	h.mu.RLock()
	clients := make([]*realtimeClient, 0, len(h.clients))
	for client := range h.clients {
		clients = append(clients, client)
	}
	h.mu.RUnlock()
	for _, client := range clients {
		if !client.subscribed(event.Topic) {
			continue
		}
		select {
		case <-client.done:
		case client.send <- event:
		default:
			go h.unregister(client)
		}
	}
	return nil
}

func (c *realtimeClient) subscribed(topic string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.subscriptions[topic]
	return ok
}

func (c *realtimeClient) subscribe(topic string) error {
	if !validRealtimeTopic(topic) {
		return ErrRealtimeInvalidTopic
	}
	if !principalHasPermission(c.principal, "operations.notifier.view") {
		return ErrRealtimeForbiddenTopic
	}
	c.mu.Lock()
	c.subscriptions[topic] = struct{}{}
	c.mu.Unlock()
	return nil
}

func (c *realtimeClient) unsubscribe(topic string) error {
	if !validRealtimeTopic(topic) {
		return ErrRealtimeInvalidTopic
	}
	c.mu.Lock()
	delete(c.subscriptions, topic)
	c.mu.Unlock()
	return nil
}

func validRealtimeTopic(topic string) bool {
	if topic == "notifier" || topic == "ingestion.status" {
		return true
	}
	id, ok := strings.CutPrefix(topic, "notifier:")
	if !ok || id == "" {
		return false
	}
	parsed, err := strconv.ParseInt(id, 10, 64)
	return err == nil && parsed > 0
}

type realtimeCommand struct {
	Type  string `json:"type"`
	Topic string `json:"topic,omitempty"`
}

func (h handler) realtime(w http.ResponseWriter, r *http.Request) {
	if h.d.Auth == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	principal, err := h.d.Auth.ConsumeWebSocketTicket(r.Context(), strings.TrimSpace(r.URL.Query().Get("ticket")))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	if !principalHasPermission(principal, "operations.notifier.view") {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "forbidden"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "invalid origin"})
		return
	}

	upgrader := websocket.Upgrader{CheckOrigin: sameOrigin}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	hub := h.d.Realtime
	if hub == nil {
		hub = NewRealtimeHub()
	}
	client := hub.register(conn, principal)
	go client.writeLoop()
	client.readLoop()
	hub.unregister(client)
}

func (c *realtimeClient) readLoop() {
	defer c.hub.unregister(c)
	c.conn.SetReadLimit(64 << 10)
	_ = c.conn.SetReadDeadline(time.Now().Add(realtimePongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(realtimePongWait))
	})
	for {
		var command realtimeCommand
		if err := c.conn.ReadJSON(&command); err != nil {
			return
		}
		switch command.Type {
		case "subscribe":
			if err := c.subscribe(command.Topic); err != nil {
				c.enqueueControl("error", command.Topic, err.Error())
				continue
			}
			c.enqueueControl("subscribed", command.Topic, nil)
		case "unsubscribe":
			if err := c.unsubscribe(command.Topic); err != nil {
				c.enqueueControl("error", command.Topic, err.Error())
				continue
			}
			c.enqueueControl("unsubscribed", command.Topic, nil)
		case "ping":
			c.enqueueControl("pong", "", nil)
		default:
			c.enqueueControl("error", command.Topic, "unknown command")
		}
	}
}

func (c *realtimeClient) enqueueControl(eventType, topic string, value any) {
	event, err := NewRealtimeEvent(topic, eventType, value)
	if err != nil {
		return
	}
	select {
	case <-c.done:
	case c.send <- event:
	default:
		go c.hub.unregister(c)
	}
}

func (c *realtimeClient) writeLoop() {
	ticker := time.NewTicker(realtimePingEvery)
	defer ticker.Stop()
	defer c.hub.unregister(c)
	for {
		select {
		case <-c.done:
			return
		case event := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(realtimeWriteWait))
			if err := c.conn.WriteJSON(event); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(realtimeWriteWait))
			if err := c.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(realtimeWriteWait)); err != nil {
				return
			}
		}
	}
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(firstForwardedValue(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	host := firstForwardedValue(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return strings.EqualFold(parsed.Scheme, scheme) && strings.EqualFold(parsed.Host, host)
}

func firstForwardedValue(value string) string {
	if index := strings.IndexByte(value, ','); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}
