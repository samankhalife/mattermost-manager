package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdvancedNotifierRowsSearchesConversationMessagesCaseInsensitively(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	fixture.expectRequest(mock, "operations.notifier.view")
	like := "%Payment Failed%"
	searchPattern := `COALESCE\(n\.message, ''\) ILIKE \$5 OR EXISTS \(SELECT 1 FROM notifier_messages m WHERE \(m\.mattermost_post_id=n\.mattermost_post_id OR m\.root_post_id=n\.mattermost_post_id\) AND m\.is_deleted=FALSE AND \(COALESCE\(m\.message, ''\) ILIKE \$6 OR COALESCE\(m\.sender_username, ''\) ILIKE \$7 OR COALESCE\(m\.sender_name, ''\) ILIKE \$8\)\)`
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM channel_notifications n.*`+searchPattern).
		WithArgs(like, like, like, like, like, like, like, like).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT n\.id,n\.sender_username.*`+searchPattern+`.*ORDER BY`).
		WithArgs(like, like, like, like, like, like, like, like, 25, 0).
		WillReturnRows(sqlmock.NewRows(notifierAdvancedColumns()))
	expectNotifierSectionCounts(mock)

	response := httptest.NewRecorder()
	url := "/api/v1/notifier/advanced?section=all&search=Payment+Failed"
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(response, notifierRequest(fixture, http.MethodGet, url, ""))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
