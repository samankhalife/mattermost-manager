package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdvancedNotifierRowsPaginatesThreadList(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	fixture.expectRequest(mock, "operations.notifier.view")
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM channel_notifications n").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(61))
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT n.id,n.sender_username.*FROM channel_notifications n").
		WithArgs(25, 25).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "sender_username", "sender_name", "team_name", "message", "new_messages_count", "channel_name", "posted_at", "is_read", "is_archived", "is_incident", "workflow_status", "assigned_at", "acknowledged_at", "mattermost_post_id", "acknowledge_notes", "assigned_to_agent_id", "acknowledge_product_id", "acknowledge_tag_id", "assigned_name", "first_assigned_name", "first_assigned_at", "product_name", "tag_name", "comments", "last_message", "last_message_at_ms",
		}).AddRow(42, "customer", "Customer", "Team", "Help", 0, "support", now, false, false, false, "active", nil, nil, "post", nil, nil, nil, nil, nil, nil, nil, nil, nil, 0, "Latest reply", now.UnixMilli()))
	for _, query := range []string{
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='active'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='waiting'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=TRUE AND is_incident=FALSE",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND is_incident=TRUE",
	} {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	}

	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, "/api/v1/notifier/advanced?section=normal&page=2&per_page=25", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Meta struct {
			Total      int `json:"total"`
			Page       int `json:"page"`
			PerPage    int `json:"per_page"`
			TotalPages int `json:"total_pages"`
			From       int `json:"from"`
			To         int `json:"to"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Meta.Total != 61 || payload.Meta.Page != 2 || payload.Meta.PerPage != 25 || payload.Meta.TotalPages != 3 || payload.Meta.From != 26 || payload.Meta.To != 26 {
		t.Fatalf("unexpected pagination metadata: %+v", payload.Meta)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
