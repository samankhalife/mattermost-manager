package jobs

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

type fakeAnalyticsMaintenance struct {
	next, processed int64
	limit           int
	date            time.Time
	err             error
}

func (f *fakeAnalyticsMaintenance) RefreshFacts(_ context.Context, after int64, limit int) (int64, int, error) {
	f.next, f.limit = after+f.processed, limit
	return f.next, int(f.processed), f.err
}
func (f *fakeAnalyticsMaintenance) RebuildDaily(_ context.Context, date time.Time) error {
	f.date = date
	return f.err
}
func (f *fakeAnalyticsMaintenance) CaptureOperationsSnapshot(_ context.Context, date time.Time, _ string) error {
	f.date = date
	return f.err
}

func TestSeedAnalyticsMaintenanceEnqueuesRefreshDailyAndBackfill(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 34, 0, 0, time.UTC)
	insert := regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)
	mock.ExpectExec(insert).WithArgs("analytics_refresh_facts", "analytics:facts:poll:20261024T1234", sqlmock.AnyArg(), 8, now).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(insert).WithArgs("analytics_rebuild_daily", "analytics:daily:poll:20261024T12", sqlmock.AnyArg(), 8, now).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(insert).WithArgs("analytics_rebuild_range", "analytics:rebuild:initial:2026-10-24", sqlmock.AnyArg(), 8, now).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(insert).WithArgs("analytics_capture_operations_snapshot", "analytics:operations:snapshot:2026-10-24", sqlmock.AnyArg(), 8, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	h := Handlers{Analytics: &fakeAnalyticsMaintenance{}, Queue: queue.New(db)}
	if err := h.SeedAnalyticsMaintenance(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyticsHandlersRegisteredOnlyWithService(t *testing.T) {
	if _, ok := (Handlers{}).Map()["analytics_refresh_facts"]; ok {
		t.Fatal("analytics handler registered without service")
	}
	got := (Handlers{Analytics: &fakeAnalyticsMaintenance{}}).Map()
	for _, name := range []string{"analytics_refresh_facts", "analytics_rebuild_daily", "analytics_rebuild_range"} {
		if got[name] == nil {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestRefreshAnalyticsFactsEnqueuesBoundedContinuation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &fakeAnalyticsMaintenance{processed: 2000}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)).
		WithArgs("analytics_refresh_facts", "analytics:facts:backfill:1:after:2007", sqlmock.AnyArg(), 8, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	payload, _ := json.Marshal(analyticsRefreshFactsPayload{AfterID: 7, BatchSize: 9000})
	h := Handlers{Analytics: service, Queue: queue.New(db)}
	if err := h.RefreshAnalyticsFacts(context.Background(), queue.Job{IdempotencyKey: "analytics:facts:backfill:1", Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if service.limit != maxAnalyticsFactBatch {
		t.Fatalf("limit=%d", service.limit)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshAnalyticsFactsSchedulesNextPollAfterShortBatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 30, 0, time.UTC)
	service := &fakeAnalyticsMaintenance{processed: 12}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)).
		WithArgs("analytics_refresh_facts", "analytics:facts:poll:20261024T1201", sqlmock.AnyArg(), 8, now.Add(time.Minute)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	store := queue.New(db)
	store.Now = func() time.Time { return now }
	h := Handlers{Analytics: service, Queue: store}
	payload, _ := json.Marshal(analyticsRefreshFactsPayload{AfterID: 7, BatchSize: 200})
	if err := h.RefreshAnalyticsFacts(context.Background(), queue.Job{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildAnalyticsDailyValidatesUsesUTCAndSchedulesNextRun(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 30, 0, 0, time.UTC)
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)).
		WithArgs("analytics_rebuild_daily", "analytics:daily:poll:20261024T13", sqlmock.AnyArg(), 8, now.Add(time.Hour)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	service := &fakeAnalyticsMaintenance{}
	store := queue.New(db)
	store.Now = func() time.Time { return now }
	h := Handlers{Analytics: service, Queue: store}
	payload, _ := json.Marshal(analyticsRebuildDailyPayload{Date: "2026-10-24"})
	if err := h.RebuildAnalyticsDaily(context.Background(), queue.Job{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if service.date.Format("2006-01-02") != "2026-10-24" || service.date.Location() != time.UTC {
		t.Fatalf("date=%v", service.date)
	}
	bad, _ := json.Marshal(analyticsRebuildDailyPayload{Date: "24-10-2026"})
	if err := h.RebuildAnalyticsDaily(context.Background(), queue.Job{Payload: bad}); err == nil {
		t.Fatal("expected invalid date error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildAnalyticsRangeEnqueuesNextDay(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &fakeAnalyticsMaintenance{}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)).
		WithArgs("analytics_rebuild_range", "analytics:range:2026-10-25:date:2026-10-25", sqlmock.AnyArg(), 8, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	payload, _ := json.Marshal(analyticsRebuildRangePayload{Date: "2026-10-24", To: "2026-10-25"})
	h := Handlers{Analytics: service, Queue: queue.New(db)}
	if err := h.RebuildAnalyticsRange(context.Background(), queue.Job{IdempotencyKey: "analytics:range:1", Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if service.date.Format("2006-01-02") != "2026-10-24" {
		t.Fatalf("date=%v", service.date)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
