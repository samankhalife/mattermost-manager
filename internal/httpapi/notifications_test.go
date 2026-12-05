package httpapi

import (
	"context"
	"errors"
	"github.com/samankhalife/mattermost-manager/internal/domain"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type notificationStub struct {
	record repository.CustomerMessage
	agent  *domain.Agent
	listed []domain.ChannelNotification
	marked int64
}

func (s *notificationStub) RecordCustomerMessage(_ context.Context, m repository.CustomerMessage) (*domain.ChannelNotification, bool, error) {
	s.record = m
	return &domain.ChannelNotification{ID: 7}, true, nil
}
func (s *notificationStub) CloseConversation(context.Context, string, string, *int64) (*domain.ChannelNotification, error) {
	return nil, repository.ErrNotFound
}
func (s *notificationStub) LatestOpenInChannel(context.Context, string) (*domain.ChannelNotification, error) {
	return nil, repository.ErrNotFound
}
func (s *notificationStub) ActiveAgentByMattermostID(context.Context, string) (*domain.Agent, error) {
	if s.agent == nil {
		return nil, repository.ErrNotFound
	}
	return s.agent, nil
}
func (s *notificationStub) ListNotifications(context.Context, repository.NotificationFilter) ([]domain.ChannelNotification, error) {
	return s.listed, nil
}
func (s *notificationStub) UnreadCount(context.Context) (int, error)   { return 3, nil }
func (s *notificationStub) MarkRead(_ context.Context, id int64) error { s.marked = id; return nil }
func (s *notificationStub) MarkAllRead(context.Context, *string, *string) (int64, error) {
	return 2, nil
}
func TestWebhookNormalizesAndFiltersCustomerPosts(t *testing.T) {
	stub := &notificationStub{}
	h := NewHandler(Dependencies{Notifications: stub})
	r := httptest.NewRequest(http.MethodPost, "/api/mattermost/webhook", strings.NewReader(`{"id":"p1","channel_id":"c1","message":"hello","username":"customer","create_at":1000}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || stub.record.PostID != "p1" || stub.record.SenderName != "customer" || !stub.record.PostedAt.Equal(time.UnixMilli(1000).UTC()) {
		t.Fatalf("status=%d record=%+v body=%s", w.Code, stub.record, w.Body.String())
	}
	r = httptest.NewRequest(http.MethodPost, "/api/mattermost/webhook", strings.NewReader(`{"post_id":"p2","channel_id":"c1","text":"hi","user_id":"agent"}`))
	stub.agent = &domain.Agent{ID: 1}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "notification_id") {
		t.Fatal("agent post was recorded")
	}
}
func TestWebhookRejectsMissingFields(t *testing.T) {
	h := NewHandler(Dependencies{Notifications: &notificationStub{}})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/mattermost/webhook", strings.NewReader(`{"post_id":"p"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "missing_fields") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

var _ = errors.New
