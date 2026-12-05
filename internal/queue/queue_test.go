package queue

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestEnqueueIsIdempotent(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := New(db)
	s.Now = func() time.Time { return time.Unix(1, 0) }
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO go_outbox_jobs")).WithArgs("sync_notifications", "sync:one", sqlmock.AnyArg(), 8, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	if e = s.Enqueue(context.Background(), "sync_notifications", "sync:one", map[string]string{"a": "b"}, 0); e != nil {
		t.Fatal(e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestClaimReturnsNilWhenNoReadyJob(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := New(db)
	mock.ExpectQuery(regexp.QuoteMeta("WITH candidate AS")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id", "job_type", "idempotency_key", "payload", "status", "attempts", "max_attempts", "available_at", "leased_until", "lease_token", "last_error"}))
	j, e := s.Claim(context.Background(), time.Second)
	if e != nil || j != nil {
		t.Fatalf("job=%v err=%v", j, e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestFailBecomesTerminalAfterMaxAttempts(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := New(db)
	s.Now = func() time.Time { return time.Unix(1, 0) }
	j := Job{ID: 7, LeaseToken: "lease", Attempts: 2, MaxAttempts: 2}
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_outbox_jobs SET status=$1")).WithArgs("failed", sqlmock.AnyArg(), sqlmock.AnyArg(), "bad", int64(7), "lease").WillReturnResult(sqlmock.NewResult(0, 1))
	if e = s.Fail(context.Background(), j, errors.New("bad"), time.Second); e != nil {
		t.Fatal(e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestSucceedRejectsLostLease(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := New(db)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_outbox_jobs SET status='succeeded'")).WithArgs(sqlmock.AnyArg(), int64(1), "old").WillReturnResult(sqlmock.NewResult(0, 0))
	if e = s.Succeed(context.Background(), Job{ID: 1, LeaseToken: "old"}); !errors.Is(e, ErrLeaseLost) {
		t.Fatalf("got %v", e)
	}
}
