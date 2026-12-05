package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
)

func TestSurveyTestTargetsScopesChannelsToTeam(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT id,COALESCE\\(display_name,name\\) FROM mattermost_teams").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(4, "Support"))
	mock.ExpectQuery("SELECT id,display_name,name FROM mattermost_channels").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"id", "display_name", "name"}).AddRow(9, "Announcement", "off-topic"))
	response := surveyTargetRequest(t, db, http.MethodGet, "/api/v1/surveys/settings/test-targets?team_id=4", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"channel_name":"off-topic"`) {
		t.Fatalf("body=%s", response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSurveyTestRejectsMismatchedChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE t.id=$1 AND c.id=$2 AND t.is_active=TRUE AND c.is_active=TRUE AND t.sync_status='active' AND c.sync_status='active' AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp-%' FOR SHARE`)).WithArgs(int64(4), int64(9)).WillReturnError(sql.ErrNoRows)
	response := surveyTargetRequest(t, db, http.MethodPost, "/api/v1/surveys/settings/test-survey", `{"team_id":4,"channel_id":9}`)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func surveyTargetRequest(t *testing.T, db *sql.DB, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: db, Surveys: &surveys.Service{DB: db}, MMProvider: mattermost.NewProvider(nil)}}
	engine.Use(func(c *gin.Context) {
		c.Request = withPrincipal(c.Request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"surveys.settings.manage": {}}})
		c.Next()
	})
	engine.GET("/api/v1/surveys/settings/test-targets", h.surveyTestTargets)
	engine.POST("/api/v1/surveys/settings/test-survey", h.testSurvey)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, req)
	return response
}
