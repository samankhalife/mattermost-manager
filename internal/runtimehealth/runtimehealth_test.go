package runtimehealth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestReporterLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reporter, err := NewReporter(db, Worker, "host/7", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("INSERT INTO runtime_process_instances").WithArgs(Worker, "host/7", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := reporter.Register(context.Background(), map[string]any{"concurrency": 2}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,last_success_at=CURRENT_TIMESTAMP,last_error_at=NULL,last_error=NULL,metadata=metadata || $3::jsonb WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`)).WithArgs(Worker, "host/7", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := reporter.RecordSuccess(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,status='stopped'").WithArgs(Worker, "host/7").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := reporter.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReporterBoundsStoredError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reporter, err := NewReporter(db, Processor, "host/8", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,last_error_at=CURRENT_TIMESTAMP").WithArgs(Processor, "host/8", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := reporter.RecordError(context.Background(), errors.New(strings.Repeat("x", maxErrorLength+50)), nil); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHeartbeatRequiresRegisteredInstance(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reporter, err := NewReporter(db, API, "host/9", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP").WithArgs(API, "host/9").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := reporter.Heartbeat(context.Background()); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("Heartbeat error = %v", err)
	}
}
