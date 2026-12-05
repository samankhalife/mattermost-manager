package httpapi

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func TestRefreshAnalyticsQueuesFactRefresh(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "analytics.performance.view")
	fixture.expectRequest(mock, "analytics.performance.view")
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`)).
		WithArgs("analytics_refresh_facts", sqlmock.AnyArg(), sqlmock.AnyArg(), 8, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM go_outbox_jobs WHERE idempotency_key=$1`)).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))

	response := httptest.NewRecorder()
	handler := NewHandler(Dependencies{DB: db, Auth: fixture.service, Queue: queue.New(db)})
	handler.ServeHTTP(response, notifierRequest(fixture, http.MethodPost, "/api/v1/analytics/refresh", ""))
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyticsRefreshStatusReturnsJobState(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "analytics.performance.view")
	fixture.expectRequest(mock, "analytics.performance.view")
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status,COALESCE(last_error,'') FROM go_outbox_jobs WHERE id=$1 AND job_type='analytics_refresh_facts'`)).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"status", "last_error"}).AddRow("succeeded", ""))

	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, "/api/v1/analytics/refresh/42", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
