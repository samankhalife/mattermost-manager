package workloadrecovery

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPolicyIsConservative(t *testing.T) {
	if got := policy(WorkerJob, "unknown"); got.Safety != Unsupported || got.Retryable {
		t.Fatalf("unknown policy=%+v", got)
	}
	if got := policy(WorkerJob, "analytics_refresh_facts"); got.Safety != Safe || !got.Retryable {
		t.Fatalf("analytics policy=%+v", got)
	}
	if got := policy(WorkerJob, "analytics_rebuild_daily"); got.Safety != Safe || !got.Retryable {
		t.Fatalf("daily analytics policy=%+v", got)
	}
	if got := policy(WorkerJob, "broadcast_team"); got.Safety != Guarded || !got.Retryable {
		t.Fatalf("broadcast policy=%+v", got)
	}
}

func TestRetryFailedWorkerIsAtomicAndAudited(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT job_type,status,attempts,max_attempts,leased_until,COALESCE(last_error,'') FROM go_outbox_jobs WHERE id=$1 FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"type", "status", "attempts", "max", "lease", "error"}).AddRow("analytics_refresh_facts", "failed", 8, 8, nil, "timeout token=secret"))
	mock.ExpectExec("UPDATE go_outbox_jobs SET").WithArgs(int64(7), "failed", int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO workload_recovery_audit").WithArgs("req-1", int64(2), WorkerJob, int64(7), "analytics_refresh_facts", "retry", "succeeded", "dependency restored", "failed", sqlmock.AnyArg(), 8, 8, "timeout token=[redacted]").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	s, _ := New(db)
	s.Now = func() time.Time { return now }
	got, err := s.Apply(context.Background(), 2, WorkerJob, 7, ActionInput{Action: Retry, Reason: "dependency restored", RequestID: "req-1"})
	if err != nil || got.Status != "retry" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGuardedRetryRequiresConfirmation(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT job_type,status").WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"type", "status", "attempts", "max", "lease", "error"}).AddRow("broadcast_team", "failed", 8, 8, nil, "timeout"))
	mock.ExpectExec("INSERT INTO workload_recovery_audit").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	s, _ := New(db)
	_, err := s.Apply(context.Background(), 2, WorkerJob, 8, ActionInput{Action: Retry, Reason: "retry", RequestID: "req"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err=%v", err)
	}
}

func TestRecoverRejectsActiveLease(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	future := time.Now().Add(time.Minute)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT event_type,status").WithArgs(int64(3)).WillReturnRows(sqlmock.NewRows([]string{"type", "status", "attempts", "max", "lease", "error"}).AddRow("posted", "leased", 1, 8, future, ""))
	mock.ExpectExec("INSERT INTO workload_recovery_audit").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	s, _ := New(db)
	_, err := s.Apply(context.Background(), 1, ProcessorEvent, 3, ActionInput{Action: RecoverLease, Reason: "recover", RequestID: "r"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err=%v", err)
	}
}

func TestBulkLimit(t *testing.T) {
	db, _, _ := sqlmock.New()
	defer db.Close()
	s, _ := New(db)
	ids := make([]int64, 101)
	if _, err := s.Bulk(context.Background(), 1, BulkInput{Source: WorkerJob, IDs: ids, Action: Retry, Reason: "retry"}); err == nil {
		t.Fatal("expected limit error")
	}
}

func TestSanitizeAndRedact(t *testing.T) {
	if got := sanitize("authorization=abc token=xyz"); got != "authorization=[redacted] token=[redacted]" {
		t.Fatalf("sanitize=%q", got)
	}
	got := redact([]byte(`{"token":"abc","nested":{"password":"p"},"ok":1}`))
	if got != `{"nested":{"password":"[redacted]"},"ok":1,"token":"[redacted]"}` {
		t.Fatalf("redact=%s", got)
	}
}
