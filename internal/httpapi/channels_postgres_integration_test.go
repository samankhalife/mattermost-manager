package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type functionalChannelMattermost struct {
	mattermost.UnavailableClient
	mu             sync.Mutex
	channelsByName map[string]mattermost.Channel
	channelsByID   map[string]mattermost.Channel
	createInputs   []mattermost.CreateChannelInput
	getFailure     error
	createFailure  error
	updateCalls    int
}

func newFunctionalChannelMattermost() *functionalChannelMattermost {
	return &functionalChannelMattermost{channelsByName: map[string]mattermost.Channel{}, channelsByID: map[string]mattermost.Channel{}}
}

func channelKey(teamID, name string) string { return teamID + ":" + name }

func (m *functionalChannelMattermost) GetChannelByName(_ context.Context, teamID, name string) (mattermost.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if channel, ok := m.channelsByName[channelKey(teamID, name)]; ok {
		return channel, nil
	}
	return mattermost.Channel{}, &mattermost.APIError{StatusCode: http.StatusNotFound, Message: "not found"}
}

func (m *functionalChannelMattermost) CreateChannel(_ context.Context, input mattermost.CreateChannelInput) (mattermost.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createFailure != nil {
		return mattermost.Channel{}, m.createFailure
	}
	key := channelKey(input.TeamID, input.Name)
	if _, exists := m.channelsByName[key]; exists {
		return mattermost.Channel{}, &mattermost.APIError{StatusCode: http.StatusConflict, Message: "exists"}
	}
	m.createInputs = append(m.createInputs, input)
	typ, _ := mattermost.ChannelTypeFromVisibility(input.Visibility)
	channel := mattermost.Channel{ID: fmt.Sprintf("remote-%d", len(m.createInputs)), TeamID: input.TeamID, Name: input.Name, DisplayName: input.DisplayName, Header: input.Header, Type: typ}
	m.channelsByName[key] = channel
	m.channelsByID[channel.ID] = channel
	return channel, nil
}

func (m *functionalChannelMattermost) GetChannel(_ context.Context, id string) (mattermost.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getFailure != nil {
		return mattermost.Channel{}, m.getFailure
	}
	channel, ok := m.channelsByID[id]
	if !ok {
		return mattermost.Channel{}, &mattermost.APIError{StatusCode: http.StatusNotFound, Message: "not found"}
	}
	return channel, nil
}

func (m *functionalChannelMattermost) UpdateChannelHeader(_ context.Context, id, displayName, header string) (mattermost.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	channel, ok := m.channelsByID[id]
	if !ok {
		return mattermost.Channel{}, &mattermost.APIError{StatusCode: http.StatusNotFound, Message: "not found"}
	}
	m.updateCalls++
	channel.DisplayName, channel.Header = displayName, header
	m.channelsByID[id] = channel
	m.channelsByName[channelKey(channel.TeamID, channel.Name)] = channel
	return channel, nil
}

