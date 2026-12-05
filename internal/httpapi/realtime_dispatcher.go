package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/repository"
)

const (
	defaultRealtimeDispatcherBatchSize = 16
	defaultRealtimeDispatcherLease     = 30 * time.Second
	defaultRealtimeDispatcherPoll      = time.Second
)

// RealtimeOutboxStore is the durable source of browser events. Its lease token
// fencing ensures only the process which claimed an event can acknowledge it.
type RealtimeOutboxStore interface {
	ClaimRealtimeOutboxEvents(context.Context, repository.ClaimOptions) ([]repository.RealtimeOutboxEvent, error)
	SucceedRealtimeOutboxEvent(context.Context, repository.RealtimeOutboxEvent) error
	FailRealtimeOutboxEvent(context.Context, repository.RealtimeOutboxEvent, error, repository.RetryOptions) error
}

// RealtimeDispatcher publishes committed notifier outbox records through a
// process-local RealtimeHub. Run a single API replica: independent hubs cannot
// deliver an event to WebSocket clients connected to a different API replica.
type RealtimeDispatcher struct {
	Store        RealtimeOutboxStore
	Publisher    RealtimePublisher
	Owner        string
	BatchSize    int
	LeaseFor     time.Duration
	PollInterval time.Duration
	Retry        repository.RetryOptions
	Logger       *slog.Logger
}

// Run claims and dispatches batches until ctx is cancelled. It finishes every
// already-claimed batch before returning so leases are acknowledged or retried
// during a graceful API shutdown.
func (d *RealtimeDispatcher) Run(ctx context.Context) error {
	if d.Store == nil {
		return errors.New("realtime dispatcher store is nil")
	}
	if d.Publisher == nil {
		return errors.New("realtime dispatcher publisher is nil")
	}
	if d.Owner == "" {
		return errors.New("realtime dispatcher owner is required")
	}
	if d.BatchSize < 1 {
		d.BatchSize = defaultRealtimeDispatcherBatchSize
	}
	if d.LeaseFor <= 0 {
		d.LeaseFor = defaultRealtimeDispatcherLease
	}
	if d.PollInterval <= 0 {
		d.PollInterval = defaultRealtimeDispatcherPoll
	}
	if d.Retry.BaseDelay <= 0 {
		d.Retry.BaseDelay = time.Second
	}
	if d.Retry.MaxDelay < d.Retry.BaseDelay {
		d.Retry.MaxDelay = time.Minute
		if d.Retry.MaxDelay < d.Retry.BaseDelay {
			d.Retry.MaxDelay = d.Retry.BaseDelay
		}
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}

	for {
		if err := d.runBatch(ctx); err != nil && ctx.Err() == nil {
			d.Logger.Error("claim realtime outbox batch", "error", err)
		}
		if ctx.Err() != nil {
			return nil
		}
		if !waitForRealtimeDispatcherPoll(ctx, d.PollInterval) {
			return nil
		}
	}
}

func (d *RealtimeDispatcher) runBatch(ctx context.Context) error {
	events, err := d.Store.ClaimRealtimeOutboxEvents(ctx, repository.ClaimOptions{
		Owner: d.Owner, LeaseFor: d.LeaseFor, Limit: d.BatchSize,
	})
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	for _, event := range events {
		event := event
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.dispatch(event)
		}()
	}
	wg.Wait()
	return nil
}

func (d *RealtimeDispatcher) dispatch(event repository.RealtimeOutboxEvent) {
	// Do not use the cancellation context here. A successfully claimed event
	// must be completed or moved back to pending even after shutdown begins.
	err := d.Publisher.Publish(context.Background(), RealtimeEvent{
		Topic: event.Topic,
		Type:  event.EventType,
		Data:  event.Payload,
		At:    time.Now().UTC(),
	})
	if err == nil {
		if err = d.Store.SucceedRealtimeOutboxEvent(context.Background(), event); err != nil {
			d.Logger.Error("acknowledge realtime outbox event", "event_id", event.ID, "error", err)
		}
		return
	}
	if failErr := d.Store.FailRealtimeOutboxEvent(context.Background(), event, err, d.Retry); failErr != nil {
		d.Logger.Error("retry realtime outbox event", "event_id", event.ID, "error", failErr)
	}
}

func waitForRealtimeDispatcherPoll(ctx context.Context, poll time.Duration) bool {
	timer := time.NewTimer(poll)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
