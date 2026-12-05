package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func eventRow() *sqlmock.Rows {
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	return sqlmock.NewRows([]string{"id", "idempotency_key", "event_type", "mattermost_post_id", "mattermost_channel_id", "occurred_at", "received_at", "status", "available_at", "lease_owner", "lease_token", "leased_at", "lease_expires_at", "attempt_count", "max_attempts", "last_error", "succeeded_at", "failed_at", "raw_event", "created_at", "updated_at"}).
		AddRow(int64(9), "mattermost:post:1", "posted", "post-1", "channel-1", nil, now, EventLeased, now, "worker-a", "lease-token", now, now.Add(time.Minute), 1, 3, "", nil, nil, []byte(`{"post":"1"}`), now, now)
}

func outboxRow() *sqlmock.Rows {
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	return sqlmock.NewRows([]string{"id", "notifier_message_id", "idempotency_key", "topic", "event_type", "payload", "status", "available_at", "lease_owner", "lease_token", "leased_at", "lease_expires_at", "attempt_count", "max_attempts", "last_error", "succeeded_at", "failed_at", "created_at", "updated_at"}).
		AddRow(int64(7), int64(3), "notification:3", "notifier", "created", []byte(`{"id":3}`), EventLeased, now, "worker-a", "lease-token", now, now.Add(time.Minute), 1, 2, "", nil, nil, now, now)
}

func TestInsertMattermostEventDeduplicates(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO mattermost_events")).
		WithArgs("mattermost:post:1", "posted", "post-1", "channel-1", nil, sqlmock.AnyArg(), 8).
		WillReturnRows(eventRow())
	event, inserted, err := New(db).InsertMattermostEvent(context.Background(), NewMattermostEvent{IdempotencyKey: "mattermost:post:1", EventType: "posted", MattermostPostID: "post-1", MattermostChannelID: "channel-1", RawEvent: map[string]string{"post": "1"}})
	if err != nil || !inserted || event.ID != 9 || event.MaxAttempts != 3 {
		t.Fatalf("event=%+v inserted=%v err=%v", event, inserted, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestClaimMattermostEventsUsesSkipLockedAndFencingToken(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("WITH expired").WithArgs(2, "worker-a", sqlmock.AnyArg(), "45s").WillReturnRows(eventRow())
	events, err := New(db).ClaimMattermostEvents(context.Background(), ClaimOptions{Owner: "worker-a", LeaseFor: 45 * time.Second, Limit: 2})
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if events[0].LeaseOwner != "worker-a" || events[0].LeaseToken != "lease-token" || events[0].AttemptCount != 1 {
		t.Fatalf("claimed event not fenced: %+v", events[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSucceedMattermostEventRejectsStaleLease(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE mattermost_events SET status='succeeded'")).WithArgs(int64(9), "worker-a", "old-token").WillReturnResult(sqlmock.NewResult(0, 0))
	err = New(db).SucceedMattermostEvent(context.Background(), MattermostEvent{ID: 9, LeaseOwner: "worker-a", LeaseToken: "old-token"})
	if err != ErrLeaseLost {
		t.Fatalf("got %v, want ErrLeaseLost", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFailRealtimeOutboxTerminalFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE notifier_realtime_events SET status=$1")).
		WithArgs(EventFailed, sqlmock.AnyArg(), "publish failed", true, int64(7), "worker-a", "lease-token").
		WillReturnResult(sqlmock.NewResult(0, 1))
	err = New(db).FailRealtimeOutboxEvent(context.Background(), RealtimeOutboxEvent{ID: 7, LeaseOwner: "worker-a", LeaseToken: "lease-token", AttemptCount: 2, MaxAttempts: 2}, assertError("publish failed"), RetryOptions{BaseDelay: time.Second, MaxDelay: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInsertRealtimeOutboxEventTx(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO notifier_realtime_events")).
		WithArgs(int64(3), "notification:3", "notifier", "created", sqlmock.AnyArg(), 8).WillReturnRows(outboxRow())
	event, inserted, err := InsertRealtimeOutboxEventTx(context.Background(), tx, NewRealtimeOutboxEvent{NotifierMessageID: 3, IdempotencyKey: "notification:3", Topic: "notifier", EventType: "created", Payload: map[string]int{"id": 3}})
	if err != nil || !inserted || event.ID != 7 {
		t.Fatalf("event=%+v inserted=%v err=%v", event, inserted, err)
	}
	mock.ExpectRollback()
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryDelayCapsExponentially(t *testing.T) {
	if got := RetryDelay(1, time.Second, 10*time.Second); got != time.Second {
		t.Fatalf("attempt 1 = %s", got)
	}
	if got := RetryDelay(4, time.Second, 10*time.Second); got != 8*time.Second {
		t.Fatalf("attempt 4 = %s", got)
	}
	if got := RetryDelay(8, time.Second, 10*time.Second); got != 10*time.Second {
		t.Fatalf("cap = %s", got)
	}
}

type assertError string

func (e assertError) Error() string { return string(e) }
