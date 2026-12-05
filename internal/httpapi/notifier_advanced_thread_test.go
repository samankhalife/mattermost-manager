package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdvancedNotifierRowsFiltersByExactThreadID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	fixture.expectRequest(mock, "operations.notifier.view")
	threadID := "root' OR 1=1 --"
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM channel_notifications n WHERE n\.merged_into_notification_id IS NULL AND n\.mattermost_post_id=\$1`).
		WithArgs(threadID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT n\.id,n\.sender_username.*WHERE n\.merged_into_notification_id IS NULL AND n\.mattermost_post_id=\$1 ORDER BY`).
		WithArgs(threadID, 25, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "sender_username", "sender_name", "team_name", "message", "new_messages_count", "channel_name", "posted_at", "is_read", "is_archived", "is_incident", "workflow_status", "assigned_at", "acknowledged_at", "mattermost_post_id", "acknowledge_notes", "assigned_to_agent_id", "acknowledge_product_id", "acknowledge_tag_id", "assigned_name", "first_assigned_name", "first_assigned_at", "product_name", "tag_name", "comments", "last_message", "last_message_at_ms",
		}).AddRow(42, "customer", "Customer", "Team", "Help", 0, "support", now, false, false, false, "active", nil, nil, threadID, nil, nil, nil, nil, nil, nil, nil, nil, nil, 0, "Latest reply", now.UnixMilli()))
	for _, query := range []string{
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='active'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='waiting'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=TRUE AND is_incident=FALSE",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND is_incident=TRUE",
	} {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	}

	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, "/api/v1/notifier/advanced?section=all&thread_id=root%27+OR+1%3D1+--", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
