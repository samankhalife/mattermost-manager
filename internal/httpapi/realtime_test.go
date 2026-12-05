package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gorilla/websocket"
)

func TestRealtimeRejectsUnauthenticatedUpgrade(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler(Dependencies{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/realtime", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRealtimeRejectsCrossOriginRequest(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	ticket := expectRealtimeTicket(t, fixture, mock)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/realtime?ticket="+url.QueryEscape(ticket), nil)
	request.Host = "manager.test"
	request.Header.Set("Origin", "http://attacker.test")
	w := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service}).ServeHTTP(w, request)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRealtimeSubscriptionAndPublishFiltering(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := newJWTTestFixture(t, db, mock, "operations.notifier.view")
	ticket := expectRealtimeTicket(t, fixture, mock)
	hub := NewRealtimeHub()
	server := httptest.NewServer(NewHandler(Dependencies{DB: db, Auth: fixture.service, Realtime: hub}))
	defer server.Close()
	wsURL, _ := url.Parse(server.URL)
	wsURL.Scheme = "ws"
	wsURL.Path = "/api/v1/realtime"
	query := wsURL.Query()
	query.Set("ticket", ticket)
	wsURL.RawQuery = query.Encode()
	header := http.Header{}
	header.Set("Origin", server.URL)
	conn, response, err := websocket.DefaultDialer.Dial(wsURL.String(), header)
	if err != nil {
		if response != nil {
			t.Fatalf("dial: %v (%s)", err, response.Status)
		}
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(realtimeCommand{Type: "subscribe", Topic: "notifier:7"}); err != nil {
		t.Fatal(err)
	}
	var ack RealtimeEvent
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatal(err)
	}
	if ack.Type != "subscribed" || ack.Topic != "notifier:7" {
		t.Fatalf("unexpected subscribe acknowledgement: %+v", ack)
	}
	unmatched, _ := NewRealtimeEvent("notifier:8", "updated", map[string]int{"id": 8})
	if err := hub.Publish(context.Background(), unmatched); err != nil {
		t.Fatal(err)
	}
	matched, _ := NewRealtimeEvent("notifier:7", "updated", map[string]int{"id": 7})
	if err := hub.Publish(context.Background(), matched); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var event RealtimeEvent
	if err := conn.ReadJSON(&event); err != nil {
		t.Fatal(err)
	}
	if event.Topic != "notifier:7" || event.Type != "updated" {
		t.Fatalf("unexpected published event: %+v", event)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectRealtimeTicket(t *testing.T, fixture jwtTestFixture, mock sqlmock.Sqlmock) string {
	t.Helper()
	mock.ExpectExec("INSERT INTO auth_websocket_tickets").WillReturnResult(sqlmock.NewResult(1, 1))
	principal := jwtPrincipal("operations.notifier.view")
	ticket, _, err := fixture.service.CreateWebSocketTicket(context.Background(), principal)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE auth_websocket_tickets SET consumed_at").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "session_id", "auth_version"}).AddRow(1, principal.SessionID, 1))
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM auth_refresh_sessions").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=\\$1").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "is_super_admin", "status", "auth_version"}).AddRow(1, "Agent", "agent@example.test", false, "active", 1))
	expectJWTPermissions(mock, []string{"operations.notifier.view"})
	return ticket
}

func jwtPrincipal(permissions ...string) browserPrincipal {
	values := map[string]struct{}{}
	for _, permission := range permissions {
		values[permission] = struct{}{}
	}
	return browserPrincipal{AgentID: 1, SessionID: "session", AuthVersion: 1, Permissions: values}
}

func TestRealtimeDisconnectUnregistersClient(t *testing.T) {
	hub := NewRealtimeHub()
	client := hub.register(nil, browserPrincipal{})
	hub.unregister(client)
	hub.mu.RLock()
	count := len(hub.clients)
	hub.mu.RUnlock()
	if count != 0 {
		t.Fatalf("registered clients=%d", count)
	}
	select {
	case <-client.done:
	default:
		t.Fatal("client done channel was not closed")
	}
}

func TestRealtimeSubscriptionRequiresNotifierPermission(t *testing.T) {
	client := &realtimeClient{principal: browserPrincipal{}, subscriptions: make(map[string]struct{})}
	if err := client.subscribe("notifier"); err != ErrRealtimeForbiddenTopic {
		t.Fatalf("error=%v", err)
	}
	if err := client.subscribe("unknown"); err != ErrRealtimeInvalidTopic {
		t.Fatalf("error=%v", err)
	}
}
