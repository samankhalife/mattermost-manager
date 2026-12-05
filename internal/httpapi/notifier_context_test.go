package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type contextMattermost struct{ mattermost.UnavailableClient }

func (contextMattermost) GetUser(context.Context, string) (mattermost.User, error) {
	return mattermost.User{ID: "user-1", Username: "customer", Email: "customer@example.com", FirstName: "Test", LastName: "User"}, nil
}

func contextRequest(t *testing.T, db *sql.DB, mm mattermost.Client, principal auth.Principal, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: db, MM: mm}}
	engine.Use(func(c *gin.Context) { c.Request = withPrincipal(c.Request, principal); c.Next() })
	engine.GET("/api/v1/notifier/:id/context", h.notifierContext)
	engine.GET("/api/v1/notifier/:id/recent-user-threads", h.notifierRecentUserThreads)
	engine.GET("/api/v1/notifier/:id/recent-team-threads", h.notifierRecentTeamThreads)
	request := httptest.NewRequest(method, path, nil)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func contextNotificationRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"post_id", "channel_id", "team_id", "user_id", "message", "team_name", "customer_posts", "first_reply_seconds", "resolution_seconds"}).
		AddRow("post-1", "channel-1", "team-1", "user-1", "Root message", "core", 5, 90, nil)
}

func keys(value map[string]any) map[string]struct{} {
	out := make(map[string]struct{}, len(value))
	for key := range value {
		out[key] = struct{}{}
	}
	return out
}

func assertKeys(t *testing.T, value map[string]any, expected ...string) {
	t.Helper()
	want := make(map[string]struct{}, len(expected))
	for _, key := range expected {
		want[key] = struct{}{}
	}
	if !reflect.DeepEqual(keys(value), want) {
		t.Fatalf("keys=%v want=%v value=%v", keys(value), want, value)
	}
}