func TestChannelLifecyclePostgresAndFakeMattermost(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("CHANNEL_TEST_DATABASE_URL"))
	if baseURL == "" {
		t.Skip("CHANNEL_TEST_DATABASE_URL is not set")
	}
	base, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := fmt.Sprintf("channel_test_%d", time.Now().UnixNano())
	if _, err = base.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = base.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`) })

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = createChannelFixtureSchema(db); err != nil {
		t.Fatal(err)
	}
	var teamID int64
	if err = db.QueryRow(`INSERT INTO mattermost_teams(name,display_name,mattermost_team_id,visibility,is_active) VALUES('team','Team','team-remote','public',TRUE) RETURNING id`).Scan(&teamID); err != nil {
		t.Fatal(err)
	}

	mm := newFunctionalChannelMattermost()
	server := channelFunctionalServer(db, mm)

	createBody := fmt.Sprintf(`{"team_id":%d,"name":"Dev Ops","display_name":"DevOps","internal_note":"internal only","header":"visible header","type":"O"}`, teamID)
	first := performJSON(server, http.MethodPost, "/api/v1/channels", createBody)
	if first.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", first.Code, first.Body.String())
	}
	var created struct {
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	remoteID, _ := created.Data["mattermost_channel_id"].(string)
	if remoteID == "" || strings.HasPrefix(remoteID, "temp-") {
		t.Fatalf("remote id=%q", remoteID)
	}
	if len(mm.createInputs) != 1 || mm.createInputs[0].Header != "visible header" {
		t.Fatalf("create inputs=%+v", mm.createInputs)
	}

	var note, header, status string
	if err = db.QueryRow(`SELECT internal_note,header,sync_status FROM mattermost_channels WHERE mattermost_channel_id=$1`, remoteID).Scan(&note, &header, &status); err != nil {
		t.Fatal(err)
	}
	if note != "internal only" || header != "visible header" || status != "active" {
		t.Fatalf("local note=%q header=%q status=%q", note, header, status)
	}

	// Internal-note-only edits must not call Mattermost.
	channelID := int64(created.Data["id"].(float64))
	edit := performJSON(server, http.MethodPatch, fmt.Sprintf("/api/v1/channels/%d", channelID), `{"display_name":"DevOps","internal_note":"changed locally","header":"visible header","type":"O"}`)
	if edit.Code != http.StatusOK {
		t.Fatalf("edit status=%d body=%s", edit.Code, edit.Body.String())
	}
	if mm.updateCalls != 0 {
		t.Fatalf("internal note edit made %d remote updates", mm.updateCalls)
	}

	// Sync preserves the local internal note.
	syncResp := performJSON(server, http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/sync", channelID), `{}`)
	if syncResp.Code != http.StatusOK {
		t.Fatalf("sync status=%d body=%s", syncResp.Code, syncResp.Body.String())
	}
	if err = db.QueryRow(`SELECT internal_note FROM mattermost_channels WHERE id=$1`, channelID).Scan(&note); err != nil || note != "changed locally" {
		t.Fatalf("note=%q err=%v", note, err)
	}

	// A transient remote failure is persisted distinctly from a missing channel.
	mm.mu.Lock()
	mm.getFailure = &mattermost.APIError{StatusCode: http.StatusBadGateway, Message: "temporary"}
	mm.mu.Unlock()
	transient := performJSON(server, http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/sync", channelID), `{}`)
	if transient.Code != http.StatusBadGateway {
		t.Fatalf("transient status=%d body=%s", transient.Code, transient.Body.String())
	}
	var syncError string
	if err = db.QueryRow(`SELECT sync_status,last_sync_error FROM mattermost_channels WHERE id=$1`, channelID).Scan(&status, &syncError); err != nil || status != "sync_failed" || syncError == "" {
		t.Fatalf("sync status=%q error=%q err=%v", status, syncError, err)
	}
	mm.mu.Lock()
	mm.getFailure = nil
	mm.mu.Unlock()

	// Remote 404 creates a true stale state.
	mm.mu.Lock()
	delete(mm.channelsByID, remoteID)
	mm.mu.Unlock()
	missing := performJSON(server, http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/sync", channelID), `{}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status=%d body=%s", missing.Code, missing.Body.String())
	}
	var active bool
	if err = db.QueryRow(`SELECT sync_status,is_active FROM mattermost_channels WHERE id=$1`, channelID).Scan(&status, &active); err != nil || status != "stale" || active {
		t.Fatalf("stale status=%q active=%v err=%v", status, active, err)
	}

	// Existing standard channels link without creating duplicates.
	general := mattermost.Channel{ID: "general-id", TeamID: "team-remote", Name: "town-square", DisplayName: "General", Type: "O"}
	mm.mu.Lock()
	mm.channelsByName[channelKey(general.TeamID, general.Name)] = general
	mm.channelsByID[general.ID] = general
	mm.mu.Unlock()
	generalResp := performJSON(server, http.MethodPost, "/api/v1/channels", fmt.Sprintf(`{"team_id":%d,"name":"town-square","display_name":"General","type":"O"}`, teamID))
	if generalResp.Code != http.StatusCreated {
		t.Fatalf("general status=%d body=%s", generalResp.Code, generalResp.Body.String())
	}
	if len(mm.createInputs) != 1 {
		t.Fatalf("existing channel triggered create: %+v", mm.createInputs)
	}

	// Concurrent requests for the same canonical name create at most one remote channel.
	concurrentBody := fmt.Sprintf(`{"team_id":%d,"name":"Concurrent","display_name":"Concurrent","type":"O"}`, teamID)
	responses := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses <- performJSON(server, http.MethodPost, "/api/v1/channels", concurrentBody)
		}()
	}
	wg.Wait()
	close(responses)
	createdCount, conflictCount := 0, 0
	for response := range responses {
		switch response.Code {
		case http.StatusCreated:
			createdCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("concurrent status=%d body=%s", response.Code, response.Body.String())
		}
	}
	if createdCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent created=%d conflict=%d", createdCount, conflictCount)
	}
	if len(mm.createInputs) != 2 {
		t.Fatalf("concurrent create calls=%d inputs=%+v", len(mm.createInputs), mm.createInputs)
	}
}

