package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/repository"
)

type fakeRealtimeOutboxStore struct {
	events    []repository.RealtimeOutboxEvent
	claimErr  error
	claimed   []repository.ClaimOptions
	succeeded []repository.RealtimeOutboxEvent
	failed    []repository.RealtimeOutboxEvent
	causes    []error
	retries   []repository.RetryOptions
	mu        sync.Mutex
}

func (s *fakeRealtimeOutboxStore) ClaimRealtimeOutboxEvents(_ context.Context, options repository.ClaimOptions) ([]repository.RealtimeOutboxEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claimed = append(s.claimed, options)
	if s.claimErr != nil {
		return nil, s.claimErr
	}
	events := s.events
	s.events = nil
	return events, nil
}

func (s *fakeRealtimeOutboxStore) SucceedRealtimeOutboxEvent(_ context.Context, event repository.RealtimeOutboxEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.succeeded = append(s.succeeded, event)
	return nil
}

func (s *fakeRealtimeOutboxStore) FailRealtimeOutboxEvent(_ context.Context, event repository.RealtimeOutboxEvent, cause error, retry repository.RetryOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, event)
	s.causes = append(s.causes, cause)
	s.retries = append(s.retries, retry)
	return nil
}

type fakeRealtimePublisher struct {
	err    error
	events []RealtimeEvent
	mu     sync.Mutex
}

func (p *fakeRealtimePublisher) Publish(_ context.Context, event RealtimeEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, event)
	return p.err
}

func newRealtimeDispatcher(store RealtimeOutboxStore, publisher RealtimePublisher) *RealtimeDispatcher {
	return &RealtimeDispatcher{
		Store: store, Publisher: publisher, Owner: "api-test/1", BatchSize: 2,
		LeaseFor: time.Second, PollInterval: time.Millisecond,
		Retry:  repository.RetryOptions{BaseDelay: time.Second, MaxDelay: time.Minute},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestRealtimeDispatcherPublishesExactOutboxEventAndAcknowledges(t *testing.T) {
	outbox := repository.RealtimeOutboxEvent{ID: 7, Topic: "notifier:12", EventType: "updated", Payload: []byte(`{"id":12,"state":"sent"}`), LeaseOwner: "api-test/1", LeaseToken: "token"}
	store := &fakeRealtimeOutboxStore{events: []repository.RealtimeOutboxEvent{outbox}}
	publisher := &fakeRealtimePublisher{}
	dispatcher := newRealtimeDispatcher(store, publisher)

	if err := dispatcher.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("published %d events, want 1", len(publisher.events))
	}
	published := publisher.events[0]
	if published.Topic != outbox.Topic || published.Type != outbox.EventType || string(published.Data) != string(outbox.Payload) {
		t.Fatalf("published %#v, want exact topic/type/payload from %#v", published, outbox)
	}
	if len(store.succeeded) != 1 || store.succeeded[0].ID != outbox.ID {
		t.Fatalf("succeeded = %#v, want outbox event", store.succeeded)
	}
	if len(store.failed) != 0 {
		t.Fatalf("failed = %#v, want none", store.failed)
	}
	if len(store.claimed) != 1 || store.claimed[0] != (repository.ClaimOptions{Owner: "api-test/1", LeaseFor: time.Second, Limit: 2}) {
		t.Fatalf("claim options = %#v", store.claimed)
	}
}

func TestRealtimeDispatcherFailureUsesRepositoryRetry(t *testing.T) {
	outbox := repository.RealtimeOutboxEvent{ID: 8, Topic: "notifier", EventType: "created", Payload: []byte(`{"id":8}`)}
	store := &fakeRealtimeOutboxStore{events: []repository.RealtimeOutboxEvent{outbox}}
	publisher := &fakeRealtimePublisher{err: errors.New("hub unavailable")}
	dispatcher := newRealtimeDispatcher(store, publisher)

	if err := dispatcher.runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.succeeded) != 0 {
		t.Fatalf("succeeded = %#v, want none", store.succeeded)
	}
	if len(store.failed) != 1 || store.failed[0].ID != outbox.ID || store.causes[0].Error() != "hub unavailable" {
		t.Fatalf("failure = events:%#v causes:%#v", store.failed, store.causes)
	}
	if len(store.retries) != 1 || store.retries[0] != dispatcher.Retry {
		t.Fatalf("retry options = %#v, want %#v", store.retries, dispatcher.Retry)
	}
}

func TestRealtimeDispatcherRunStopsAfterContextCancellation(t *testing.T) {
	store := &fakeRealtimeOutboxStore{}
	dispatcher := newRealtimeDispatcher(store, &fakeRealtimePublisher{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- dispatcher.Run(ctx) }()

	deadline := time.After(time.Second)
	for {
		store.mu.Lock()
		claimed := len(store.claimed)
		store.mu.Unlock()
		if claimed > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("dispatcher did not claim a batch")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not stop after cancellation")
	}
}
