package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Handler processes one leased attempt; returning an error requests a durable retry.
type Handler func(context.Context, Job) error

// Worker claims jobs continuously and bounds concurrent handlers within one process.
type Worker struct {
	Store                  *Store
	Handlers               map[string]Handler
	Concurrency            int
	LeaseFor, PollInterval time.Duration
	Logger                 *slog.Logger
}

// Run claims until cancellation, then waits for already-started handlers to finish.
func (w *Worker) Run(ctx context.Context) error {
	if w.Concurrency < 1 {
		w.Concurrency = 1
	}
	if w.LeaseFor <= 0 {
		w.LeaseFor = 30 * time.Second
	}
	if w.PollInterval <= 0 {
		w.PollInterval = time.Second
	}
	if w.Logger == nil {
		w.Logger = slog.Default()
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, w.Concurrency)
	defer func() { wg.Wait() }()
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		j, e := w.Store.Claim(ctx, w.LeaseFor)
		if e != nil {
			w.Logger.Error("claim job", "error", e)
			if !sleep(ctx, w.PollInterval) {
				return nil
			}
			continue
		}
		if j == nil {
			if !sleep(ctx, w.PollInterval) {
				return nil
			}
			continue
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		wg.Add(1)
		go func(job *Job) {
			defer wg.Done()
			defer func() { <-slots }()
			h := w.Handlers[job.Type]
			var err error
			if h == nil {
				err = fmt.Errorf("unknown job type %q", job.Type)
			} else {
				// A lease already owns this attempt; use a detached context so a source
				// rebuild or graceful shutdown cannot interrupt its terminal transition.
				err = h(context.Background(), *job)
			}
			if err == nil {
				// Persist the terminal transition even if shutdown canceled the handler context.
				if e := w.Store.Succeed(context.Background(), *job); e != nil {
					w.Logger.Error("complete job", "id", job.ID, "type", job.Type, "attempt", job.Attempts, "error", e)
				}
			} else {
				w.Logger.Warn("job handler failed", "id", job.ID, "type", job.Type, "attempt", job.Attempts, "max_attempts", job.MaxAttempts, "error", err)
				backoff := time.Second * time.Duration(1<<min(job.Attempts-1, 6))
				if e := w.Store.Fail(context.Background(), *job, err, backoff); e != nil && !errors.Is(e, ErrLeaseLost) {
					w.Logger.Error("fail job", "id", job.ID, "type", job.Type, "attempt", job.Attempts, "error", e)
				}
			}
		}(j)
	}
}
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
