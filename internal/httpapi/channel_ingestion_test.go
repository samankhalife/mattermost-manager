package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type fakeChannelIngestionService struct {
	catalogQuery  ChannelIngestionCatalogQuery
	catalog       ChannelIngestionCatalog
	catalogErr    error
	channelID     string
	enabled       bool
	setResult     ChannelIngestionChannel
	setErr        error
	refresh       ChannelIngestionRefresh
	refreshErr    error
	status        ChannelIngestionStatus
	statusErr     error
	globalResult  any
	globalErr     error
	globalEnabled bool
}

func (f *fakeChannelIngestionService) Catalog(_ context.Context, query ChannelIngestionCatalogQuery) (ChannelIngestionCatalog, error) {
	f.catalogQuery = query
	return f.catalog, f.catalogErr
}
func (f *fakeChannelIngestionService) SetChannelEnabled(_ context.Context, id string, enabled bool) (ChannelIngestionChannel, error) {
	f.channelID, f.enabled = id, enabled
	return f.setResult, f.setErr
}
func (f *fakeChannelIngestionService) Refresh(context.Context) (ChannelIngestionRefresh, error) {
	return f.refresh, f.refreshErr
}
func (f *fakeChannelIngestionService) Status(context.Context) (ChannelIngestionStatus, error) {
	return f.status, f.statusErr
}
func (f *fakeChannelIngestionService) GlobalStatus(context.Context) (any, error) {
	return f.globalResult, f.statusErr
}
func (f *fakeChannelIngestionService) SetGlobalEnabled(_ context.Context, enabled bool) (any, error) {
	f.globalEnabled = enabled
	return f.globalResult, f.globalErr
}

