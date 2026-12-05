package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

func TestUpdateNotificationCommentAllowsAuthor(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM channel_notifications WHERE id=$1 FOR UPDATE`)).WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT agent_id,COALESCE(acknowledge_notes,'') FROM acknowledgment_logs WHERE id=$1 AND channel_notification_id=$2 AND action='commented' AND deleted_at IS NULL FOR UPDATE`)).WithArgs(int64(9), int64(42)).WillReturnRows(sqlmock.NewRows([]string{"agent_id", "notes"}).AddRow(7, "before"))
	mock.ExpectExec("INSERT INTO acknowledgment_log_revisions").WithArgs(int64(9), int64(7), "edited", "before", "after").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE acknowledgment_logs SET acknowledge_notes").WithArgs(int64(9), "after", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	response := noteRequest(t, db, auth.Principal{AgentID: 7, Permissions: map[string]struct{}{}}, http.MethodPatch, "/api/v1/notifier/42/comments/9", `{"comment":" after "}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteNotificationCommentAllowsManager(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM channel_notifications WHERE id=$1 FOR UPDATE`)).WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectQuery("SELECT agent_id").WithArgs(int64(9), int64(42)).WillReturnRows(sqlmock.NewRows([]string{"agent_id", "notes"}).AddRow(7, "remove me"))
	mock.ExpectExec("INSERT INTO acknowledgment_log_revisions").WithArgs(int64(9), int64(8), "deleted", "remove me", nil).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE acknowledgment_logs SET deleted_at").WithArgs(int64(9), int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	principal := auth.Principal{AgentID: 8, Permissions: map[string]struct{}{"operations.notifier.manage": {}}}
	response := noteRequest(t, db, principal, http.MethodDelete, "/api/v1/notifier/42/comments/9", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateNotificationCommentRejectsOtherViewer(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM channel_notifications WHERE id=$1 FOR UPDATE`)).WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectQuery("SELECT agent_id").WithArgs(int64(9), int64(42)).WillReturnRows(sqlmock.NewRows([]string{"agent_id", "notes"}).AddRow(7, "before"))
	mock.ExpectRollback()

	principal := auth.Principal{AgentID: 8, Permissions: map[string]struct{}{"operations.notifier.view": {}}}
	response := noteRequest(t, db, principal, http.MethodPatch, "/api/v1/notifier/42/comments/9", `{"comment":"after"}`)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierHistoryReturnsNoteCapabilities(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT EXISTS").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT posted_at").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"posted_at"}).AddRow(now.Add(-time.Hour)))
	mock.ExpectQuery("SELECT l.id,l.action").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"id", "action", "agent_id", "agent_name", "subject_id", "subject_name", "previous_agent_id", "previous_agent_name", "product_id", "product", "tag_id", "tag", "previous_product_id", "previous_product", "previous_tag_id", "previous_tag", "notes", "new_notes", "changes", "created_at", "edited_at", "deleted_at"}).AddRow(9, "commented", 7, "Author", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "note", nil, []byte("{}"), now, now, nil))

	principal := auth.Principal{AgentID: 7, Permissions: map[string]struct{}{"operations.notifier.view": {}}}
	response := noteRequest(t, db, principal, http.MethodGet, "/api/v1/notifier/42/history", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"can_edit":true`) || !strings.Contains(response.Body.String(), `"edited_at"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func noteRequest(t *testing.T, db interface{ Close() error }, principal auth.Principal, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	sqlDB := db.(*sql.DB)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: sqlDB}}
	engine.Use(func(c *gin.Context) { c.Request = withPrincipal(c.Request, principal); c.Next() })
	engine.PATCH("/api/v1/notifier/:id/comments/:commentId", h.updateNotificationComment)
	engine.DELETE("/api/v1/notifier/:id/comments/:commentId", h.deleteNotificationComment)
	engine.GET("/api/v1/notifier/:id/history", h.notifierHistory)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request = request.WithContext(context.Background())
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}
