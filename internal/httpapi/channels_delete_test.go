package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

func TestDeleteFailedChannelRemovesOnlyUncreatedRecord(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT mattermost_channel_id,sync_status FROM mattermost_channels WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"mattermost_channel_id", "sync_status"}).AddRow("temp-9", "create_failed"))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM mattermost_channels WHERE id=$1`)).
		WithArgs(int64(9)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	response := deleteFailedChannelRequest(t, db, 9)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteFailedChannelRejectsRemoteChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT mattermost_channel_id,sync_status FROM mattermost_channels WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"mattermost_channel_id", "sync_status"}).AddRow("remote-9", "create_failed"))
	mock.ExpectRollback()

	response := deleteFailedChannelRequest(t, db, 9)
	if response.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func deleteFailedChannelRequest(t *testing.T, db *sql.DB, id int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: db}}
	engine.Use(func(c *gin.Context) {
		c.Request = withPrincipal(c.Request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"catalog.channels.manage": {}}})
		c.Next()
	})
	engine.DELETE("/api/v1/channels/:id/failed-creation", h.deleteFailedChannel)
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/channels/9/failed-creation", nil)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)
	return response
}
