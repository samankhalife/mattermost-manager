package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdvancedNotifierRowsFiltersByLocalDateRange(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	fixture.expectRequest(mock, "operations.notifier.view")
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.FixedZone("IRST", 3*60*60+30*60)).UTC()
	to := time.Date(2026, 11, 17, 0, 0, 0, 0, time.FixedZone("IRST", 3*60*60+30*60)).UTC()
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM channel_notifications n WHERE n\.merged_into_notification_id IS NULL AND n\.posted_at >= \$1 AND n\.posted_at < \$2`).
		WithArgs(from, to).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT n\.id,n\.sender_username.*WHERE n\.merged_into_notification_id IS NULL AND n\.posted_at >= \$1 AND n\.posted_at < \$2 ORDER BY`).
		WithArgs(from, to, 25, 0).
		WillReturnRows(sqlmock.NewRows(notifierAdvancedColumns()))
	expectNotifierSectionCounts(mock)

	response := httptest.NewRecorder()
	url := "/api/v1/notifier/advanced?section=all&date_from=2026-11-01&date_to=2026-11-16&timezone=Asia%2FTehran"
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, url, ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdvancedNotifierRowsRejectsInvalidDateRange(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	fixture.expectRequest(mock, "operations.notifier.view")
	response := httptest.NewRecorder()
	url := "/api/v1/notifier/advanced?date_from=2026-11-17&date_to=2026-11-16&timezone=UTC"
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, url, ""))
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func notifierAdvancedColumns() []string {
	return []string{
		"id", "sender_username", "sender_name", "team_name", "message", "new_messages_count", "channel_name", "posted_at", "is_read", "is_archived", "is_incident", "workflow_status", "assigned_at", "acknowledged_at", "mattermost_post_id", "acknowledge_notes", "assigned_to_agent_id", "acknowledge_product_id", "acknowledge_tag_id", "assigned_name", "first_assigned_name", "first_assigned_at", "product_name", "tag_name", "comments", "last_message", "last_message_at_ms",
	}
}

func expectNotifierSectionCounts(mock sqlmock.Sqlmock) {
	for _, query := range []string{
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='active'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='waiting'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=TRUE AND is_incident=FALSE",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND is_incident=TRUE",
	} {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	}
}
