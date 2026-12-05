package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/samankhalife/mattermost-manager/internal/repository"
	"strconv"
	"strings"
	"time"
)

type webhookPayload struct {
	PostID             string `json:"post_id"`
	ID                 string `json:"id"`
	ChannelID          string `json:"channel_id"`
	TeamID             string `json:"team_id"`
	UserID             string `json:"user_id"`
	Text               string `json:"text"`
	Message            string `json:"message"`
	UserName           string `json:"user_name"`
	Username           string `json:"username"`
	SenderName         string `json:"sender_name"`
	ChannelName        string `json:"channel_name"`
	ChannelDisplayName string `json:"channel_display_name"`
	TeamDomain         string `json:"team_domain"`
	Timestamp          int64  `json:"timestamp"`
	CreateAt           int64  `json:"create_at"`
	RootID             string `json:"root_id"`
	FromBot            bool   `json:"from_bot"`
}

func (h handler) webhook(w http.ResponseWriter, r *http.Request) {
	if h.d.Notifications == nil {
		serverErr(w, errors.New("notifications unavailable"))
		return
	}
	var p webhookPayload
	if decode(r, &p) != nil {
		writeJSON(w, 400, map[string]any{"status": "ignored", "reason": "missing_fields"})
		return
	}
	if p.PostID == "" {
		p.PostID = p.ID
	}
	if p.Text == "" {
		p.Text = p.Message
	}
	if p.UserName == "" {
		p.UserName = p.Username
	}
	if p.ChannelName == "" {
		p.ChannelName = p.ChannelDisplayName
	}
	if p.PostID == "" || p.ChannelID == "" || p.Text == "" {
		writeJSON(w, 200, map[string]string{"status": "ignored", "reason": "missing_fields"})
		return
	}
	if p.UserID == "system" || p.FromBot {
		writeJSON(w, 200, map[string]string{"status": "ignored", "reason": "bot_or_system_message"})
		return
	}
	if strings.TrimSpace(p.Text) == "/end" {
		if strings.TrimSpace(p.RootID) == "" {
			mmText(w, "`/end` must be sent inside the conversation thread.")
			return
		}
		if err := h.enqueueWebhookMattermostEvent(r.Context(), p); err != nil {
			serverErr(w, err)
			return
		}
		mmText(w, "Conversation closure is being processed.")
		return
	}
	if p.UserID != "" {
		if _, e := h.d.Notifications.ActiveAgentByMattermostID(r.Context(), p.UserID); e == nil {
			writeJSON(w, 200, map[string]string{"status": "ignored", "reason": "agent_message"})
			return
		} else if !errors.Is(e, repository.ErrNotFound) {
			serverErr(w, e)
			return
		}
	}
	ms := p.Timestamp
	if ms == 0 {
		ms = p.CreateAt
	}
	at := time.Now().UTC()
	if ms > 0 {
		at = time.UnixMilli(ms).UTC()
	}
	n, _, e := h.d.Notifications.RecordCustomerMessage(r.Context(), repository.CustomerMessage{PostID: p.PostID, RootID: p.RootID, ChannelID: p.ChannelID, TeamID: p.TeamID, UserID: p.UserID, Username: p.UserName, SenderName: coalesce(p.SenderName, p.UserName), Message: p.Text, ChannelName: p.ChannelName, TeamName: p.TeamDomain, PostedAt: at})
	if e != nil {
		serverErr(w, e)
		return
	}
	if n == nil {
		writeJSON(w, 200, map[string]string{"status": "ignored", "reason": "duplicate_or_closed"})
		return
	}
	writeJSON(w, 200, map[string]any{"status": "success", "notification_id": n.ID})
}
func (h handler) enqueueWebhookMattermostEvent(ctx context.Context, p webhookPayload) error {
	if h.d.DB == nil {
		return errors.New("Mattermost inbox is unavailable")
	}
	at := time.Now().UTC()
	milliseconds := p.Timestamp
	if milliseconds == 0 {
		milliseconds = p.CreateAt
	}
	if milliseconds > 0 {
		at = time.UnixMilli(milliseconds).UTC()
	}
	event := repository.NewMattermostEvent{IdempotencyKey: fmt.Sprintf("webhook:posted:%s:%d", p.PostID, milliseconds), EventType: "posted", MattermostPostID: p.PostID, MattermostChannelID: p.ChannelID, OccurredAt: &at, RawEvent: map[string]any{"type": "posted", "channel_id": p.ChannelID, "team_id": p.TeamID, "sender_name": p.UserName, "post": map[string]any{"id": p.PostID, "channel_id": p.ChannelID, "root_id": p.RootID, "user_id": p.UserID, "message": p.Text, "create_at": milliseconds, "props": map[string]any{}}}}
	_, _, err := repository.New(h.d.DB).InsertMattermostEvent(ctx, event)
	return err
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func (h handler) endConversation(w http.ResponseWriter, r *http.Request, p webhookPayload) {
	if p.UserID == "" {
		mmText(w, "Only support agents can close a conversation. Please contact your team's agent.")
		return
	}
	a, e := h.d.Notifications.ActiveAgentByMattermostID(r.Context(), p.UserID)
	if errors.Is(e, repository.ErrNotFound) {
		mmText(w, "You are not allowed to use `/end`. Only support agents can close a conversation.")
		return
	}
	if e != nil {
		serverErr(w, e)
		return
	}
	root := p.RootID
	if root == "" {
		open, lookupErr := h.d.Notifications.LatestOpenInChannel(r.Context(), p.ChannelID)
		if lookupErr == nil && open != nil {
			root = open.MattermostPostID
		}
	}
	_, e = h.d.Notifications.CloseConversation(r.Context(), root, p.ChannelID, &a.ID)
	if errors.Is(e, repository.ErrConflict) {
		mmText(w, "This conversation was already closed.")
		return
	}
	if errors.Is(e, repository.ErrNotFound) {
		mmText(w, "No open conversation was found for this thread.")
		return
	}
	if e != nil {
		serverErr(w, e)
		return
	}
	mmText(w, "✅ Conversation closed by **"+a.Name+"** at "+time.Now().UTC().Format("2006-01-02 15:04:05")+".")
}
func mmText(w http.ResponseWriter, text string) {
	writeJSON(w, 200, map[string]string{"text": text, "response_type": "in_channel"})
}
func (h handler) notifications(w http.ResponseWriter, r *http.Request) {
	if h.d.Notifications == nil {
		serverErr(w, errors.New("notifications unavailable"))
		return
	}
	l, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	n, e := h.d.Notifications.ListNotifications(r.Context(), repository.NotificationFilter{UnreadOnly: r.URL.Query().Get("unread_only") == "true", ChannelID: r.URL.Query().Get("channel_id"), TeamID: r.URL.Query().Get("team_id"), Limit: l})
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "success", "data": n})
}
func (h handler) unreadCount(w http.ResponseWriter, r *http.Request) {
	n, e := h.d.Notifications.UnreadCount(r.Context())
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "success", "count": n})
}
func (h handler) markRead(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil {
		serverErr(w, e)
		return
	}
	e = h.d.Notifications.MarkRead(r.Context(), id)
	if errors.Is(e, repository.ErrNotFound) {
		writeJSON(w, 500, map[string]string{"status": "error", "message": "record not found"})
		return
	}
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "success"})
}
func (h handler) markAllRead(w http.ResponseWriter, r *http.Request) {
	var c, t *string
	if v := r.URL.Query().Get("channel_id"); v != "" {
		c = &v
	}
	if v := r.URL.Query().Get("team_id"); v != "" {
		t = &v
	}
	n, e := h.d.Notifications.MarkAllRead(r.Context(), c, t)
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "success", "count": n})
}
