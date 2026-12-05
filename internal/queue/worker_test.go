package queue

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestWorkerPassesEachClaimedJobToItsHandler(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Unix(1, 0).UTC()
	store := New(db)
	store.Now = func() time.Time { return now }
	columns := []string{"id", "job_type", "idempotency_key", "payload", "status", "attempts", "max_attempts", "available_at", "leased_until", "lease_token", "last_error"}
	mock.ExpectQuery(regexp.QuoteMeta("WITH candidate AS")).WillReturnRows(sqlmock.NewRows(columns).AddRow(1, "test", "first", []byte(`{}`), "leased", 1, 8, now, now.Add(time.Minute), "lease-1", ""))
	mock.ExpectQuery(regexp.QuoteMeta("WITH candidate AS")).WillReturnRows(sqlmock.NewRows(columns).AddRow(2, "test", "second", []byte(`{}`), "leased", 1, 8, now, now.Add(time.Minute), "lease-2", ""))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_outbox_jobs SET status='succeeded'")).WithArgs(now, int64(1), "lease-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_outbox_jobs SET status='succeeded'")).WithArgs(now, int64(2), "lease-2").WillReturnResult(sqlmock.NewResult(0, 1))

	ctx, cancel := context.WithCancel(context.Background())
	seen := make(chan int64, 2)
	worker := Worker{
		Store:        store,
		Concurrency:  2,
		LeaseFor:     time.Minute,
		PollInterval: time.Hour,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]Handler{
			"test": func(_ context.Context, job Job) error {
				seen <- job.ID
				if len(seen) == 2 {
					cancel()
				}
				return nil
			},
		},
	}

	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}

	ids := map[int64]bool{<-seen: true, <-seen: true}
	if !ids[1] || !ids[2] {
		t.Fatalf("handlers received jobs %v", ids)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
