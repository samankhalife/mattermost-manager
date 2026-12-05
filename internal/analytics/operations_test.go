package analytics

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func operationsRows(open, waiting, unanswered, incident, unassigned, created, resolved, answered, replySum, breaches int64) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"open", "waiting", "unanswered", "incident", "unassigned", "created", "resolved", "answered", "reply_sum", "breaches"}).
		AddRow(open, waiting, unanswered, incident, unassigned, created, resolved, answered, replySum, breaches)
}

func TestOperationsSummaryUsesSnapshotAndEqualPreviousPeriod(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("COUNT\\(\\*\\) FILTER\\(WHERE opened_at<\\$2").
		WithArgs(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)).
		WillReturnRows(operationsRows(7, 2, 3, 1, 2, 10, 8, 6, 600, 1))
	mock.ExpectQuery("FROM channel_notifications n WHERE n.is_archived=FALSE").
		WillReturnRows(sqlmock.NewRows([]string{"active", "waiting", "incident", "unread", "unassigned"}).AddRow(9, 4, 2, 6, 3))
	mock.ExpectQuery("first_reply_sla_target_seconds IS NOT NULL").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery("SUM\\(f.first_reply_seconds\\)").WithArgs(now.Add(-24*time.Hour), now).WillReturnRows(sqlmock.NewRows([]string{"sum", "count"}).AddRow(360, 3))
	mock.ExpectQuery("COUNT\\(\\*\\) FILTER\\(WHERE opened_at<\\$2").
		WithArgs(time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)).
		WillReturnRows(operationsRows(5, 1, 2, 0, 1, 8, 4, 4, 800, 2))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now.Add(-time.Hour), now.Add(-30*time.Minute)))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	result, err := service.OperationsSummary(context.Background(), Filter{Preset: PresetMonthly, Scope: ScopeTotal, Timezone: "UTC", Compare: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Open.Current != 9 || result.Waiting.Current != 4 || result.Incident.Current != 2 || result.Unread.Current != 6 || result.FirstReplySLABreaches.Current != 2 || result.Open.Previous != nil || !result.Open.LowerIsBetter || !result.Open.Available {
		t.Fatalf("open comparison=%+v", result.Open)
	}
	if result.FirstReplyAverageSeconds.Current != 120 || result.FirstReplyAverageSeconds.Previous != nil || result.FirstReplyAverageSeconds.SampleCount != 3 {
		t.Fatalf("reply comparison=%+v", result.FirstReplyAverageSeconds)
	}
	if result.ResolvedRatePercent.Current != 80 || result.Freshness.Status != "fresh" {
		t.Fatalf("summary=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestOperationsSummaryMarksReplyMetricsUnavailableWithoutSamples(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("COUNT\\(\\*\\) FILTER\\(WHERE opened_at<\\$2").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(operationsRows(3, 1, 3, 0, 2, 3, 0, 0, 0, 0))
	mock.ExpectQuery("FROM channel_notifications n WHERE n.is_archived=FALSE").
		WillReturnRows(sqlmock.NewRows([]string{"active", "waiting", "incident", "unread", "unassigned"}).AddRow(3, 1, 0, 5, 2))
	mock.ExpectQuery("first_reply_sla_target_seconds IS NOT NULL").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SUM\\(f.first_reply_seconds\\)").WithArgs(now.Add(-24*time.Hour), now).WillReturnRows(sqlmock.NewRows([]string{"sum", "count"}).AddRow(0, 0))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now, now))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	result, err := service.OperationsSummary(context.Background(), Filter{Preset: PresetDaily, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if result.FirstReplyAverageSeconds.Available || result.FirstReplyAverageSeconds.Reason == "" || result.FirstReplySLACompliance.Available {
		t.Fatalf("reply metrics=%+v compliance=%+v", result.FirstReplyAverageSeconds, result.FirstReplySLACompliance)
	}
}

func TestOperationsTimeseriesKeepsBacklogAsBucketSnapshot(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM analytics_operations_daily_snapshots").WithArgs("UTC", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"snapshot_date", "created", "resolved", "active", "waiting", "incident", "backlog"}).
		AddRow(now.Add(-48*time.Hour), 2, 1, 3, 1, 1, 5).
		AddRow(now.Add(-24*time.Hour), 1, 3, 2, 1, 0, 3))
	mock.ExpectQuery("FROM acknowledgment_logs l JOIN channel_notifications n").WithArgs(sqlmock.AnyArg(), now, "UTC").WillReturnRows(sqlmock.NewRows([]string{"date", "count"}).AddRow(now.Add(-24*time.Hour), 3))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM analytics_conversation_facts f").WithArgs(sqlmock.AnyArg(), now).WillReturnRows(sqlmock.NewRows([]string{"created"}).AddRow(1))
	mock.ExpectQuery("FROM channel_notifications n WHERE n.is_archived=FALSE").WillReturnRows(sqlmock.NewRows([]string{"active", "waiting", "incident", "backlog"}).AddRow(2, 1, 1, 4))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now.Add(-3*time.Hour), now.Add(-2*time.Hour)))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	points, freshness, err := service.OperationsTimeseries(context.Background(), Filter{Preset: PresetWeekly, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 3 || points[0].OpenBacklog != 5 || points[1].OpenBacklog != 3 || points[1].Resolved != 3 || points[2].OpenBacklog != 4 || points[2].Active != 2 {
		t.Fatalf("points=%+v", points)
	}
	if freshness.Status != "delayed" {
		t.Fatalf("freshness=%+v", freshness)
	}
}

func TestCSATSummaryReturnsDistributionAndCoverage(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM csat_surveys\\)").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("s.issued_at>=\\$1 AND s.issued_at<\\$2").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"eligible", "responses", "sum", "low", "one", "two", "three", "four", "five"}).AddRow(10, 5, 18, 2, 1, 1, 0, 2, 1))
	mock.ExpectQuery("date_trunc\\('day',r.submitted_at\\)").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"bucket", "responses", "average"}).AddRow(now.Add(-24*time.Hour), 5, 3.6))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now.Add(-25*time.Hour), now.Add(-24*time.Hour)))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	result, err := service.CSATSummary(context.Background(), Filter{Preset: PresetMonthly, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Configured || result.Average == nil || *result.Average != 3.6 || result.CoveragePercent == nil || *result.CoveragePercent != 50 {
		t.Fatalf("summary=%+v", result)
	}
	if result.Distribution[1] != 1 || result.Distribution[5] != 1 || result.LowScoreCount != 2 || result.Freshness.Status != "stale" {
		t.Fatalf("summary=%+v", result)
	}
}

func TestAttentionClampsLimitAndKeepsDeterministicPriority(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM channel_notifications n").WithArgs(sqlmock.AnyArg(), 10).WillReturnRows(sqlmock.NewRows([]string{"id", "reason", "priority", "opened_at", "age", "sender", "team", "channel", "assignee", "url"}).
		AddRow(1, "incident", 1, now.Add(-time.Hour), 3600, "sam", "Core", "support", "Agent", "https://mm/core/pl/post-1").
		AddRow(2, "unanswered", 3, now.Add(-2*time.Hour), 7200, "alex", "Core", "general", "", ""))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now, now))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	items, _, err := service.Attention(context.Background(), Filter{Preset: PresetDaily, Scope: ScopeTotal, Timezone: "UTC"}, 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Reason != "incident" || items[0].Priority >= items[1].Priority {
		t.Fatalf("items=%+v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCSATSummaryReportsNotConfiguredWithoutFakeZeros(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM csat_surveys\\)").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(nil, nil))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	result, err := service.CSATSummary(context.Background(), Filter{Preset: PresetDaily, Scope: ScopeTotal, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Configured || result.Average != nil || result.CoveragePercent != nil || result.Freshness.Status != "stale" {
		t.Fatalf("summary=%+v", result)
	}
}

func TestBreakdownResolvesNamesAndSampleMetrics(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM analytics_conversation_facts f LEFT JOIN mattermost_teams").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), 5, 10, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "open", "waiting", "unanswered", "incident", "unassigned", "resolved", "answered", "sum", "breaches", "sample"}).AddRow("team-1", "Support", 8, 2, 1, 1, 2, 12, 10, 600, 2, 15))
	mock.ExpectQuery("SELECT data_through,last_succeeded_at").WillReturnRows(sqlmock.NewRows([]string{"data_through", "last_succeeded_at"}).AddRow(now, now))
	service, _ := New(db)
	service.Now = func() time.Time { return now }
	items, _, err := service.Breakdown(context.Background(), Filter{Preset: PresetMonthly, Scope: ScopeTotal, Timezone: "UTC"}, ScopeTeam, 5, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "Support" || items[0].FirstReplyAverageSeconds == nil || *items[0].FirstReplyAverageSeconds != 60 || items[0].FirstReplySLACompliance == nil || *items[0].FirstReplySLACompliance != 80 {
		t.Fatalf("items=%+v", items)
	}
}