func TestChannelIngestionCatalogPassesFiltersAndPagination(t *testing.T) {
	db, mock := channelIngestionDB(t, []string{"catalog.channels.view"})
	defer db.Close()
	service := &fakeChannelIngestionService{catalog: ChannelIngestionCatalog{Total: 3, Channels: []ChannelIngestionChannel{{ID: "channel-1", Name: "support", Enabled: true}}}}
	request := authenticatedIngestionRequest(t, http.MethodGet, "/api/v1/channels/ingestion-catalog?page=2&per_page=10&search=sup&team=team-a&visibility=public&membership=member", "")
	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: service}).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if want := (ChannelIngestionCatalogQuery{Page: 2, PerPage: 10, Search: "sup", Team: "team-a", Visibility: "public", Membership: "member"}); service.catalogQuery != want {
		t.Fatalf("catalog query=%+v want=%+v", service.catalogQuery, want)
	}
	var body struct {
		Data []ChannelIngestionChannel `json:"data"`
		Meta pageMeta                  `json:"meta"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 || body.Data[0].ID != "channel-1" || body.Meta.Total != 3 || body.Meta.Page != 2 {
		t.Fatalf("body=%+v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestChannelIngestionWritesRequireManagePermission(t *testing.T) {
	db, mock := channelIngestionDB(t, []string{"catalog.channels.view"})
	defer db.Close()
	request := authenticatedIngestionRequest(t, http.MethodPut, "/api/v1/channels/channel-1/ingestion", `{"enabled":true}`)
	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{}}).ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSetChannelIngestionValidatesAndUpdates(t *testing.T) {
	t.Run("enabled is required", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"catalog.channels.manage"})
		defer db.Close()
		request := authenticatedIngestionRequest(t, http.MethodPut, "/api/v1/channels/channel-1/ingestion", `{}`)
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{}}).ServeHTTP(response, request)
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("updates channel", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"catalog.channels.manage"})
		defer db.Close()
		service := &fakeChannelIngestionService{setResult: ChannelIngestionChannel{ID: "channel-1", Enabled: false}}
		request := authenticatedIngestionRequest(t, http.MethodPut, "/api/v1/channels/channel-1/ingestion", `{"enabled":false}`)
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: service}).ServeHTTP(response, request)
		if response.Code != http.StatusOK || service.channelID != "channel-1" || service.enabled {
			t.Fatalf("status=%d body=%s id=%q enabled=%t", response.Code, response.Body.String(), service.channelID, service.enabled)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestChannelIngestionRefreshAndStatus(t *testing.T) {
	t.Run("refresh requires manage and returns result", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"catalog.channels.manage"})
		defer db.Close()
		at := time.Now().UTC().Round(time.Second)
		request := authenticatedIngestionRequest(t, http.MethodPost, "/api/v1/channels/ingestion-refresh", "")
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{refresh: ChannelIngestionRefresh{RefreshedAt: at}}}).ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("status accepts view", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"catalog.channels.view"})
		defer db.Close()
		request := authenticatedIngestionRequest(t, http.MethodGet, "/api/v1/channels/ingestion-status", "")
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{status: ChannelIngestionStatus{Status: "connected"}}}).ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRealtimeIngestionSettings(t *testing.T) {
	t.Run("view returns global status", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.view"})
		defer db.Close()
		service := &fakeChannelIngestionService{globalResult: map[string]any{"enabled": true, "connection_status": "connecting", "worker_health": "running", "selected_channel_count": 3}}
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: service}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodGet, "/api/v1/settings/realtime-ingestion", ""))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"enabled":true`) || !strings.Contains(response.Body.String(), `"worker_health":"running"`) || !strings.Contains(response.Body.String(), `"selected_channel_count":3`) {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("manage permission required", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.view"})
		defer db.Close()
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{}}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodPatch, "/api/v1/settings/realtime-ingestion", `{"enabled":true}`))
		if response.Code != http.StatusForbidden {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("validates boolean", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.manage"})
		defer db.Close()
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{}}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodPatch, "/api/v1/settings/realtime-ingestion", `{}`))
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("side effect fence blocks writes", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.manage"})
		defer db.Close()
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{}, SideEffectFence: true}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodPatch, "/api/v1/settings/realtime-ingestion", `{"enabled":true}`))
		if response.Code != http.StatusForbidden {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("prerequisite returns conflict", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.manage"})
		defer db.Close()
		service := &fakeChannelIngestionService{globalErr: ErrRealtimeIngestionPrerequisite{Message: "select a channel"}}
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: service}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodPatch, "/api/v1/settings/realtime-ingestion", `{"enabled":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "select a channel") {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("updates setting", func(t *testing.T) {
		db, mock := channelIngestionDB(t, []string{"settings.realtime-ingestion.manage"})
		defer db.Close()
		service := &fakeChannelIngestionService{globalResult: map[string]any{"enabled": true}}
		response := httptest.NewRecorder()
		NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: service}).ServeHTTP(response, authenticatedIngestionRequest(t, http.MethodPatch, "/api/v1/settings/realtime-ingestion", `{"enabled":true}`))
		if response.Code != http.StatusOK || !service.globalEnabled {
			t.Fatalf("status=%d body=%s enabled=%t", response.Code, response.Body.String(), service.globalEnabled)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestChannelIngestionErrors(t *testing.T) {
	db, mock := channelIngestionDB(t, []string{"catalog.channels.manage"})
	defer db.Close()
	request := authenticatedIngestionRequest(t, http.MethodPut, "/api/v1/channels/missing/ingestion", `{"enabled":true}`)
	response := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: channelIngestionJWT.service, ChannelIngestion: &fakeChannelIngestionService{setErr: ErrChannelIngestionNotFound}}).ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

var channelIngestionJWT jwtTestFixture

func channelIngestionDB(t *testing.T, permissions []string) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	channelIngestionJWT = newJWTTestFixture(t, db, mock, permissions...)
	channelIngestionJWT.expectRequest(mock, permissions...)
	return db, mock
}

func authenticatedIngestionRequest(t *testing.T, method, target, body string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	channelIngestionJWT.authorize(request)
	return request
}
