package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type channelCreateMattermost struct {
	mattermost.UnavailableClient
	created mattermost.CreateChannelInput
	fail    error
}

func (m *channelCreateMattermost) GetChannelByName(context.Context, string, string) (mattermost.Channel, error) {
	return mattermost.Channel{}, &mattermost.APIError{StatusCode: http.StatusNotFound, Message: "not found"}
}
func (m *channelCreateMattermost) CreateChannel(_ context.Context, input mattermost.CreateChannelInput) (mattermost.Channel, error) {
	m.created = input
	if m.fail != nil {
		return mattermost.Channel{}, m.fail
	}
	typ, _ := mattermost.ChannelTypeFromVisibility(input.Visibility)
	return mattermost.Channel{ID: "remote-1", TeamID: input.TeamID, Name: input.Name, DisplayName: input.DisplayName, Header: input.Header, Type: typ}, nil
}

func TestCreateChannelCreatesRemoteAndKeepsInternalNoteLocal(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mm := &channelCreateMattermost{}
	mock.ExpectQuery("SELECT mattermost_team_id,agent_id").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"mattermost_team_id", "agent_id"}).AddRow("team-remote", nil))
	mock.ExpectExec("SELECT pg_advisory_lock").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT id FROM mattermost_channels").WithArgs(int64(4), "devops").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("INSERT INTO mattermost_channels").WithArgs("devops", "DevOps", "remote-1", int64(4), nil, "internal only", "visible header", "public").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	mock.ExpectQuery("SELECT c.id").WithArgs(int64(9)).WillReturnRows(channelResultRow())
	mock.ExpectExec("SELECT pg_advisory_unlock").WillReturnResult(sqlmock.NewResult(0, 1))
	response := channelCreateRequest(t, db, mm, `{"team_id":4,"name":"DevOps","display_name":"DevOps","internal_note":"internal only","header":"visible header","visibility":"public"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if mm.created.TeamID != "team-remote" || mm.created.Name != "devops" || mm.created.Header != "visible header" {
		t.Fatalf("remote input=%+v", mm.created)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateChannelRemoteFailureDoesNotCreateLocalActive(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	mm := &channelCreateMattermost{fail: &mattermost.APIError{StatusCode: 500, Message: "failed"}}
	mock.ExpectQuery("SELECT mattermost_team_id,agent_id").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"mattermost_team_id", "agent_id"}).AddRow("team-remote", nil))
	mock.ExpectExec("SELECT pg_advisory_lock").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT id FROM mattermost_channels").WithArgs(int64(4), "devops").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec("SELECT pg_advisory_unlock").WillReturnResult(sqlmock.NewResult(0, 1))
	response := channelCreateRequest(t, db, mm, `{"team_id":4,"name":"devops","display_name":"DevOps","internal_note":"internal only","visibility":"public"}`)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func channelCreateRequest(t *testing.T, db *sql.DB, mm mattermost.Client, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: db, MM: mm}}
	engine.Use(func(c *gin.Context) {
		c.Request = withPrincipal(c.Request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"catalog.channels.manage": {}}})
		c.Next()
	})
	engine.POST("/api/v1/channels", h.createChannel)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channels", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)
	return response
}

func channelResultRow() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "name", "display_name", "mattermost_channel_id", "mattermost_team_id", "team_display_name", "agent_id", "internal_note", "header", "visibility", "is_active", "members", "created_at", "updated_at", "sync_status", "last_seen_at", "last_sync_error", "last_sync_attempt_at"}).
		AddRow(9, "devops", "DevOps", "remote-1", 4, "Team", nil, "internal only", "visible header", "public", true, nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "active", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}
