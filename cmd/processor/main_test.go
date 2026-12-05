package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/service"
)

type fakeEventStore struct {
	events []repository.MattermostEvent
	err    error
	failed []repository.MattermostEvent
	mu     sync.Mutex
}

func (s *fakeEventStore) ClaimMattermostEvents(_ context.Context, _ repository.ClaimOptions) ([]repository.MattermostEvent, error) {
	return s.events, s.err
}
func (s *fakeEventStore) FailMattermostEvent(_ context.Context, event repository.MattermostEvent, _ error, _ repository.RetryOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, event)
	return nil
}

type fakeEventProcessor struct {
	err       error
	processed []int64
	mu        sync.Mutex
}

func (p *fakeEventProcessor) Process(_ context.Context, event service.MattermostInboxEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.processed = append(p.processed, event.ID)
	return p.err
}

func newTestLoop(store eventStore, processor eventProcessor) processorLoop {
	return processorLoop{
		store: store, processor: processor,
		config: processorConfig{Owner: "test/1", Concurrency: 2, LeaseFor: time.Second, Poll: time.Millisecond, Retry: repository.RetryOptions{BaseDelay: time.Second, MaxDelay: time.Minute}},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestRunBatchProcessesClaimedEvents(t *testing.T) {
	store := &fakeEventStore{events: []repository.MattermostEvent{{ID: 1, RawEvent: json.RawMessage(`{"event":"one"}`)}, {ID: 2, RawEvent: json.RawMessage(`{"event":"two"}`)}}}
	processor := &fakeEventProcessor{}
	if err := newTestLoop(store, processor).runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(processor.processed) != 2 {
		t.Fatalf("processed %d events, want 2", len(processor.processed))
	}
	if len(store.failed) != 0 {
		t.Fatalf("failed %d events, want 0", len(store.failed))
	}
}

func TestRunBatchFailsOnlyProcessorErrors(t *testing.T) {
	store := &fakeEventStore{events: []repository.MattermostEvent{{ID: 7}}}
	processor := &fakeEventProcessor{err: errors.New("process failed")}
	if err := newTestLoop(store, processor).runBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.failed) != 1 || store.failed[0].ID != 7 {
		t.Fatalf("failed events = %#v, want event 7", store.failed)
	}
}

func TestWaitForNextPollStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitForNextPoll(ctx, time.Hour) {
		t.Fatal("waitForNextPoll returned true after cancellation")
	}
}