func TestNotifierContextReturnsMinimalAllowlistedContract(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT n.mattermost_post_id").WithArgs(int64(42)).WillReturnRows(contextNotificationRows())
	mock.ExpectQuery("FROM mattermost_teams t").WithArgs("team-1").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name", "description", "type", "active", "sync_status", "members", "panel_email", "account_id", "default_locale", "last_seen"}).AddRow(4, "core", "Core", "Team", "O", true, "active", 12, "panel@example.com", "acct-1", "fa", now))
	mock.ExpectQuery("FROM products p").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("IaaS").AddRow("PaaS"))
	mock.ExpectQuery("SELECT name,display_name.*FROM mattermost_channels.*mattermost_team_id").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"name", "display_name"}).AddRow("town-square", "Town Square").AddRow("support", "Support"))
	mock.ExpectQuery("FROM mattermost_channels WHERE").WithArgs("channel-1").WillReturnRows(sqlmock.NewRows([]string{"name", "display_name", "visibility", "active", "sync"}).AddRow("town-square", "Town Square", "public", true, "active"))
	principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}, "catalog.users.view": {}, "catalog.users.manage": {}, "catalog.teams.view": {}}}
	response := contextRequest(t, db, contextMattermost{}, principal, http.MethodGet, "/api/v1/notifier/42/context")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Data map[string]map[string]any `json:"data"`
		Meta map[string]any            `json:"meta"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 4 || payload.Data["thread"] == nil || payload.Data["user"] == nil || payload.Data["team"] == nil || payload.Data["channel"] == nil {
		t.Fatalf("unexpected data sections: %#v", payload.Data)
	}
	assertKeys(t, payload.Data["thread"], "notification_id", "message", "thread_url", "customer_posts_count", "first_reply_seconds", "resolution_seconds")
	if payload.Data["thread"]["first_reply_seconds"] != float64(90) || payload.Data["thread"]["resolution_seconds"] != nil {
		t.Fatalf("thread timings=%#v", payload.Data["thread"])
	}
	assertKeys(t, payload.Data["user"], "username", "display_name", "first_name", "last_name", "email", "is_bot")
	assertKeys(t, payload.Data["team"], "name", "display_name", "description", "type", "is_active", "sync_status", "members_count", "channels", "panel_email", "account_id", "default_locale", "products", "last_seen_at")
	assertKeys(t, payload.Data["channel"], "name", "display_name", "visibility", "is_active", "sync_status")
	assertKeys(t, payload.Meta, "can_view_user", "can_view_team")
	products, ok := payload.Data["team"]["products"].([]any)
	if !ok || len(products) != 2 {
		t.Fatalf("products=%#v", payload.Data["team"]["products"])
	}
	for _, item := range products {
		product := item.(map[string]any)
		assertKeys(t, product, "name")
	}
	for _, forbidden := range []string{"mattermost_post_id", "mattermost_user_id", "mattermost_team_id", "mattermost_channel_id", "posted_at", "created_at", "updated_at"} {
		if strings.Contains(response.Body.String(), `"`+forbidden+`"`) {
			t.Fatalf("response contains forbidden key %q: %s", forbidden, response.Body.String())
		}
	}
	if strings.Contains(response.Body.String(), `"operational"`) {
		t.Fatalf("response contains operational object: %s", response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierContextPermissionGatesUserEmailTeamAndProducts(t *testing.T) {
	t.Run("no catalog permissions", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT n.mattermost_post_id").WithArgs(int64(42)).WillReturnRows(contextNotificationRows())
		principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}}}
		response := contextRequest(t, db, contextMattermost{}, principal, http.MethodGet, "/api/v1/notifier/42/context")
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"user":null`) || !strings.Contains(response.Body.String(), `"team":null`) || !strings.Contains(response.Body.String(), `"channel":null`) {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("user view omits email", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT n.mattermost_post_id").WithArgs(int64(42)).WillReturnRows(contextNotificationRows())
		principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}, "catalog.users.view": {}}}
		response := contextRequest(t, db, contextMattermost{}, principal, http.MethodGet, "/api/v1/notifier/42/context")
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		var payload struct {
			Data struct {
				User map[string]any `json:"user"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if email, ok := payload.Data.User["email"]; !ok || email != "" {
			t.Fatalf("email leaked: %#v", payload.Data.User)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNotifierContextTeamWithoutProductsReturnsEmptyArray(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT n.mattermost_post_id").WithArgs(int64(42)).WillReturnRows(contextNotificationRows())
	mock.ExpectQuery("FROM mattermost_teams t").WithArgs("team-1").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name", "description", "type", "active", "sync_status", "members", "panel_email", "account_id", "default_locale", "last_seen"}).AddRow(4, "core", "Core", nil, "O", true, "active", 12, nil, nil, "fa", now))
	mock.ExpectQuery("FROM products p").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery("SELECT name,display_name.*FROM mattermost_channels.*mattermost_team_id").WithArgs(int64(4)).WillReturnRows(sqlmock.NewRows([]string{"name", "display_name"}))
	mock.ExpectQuery("FROM mattermost_channels WHERE").WithArgs("channel-1").WillReturnRows(sqlmock.NewRows([]string{"name", "display_name", "visibility", "active", "sync"}).AddRow("town-square", "Town Square", "public", true, "active"))
	principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}, "catalog.teams.view": {}}}
	response := contextRequest(t, db, nil, principal, http.MethodGet, "/api/v1/notifier/42/context")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"products":[]`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func recentRows(now time.Time) *sqlmock.Rows {
	columns := []string{"id", "username", "name", "team", "channel", "message", "posted_at", "updated_at", "read", "archived", "incident", "workflow", "new_messages", "post_id", "assigned", "product", "tag", "comments"}
	return sqlmock.NewRows(columns).
		AddRow(3, "customer", "Customer", "core", "support", "Newest", now, now, false, false, true, "incident", 2, "post-3", "Agent", "Core", "Incident", 1).
		AddRow(2, "customer", "Customer", "core", "general", "Older", now.Add(-time.Hour), now.Add(-time.Hour), true, true, false, "active", 0, "post-2", nil, nil, nil, 0)
}

func TestNotifierRecentUserThreadsEnforcesLimitAndPreservesNewestFirst(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT mattermost_user_id FROM channel_notifications WHERE id=$1")).WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"mattermost_user_id"}).AddRow("user-1"))
	mock.ExpectQuery("WHERE n.mattermost_user_id=\\$1 AND n.merged_into_notification_id IS NULL ORDER BY n.posted_at DESC").WithArgs("user-1", 2).WillReturnRows(recentRows(now))
	principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}, "catalog.users.view": {}}}
	response := contextRequest(t, db, nil, principal, http.MethodGet, "/api/v1/notifier/42/recent-user-threads?limit=2")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Data []struct {
			ID       int64 `json:"id"`
			Incident bool  `json:"is_incident"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 2 || payload.Data[0].ID != 3 || !payload.Data[0].Incident || payload.Data[1].ID != 2 {
		t.Fatalf("unexpected recent rows: %+v", payload.Data)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierRecentTeamThreadsRejectsMissingTeamPermission(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}}}
	response := contextRequest(t, db, nil, principal, http.MethodGet, "/api/v1/notifier/42/recent-team-threads")
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierRecentThreadsRejectsLimitAboveTen(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	principal := auth.Principal{Permissions: map[string]struct{}{"operations.notifier.view": {}, "catalog.teams.view": {}}}
	response := contextRequest(t, db, nil, principal, http.MethodGet, "/api/v1/notifier/42/recent-team-threads?limit=11")
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
