package httpapi

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestUpdateNotificationOperationalReturnsNotFoundBeforeSideEffects(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "assignment", body: `{"assigned_to_agent_id":7}`},
		{name: "status", body: `{"status":"active"}`},
		{name: "product tag", body: `{"product_id":11,"tag_id":12}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			fixture := newJWTTestFixture(t, db, mock, "operations.notifier.manage")
			fixture.expectRequest(mock, "operations.notifier.manage")
			mock.ExpectBegin()
			mock.ExpectQuery(regexp.QuoteMeta("SELECT EXISTS(SELECT 1 FROM channel_notifications WHERE id=$1)")).
				WithArgs(int64(999999)).
				WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			mock.ExpectRollback()

			request := httptest.NewRequest(http.MethodPatch, "/api/v1/notifier/999999", strings.NewReader(tt.body))
			fixture.authorize(request)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, request)

			if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "notification not found") {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
