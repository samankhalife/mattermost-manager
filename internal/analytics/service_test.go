package analytics

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSetGlobalSLAVersionsPolicy(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE analytics_sla_policies SET is_active=FALSE").WillReturnResult(sqlmock.NewResult(0, 1))
	effective := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO analytics_sla_policies").WithArgs("Support", int64(900), int64(86400), int64(3)).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "name", "first_reply_target_seconds", "resolution_target_seconds", "effective_from"}).AddRow(4, 2, "Support", 900, 86400, effective))
	mock.ExpectCommit()
	service, _ := New(db)
	got, err := service.SetGlobalSLA(context.Background(), 3, "Support", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.FirstReplyTargetSeconds != 900 {
		t.Fatalf("unexpected SLA: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordEventIsIdempotent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec("INSERT INTO analytics_conversation_events").WithArgs(int64(9), "assigned", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "", "", sqlmock.AnyArg(), "assignment:9:2").WillReturnResult(sqlmock.NewResult(1, 1))
	service, _ := New(db)
	actor := int64(1)
	target := int64(2)
	if err := service.RecordEvent(context.Background(), 9, "assigned", &actor, &target, time.Now(), "", "", map[string]any{"source": "test"}, "assignment:9:2"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateExportValidatesAndPersists(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO analytics_export_jobs").WithArgs(int64(1), "overview", "csv", sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id", "requested_by", "report_type", "format", "status", "expires_at", "created_at"}).AddRow(8, 1, "overview", "csv", "running", now.Add(24*time.Hour), now))
	mock.ExpectQuery("SELECT f.notification_id").WithArgs(now, now.Add(24*time.Hour), false).WillReturnRows(sqlmock.NewRows([]string{"notification_id", "opened_at", "resolved_at", "team_name", "channel_name", "customer", "workflow_status", "customer_messages", "agent_messages", "first_reply_seconds", "resolution_seconds", "first_reply_sla_breached", "resolution_sla_breached", "csat_score"}))
	mock.ExpectExec("UPDATE analytics_export_jobs SET status='succeeded'").WithArgs(int64(8), int64(0), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	job, err := service.CreateExport(context.Background(), 1, "overview", "csv", Filter{Preset: PresetDaily, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != 8 || job.Status != "completed" || job.DownloadURL == "" {
		t.Fatalf("unexpected export: %+v", job)
	}
	if _, err = service.CreateExport(context.Background(), 1, "overview", "pdf", Filter{Preset: PresetDaily}); err == nil {
		t.Fatal("expected invalid format")
	}
	if _, err = service.CreateExport(context.Background(), 1, "unknown", "csv", Filter{Preset: PresetDaily}); err == nil {
		t.Fatal("expected invalid report type")
	}
}

func TestPerformanceKeepsCSATUnavailableWithoutResponses(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("WITH base AS").WithArgs(now, now, now.Add(24*time.Hour)).WillReturnRows(sqlmock.NewRows([]string{"first_count", "first_sum", "resolution_count", "resolution_sum", "resolved", "first_errors", "resolution_errors", "watermark", "generated"}).AddRow(2, 120, 1, 300, 1, 0, 0, nil, nil))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	result, err := service.Performance(context.Background(), Filter{Preset: PresetDaily, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.FirstReplyAverageSeconds.Available || result.FirstReplyAverageSeconds.Value == nil || *result.FirstReplyAverageSeconds.Value != 60 {
		t.Fatalf("unexpected FRT: %+v", result.FirstReplyAverageSeconds)
	}
	if result.CSATScoreAverage.Available || result.CSATScoreAverage.Reason == "" {
		t.Fatalf("CSAT should be unavailable: %+v", result.CSATScoreAverage)
	}
}

func TestNewRejectsNilDatabase(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("expected nil database error")
	}
	var _ *sql.DB
	var _ = regexp.QuoteMeta
}
