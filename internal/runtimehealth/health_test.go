package runtimehealth

import (
	"context"
	"database/sql/driver"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestInspectAggregatesFreshProcessesAndQueues(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 17, 0, 0, 0, time.UTC)
	mock.ExpectPing()
	rows := sqlmock.NewRows([]string{"process_type", "status", "heartbeat_at", "last_success_at", "last_error_at", "last_error"})
	for _, process := range []string{"api", "worker", "ingester", "processor"} {
		rows.AddRow(process, "running", now.Add(-5*time.Second), now.Add(-10*time.Second), nil, nil)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT process_type,status,heartbeat_at,last_success_at,last_error_at,last_error FROM runtime_process_instances WHERE stopped_at IS NULL`)).WillReturnRows(rows)
	expectWorkloads(mock, now, 0)
	mock.ExpectQuery("SELECT s.enabled").WillReturnRows(sqlmock.NewRows([]string{"enabled", "connection_status", "last_event_at", "reconnect_count", "count"}).AddRow(true, "connected", now.Add(-time.Minute), 2, 4))

	got, err := Inspect(context.Background(), db, now, DefaultThresholds())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != Healthy || got.Components["worker"].Status != Healthy || got.Components["ingester"].SelectedChannels != 4 {
		t.Fatalf("unexpected snapshot: %#v", got)
	}
	if len(got.Components["worker"].Reasons) != 0 {
		t.Fatalf("healthy worker has reasons: %+v", got.Components["worker"].Reasons)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInspectClassifiesMissingWorkerWithBacklogAndDisabledIngester(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 17, 0, 0, 0, time.UTC)
	mock.ExpectPing()
	rows := sqlmock.NewRows([]string{"process_type", "status", "heartbeat_at", "last_success_at", "last_error_at", "last_error"}).
		AddRow("api", "running", now.Add(-time.Second), nil, nil, nil).
		AddRow("processor", "running", now.Add(-20*time.Second), nil, now.Add(-time.Minute), "token=abc")
	mock.ExpectQuery("SELECT process_type").WillReturnRows(rows)
	mock.ExpectQuery("FROM go_outbox_jobs").WillReturnRows(workloadRows(3, 0, 0, 0, now.Add(-time.Minute)))
	mock.ExpectQuery("FROM mattermost_events").WillReturnRows(workloadRows(0, 0, 0, 0, nil))
	mock.ExpectQuery("FROM notifier_realtime_events").WillReturnRows(workloadRows(0, 0, 0, 0, nil))
	mock.ExpectQuery("SELECT s.enabled").WillReturnRows(sqlmock.NewRows([]string{"enabled", "connection_status", "last_event_at", "reconnect_count", "count"}).AddRow(false, "disabled", nil, 0, 0))

	got, err := Inspect(context.Background(), db, now, DefaultThresholds())
	if err != nil {
		t.Fatal(err)
	}
	if got.Components["worker"].Status != Unhealthy {
		t.Fatalf("worker=%s", got.Components["worker"].Status)
	}
	if got.Components["worker"].Summary == "" || len(got.Components["worker"].Reasons) == 0 || got.Components["worker"].Reasons[0].Code != "process_missing" {
		t.Fatalf("worker diagnostics=%+v", got.Components["worker"])
	}
	if got.Components["ingester"].Status != Disabled {
		t.Fatalf("ingester=%s", got.Components["ingester"].Status)
	}
	if got.Components["processor"].Status != Degraded || got.Components["processor"].LastError != "token=[redacted]" {
		t.Fatalf("processor=%+v", got.Components["processor"])
	}
	if got.Status != Unhealthy {
		t.Fatalf("aggregate=%s", got.Status)
	}
}

func TestInspectExplainsWorkloadDegradation(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 17, 0, 0, 0, time.UTC)
	mock.ExpectPing()
	rows := sqlmock.NewRows([]string{"process_type", "status", "heartbeat_at", "last_success_at", "last_error_at", "last_error"})
	for _, process := range []string{"api", "worker", "ingester", "processor"} {
		rows.AddRow(process, "running", now.Add(-time.Second), now.Add(-time.Second), nil, nil)
	}
	mock.ExpectQuery("SELECT process_type").WillReturnRows(rows)
	mock.ExpectQuery("FROM go_outbox_jobs").WillReturnRows(workloadRows(2, 1, 3, 1, now.Add(-10*time.Minute)))
	mock.ExpectQuery("FROM mattermost_events").WillReturnRows(workloadRows(0, 0, 0, 0, nil))
	mock.ExpectQuery("FROM notifier_realtime_events").WillReturnRows(workloadRows(0, 0, 0, 0, nil))
	mock.ExpectQuery("SELECT s.enabled").WillReturnRows(sqlmock.NewRows([]string{"enabled", "connection_status", "last_event_at", "reconnect_count", "count"}).AddRow(true, "connected", now, 0, 1))
	got, err := Inspect(context.Background(), db, now, DefaultThresholds())
	if err != nil {
		t.Fatal(err)
	}
	worker := got.Components["worker"]
	if worker.Status != Degraded || len(worker.Reasons) != 3 {
		t.Fatalf("worker=%+v", worker)
	}
	codes := map[string]bool{}
	for _, reason := range worker.Reasons {
		codes[reason.Code] = true
	}
	for _, code := range []string{"failed_workload", "expired_leases", "oldest_pending"} {
		if !codes[code] {
			t.Fatalf("missing reason %s: %+v", code, worker.Reasons)
		}
	}
}

func TestInspectReturnsErrorWhenDatabaseUnavailable(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectPing().WillReturnError(driver.ErrBadConn)
	if _, err := Inspect(context.Background(), db, time.Now(), DefaultThresholds()); err == nil {
		t.Fatal("expected database error")
	}
}

func expectWorkloads(mock sqlmock.Sqlmock, now time.Time, failed int64) {
	mock.ExpectQuery("FROM go_outbox_jobs").WillReturnRows(workloadRows(0, 0, failed, 0, nil))
	mock.ExpectQuery("FROM mattermost_events").WillReturnRows(workloadRows(0, 0, failed, 0, nil))
	mock.ExpectQuery("FROM notifier_realtime_events").WillReturnRows(workloadRows(0, 0, failed, 0, nil))
}

func workloadRows(pending, leased, failed, expired int64, oldest any) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"pending", "leased", "failed", "expired", "oldest"}).AddRow(pending, leased, failed, expired, oldest)
}
