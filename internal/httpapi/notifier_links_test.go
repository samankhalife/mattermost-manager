package httpapi

import (
	"context"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestNotifierMattermostBaseURLUsesRequestHostForLoopbackConfig(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(public_url,''),server_url FROM mattermost_configs WHERE is_active=TRUE ORDER BY id LIMIT 1")).WillReturnRows(sqlmock.NewRows([]string{"public_url", "server_url"}).AddRow("http://localhost:8065/", "http://localhost:8065/"))

	request := httptest.NewRequest("GET", "http://manager.example.test/api/v1/notifier/advanced", nil)
	request.Host = "manager.example.test:8081"
	got := (handler{d: Dependencies{DB: db}}).notifierMattermostBaseURL(context.Background(), request)
	if got != "http://manager.example.test:8065" {
		t.Fatalf("base URL = %q", got)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotifierThreadURLIncludesTeamPermalinkRoute(t *testing.T) {
	got := notifierThreadURL("https://chat.example.test/mattermost/", "team one", "post-id")
	if got != "https://chat.example.test/mattermost/team%20one/pl/post-id" {
		t.Fatalf("thread URL = %q", got)
	}
}

func TestNotifierMattermostBaseURLPreservesConfiguredPublicHost(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(public_url,''),server_url FROM mattermost_configs WHERE is_active=TRUE ORDER BY id LIMIT 1")).WillReturnRows(sqlmock.NewRows([]string{"public_url", "server_url"}).AddRow("https://chat.example.test/mattermost/", "http://mattermost:8065/"))

	request := httptest.NewRequest("GET", "https://manager.example.test/api/v1/notifier/advanced", nil)
	got := (handler{d: Dependencies{DB: db}}).notifierMattermostBaseURL(context.Background(), request)
	if got != "https://chat.example.test/mattermost" {
		t.Fatalf("base URL = %q", got)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