func TestChannelRetryCreatePostgres(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("CHANNEL_TEST_DATABASE_URL"))
	if baseURL == "" {
		t.Skip("CHANNEL_TEST_DATABASE_URL is not set")
	}
	base, _ := sql.Open("pgx", baseURL)
	defer base.Close()
	schema := fmt.Sprintf("channel_retry_%d", time.Now().UnixNano())
	if _, err := base.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = base.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`) })
	u, _ := url.Parse(baseURL)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, _ := sql.Open("pgx", u.String())
	defer db.Close()
	if err := createChannelFixtureSchema(db); err != nil {
		t.Fatal(err)
	}
	var teamID, channelID int64
	if err := db.QueryRow(`INSERT INTO mattermost_teams(name,display_name,mattermost_team_id,visibility,is_active) VALUES('team','Team','team-remote','public',TRUE) RETURNING id`).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO mattermost_channels(name,display_name,mattermost_channel_id,mattermost_team_id,internal_note,visibility,is_active,sync_status) VALUES('legacy','Legacy','temp-old',$1,'keep me','public',FALSE,'create_failed') RETURNING id`, teamID).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	mm := newFunctionalChannelMattermost()
	server := channelFunctionalServer(db, mm)
	resp := performJSON(server, http.MethodPost, fmt.Sprintf("/api/v1/channels/%d/retry-create", channelID), `{}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("retry status=%d body=%s", resp.Code, resp.Body.String())
	}
	var remote, note, status string
	if err := db.QueryRow(`SELECT mattermost_channel_id,internal_note,sync_status FROM mattermost_channels WHERE id=$1`, channelID).Scan(&remote, &note, &status); err != nil || strings.HasPrefix(remote, "temp-") || note != "keep me" || status != "active" {
		t.Fatalf("remote=%q note=%q status=%q err=%v", remote, note, status, err)
	}
}

func createChannelFixtureSchema(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE mattermost_teams (id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL,display_name TEXT NOT NULL,mattermost_team_id TEXT NOT NULL UNIQUE,agent_id BIGINT,type TEXT NOT NULL,is_active BOOLEAN NOT NULL);
CREATE TABLE mattermost_channels (id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL,display_name TEXT NOT NULL,mattermost_channel_id TEXT NOT NULL UNIQUE,mattermost_team_id BIGINT NOT NULL REFERENCES mattermost_teams(id),agent_id BIGINT,purpose TEXT,internal_note TEXT,header TEXT,visibility TEXT NOT NULL DEFAULT 'public',is_active BOOLEAN NOT NULL DEFAULT TRUE,members JSONB,created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,sync_status TEXT NOT NULL DEFAULT 'active',last_seen_at TIMESTAMPTZ,last_sync_error TEXT,last_sync_attempt_at TIMESTAMPTZ);
CREATE UNIQUE INDEX mattermost_channels_team_name_uq ON mattermost_channels(mattermost_team_id,name) WHERE mattermost_channel_id NOT LIKE 'temp-%';`)
	return err
}

func channelFunctionalServer(db *sql.DB, mm mattermost.Client) http.Handler {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := handler{d: Dependencies{DB: db, MM: mm}}
	r.Use(func(c *gin.Context) {
		c.Request = withPrincipal(c.Request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"catalog.channels.view": {}, "catalog.channels.manage": {}}})
		c.Next()
	})
	r.POST("/api/v1/channels", h.createChannel)
	r.PATCH("/api/v1/channels/:id", h.updateChannel)
	r.POST("/api/v1/channels/:id/sync", h.syncChannel)
	r.POST("/api/v1/channels/:id/retry-create", h.retryCreateChannel)
	return r
}

func performJSON(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}
