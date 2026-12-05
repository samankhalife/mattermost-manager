package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestNotifierOperationalFieldsPersistThroughAdvancedReload(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.MatchExpectationsInOrder(false)

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.manage")
	fixture.expectRequest(mock, "operations.notifier.manage")
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)")).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT assigned_to_agent_id,acknowledge_product_id,acknowledge_tag_id,workflow_status,is_archived,is_incident").
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"assigned_to_agent_id", "product_id", "tag_id", "workflow_status", "is_archived", "is_incident"}).AddRow(nil, nil, nil, "active", false, false))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM agents WHERE id=$1 AND status='active'")).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec("UPDATE channel_notifications SET assigned_to_agent_id=\\$1").
		WithArgs(int64(7), int64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO acknowledgment_logs").
		WithArgs(int64(42), int64(1), "assigned", int64(7), nil).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	h := NewHandler(Dependencies{DB: db, Auth: fixture.service})
	response := httptest.NewRecorder()
	h.ServeHTTP(response, notifierRequest(fixture, http.MethodPatch, "/api/v1/notifier/42", `{"assigned_to_agent_id":7}`))
	if response.Code != http.StatusOK {
		t.Fatalf("assignment status=%d body=%s", response.Code, response.Body.String())
	}

	fixture.expectRequest(mock, "operations.notifier.manage")
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)")).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT assigned_to_agent_id,acknowledge_product_id,acknowledge_tag_id,workflow_status,is_archived,is_incident").
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"assigned_to_agent_id", "product_id", "tag_id", "workflow_status", "is_archived", "is_incident"}).AddRow(7, nil, nil, "active", false, false))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM product_tags").
		WithArgs(int64(11), int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec("UPDATE channel_notifications SET acknowledged_by=\\$1").
		WithArgs(int64(1), int64(11), int64(12), int64(42)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO acknowledgment_logs").
		WithArgs(int64(42), int64(1), int64(11), int64(12), nil, nil).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	response = httptest.NewRecorder()
	h.ServeHTTP(response, notifierRequest(fixture, http.MethodPatch, "/api/v1/notifier/42", `{"product_id":11,"tag_id":12}`))
	if response.Code != http.StatusOK {
		t.Fatalf("product/tag status=%d body=%s", response.Code, response.Body.String())
	}

	fixture.expectRequest(mock, "operations.notifier.view")
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM channel_notifications n").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT n.id,n.sender_username.*FROM channel_notifications n").
		WithArgs(25, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "sender_username", "sender_name", "team_name", "message", "new_messages_count", "channel_name", "posted_at", "is_read", "is_archived", "is_incident", "workflow_status", "assigned_at", "acknowledged_at", "mattermost_post_id", "acknowledge_notes", "assigned_to_agent_id", "acknowledge_product_id", "acknowledge_tag_id", "assigned_name", "first_assigned_name", "first_assigned_at", "product_name", "tag_name", "comments", "latest_message", "latest_create_at_ms",
		}).AddRow(42, "customer", "Customer", "Team", "Help", 0, "support", now, false, false, false, "active", now, now, "post", nil, 7, 11, 12, "Agent Seven", "Agent Seven", now, "Product", "Tag", 0, "Latest reply", now.UnixMilli()))
	mock.ExpectQuery("SELECT COALESCE\\(public_url,''\\),server_url FROM mattermost_configs").
		WillReturnRows(sqlmock.NewRows([]string{"public_url", "server_url"}).AddRow("", ""))
	for _, query := range []string{
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='active'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND workflow_status='waiting'",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=TRUE AND is_incident=FALSE",
		"SELECT COUNT\\(\\*\\) FROM channel_notifications WHERE merged_into_notification_id IS NULL AND is_archived=FALSE AND is_incident=TRUE",
	} {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	}

	response = httptest.NewRecorder()
	h.ServeHTTP(response, notifierRequest(fixture, http.MethodGet, "/api/v1/notifier/advanced?section=normal&page=1&per_page=25", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("advanced status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Data []struct {
			AssignedToAgentID *int64 `json:"assigned_to_agent_id"`
			ProductID         *int64 `json:"product_id"`
			TagID             *int64 `json:"tag_id"`
			AssignedTo        string `json:"assigned_to"`
			Product           string `json:"product"`
			Tag               string `json:"tag"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 1 || payload.Data[0].AssignedToAgentID == nil || *payload.Data[0].AssignedToAgentID != 7 || payload.Data[0].ProductID == nil || *payload.Data[0].ProductID != 11 || payload.Data[0].TagID == nil || *payload.Data[0].TagID != 12 {
		t.Fatalf("persisted fields not returned: %+v", payload.Data)
	}
	if payload.Data[0].AssignedTo != "Agent Seven" || payload.Data[0].Product != "Product" || payload.Data[0].Tag != "Tag" {
		t.Fatalf("persisted labels not returned: %+v", payload.Data[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierOperationalUpdateRejectsTagFromAnotherProduct(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.manage")
	fixture.expectRequest(mock, "operations.notifier.manage")
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)")).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT assigned_to_agent_id,acknowledge_product_id,acknowledge_tag_id,workflow_status,is_archived,is_incident").
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"assigned_to_agent_id", "product_id", "tag_id", "workflow_status", "is_archived", "is_incident"}).AddRow(nil, nil, nil, "active", false, false))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM product_tags").
		WithArgs(int64(11), int64(99)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectRollback()

	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodPatch, "/api/v1/notifier/42", `{"product_id":11,"tag_id":99}`))
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "invalid product tag") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func notifierRequest(fixture jwtTestFixture, method, target, body string) *http.Request {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	fixture.authorize(request)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

var _ *sql.DB
