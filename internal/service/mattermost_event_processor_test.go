package service

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMattermostEventProcessorSkipsBroadcastPost(t *testing.T) {
	for name, marker := range map[string]any{"boolean": true, "string": "true"} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			raw, err := json.Marshal(map[string]any{
				"type":       "posted",
				"channel_id": "channel-1",
				"team_id":    "team-1",
				"post": map[string]any{
					"id":         "post-1",
					"channel_id": "channel-1",
					"user_id":    "integration-1",
					"message":    "broadcast",
					"create_at":  10,
					"props":      map[string]any{"from_broadcast": marker},
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			mock.ExpectBegin()
			mock.ExpectQuery(regexp.QuoteMeta(`SELECT status = 'succeeded' FROM mattermost_events WHERE id=$1 FOR UPDATE`)).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"succeeded"}).AddRow(false))
			mock.ExpectExec(regexp.QuoteMeta(`UPDATE mattermost_events SET status='succeeded',succeeded_at=CURRENT_TIMESTAMP,last_error=NULL,lease_owner=NULL,leased_at=NULL,lease_expires_at=NULL,updated_at=CURRENT_TIMESTAMP WHERE id=$1`)).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			processor := MattermostEventProcessor{DB: db}
			if err := processor.Process(context.Background(), MattermostInboxEvent{ID: 7, RawEvent: raw}); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestParseMattermostEventIngesterShape(t *testing.T) {
	raw := json.RawMessage(`{"type":"posted","channel_id":"channel-1","team_id":"team-1","post":{"id":"post-1","channel_id":"channel-1","root_id":"","user_id":"customer-1","message":"hello","create_at":10,"props":{}}}`)
	event, err := parseMattermostEvent(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != "posted" || event.Post.ID != "post-1" || event.ChannelID != "channel-1" {
		t.Fatalf("unexpected parsed event: %#v", event)
	}
}
func TestParseMattermostEventWebsocketShape(t *testing.T) {
	raw := json.RawMessage(`{"event":"post_edited","data":{"channel_id":"channel-1","team_id":"team-1","post":"{\"id\":\"post-1\",\"channel_id\":\"channel-1\",\"user_id\":\"customer-1\",\"message\":\"edited\",\"create_at\":10,\"update_at\":20}"}}`)
	event, err := parseMattermostEvent(raw)
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != "post_edited" || event.Post.Message != "edited" || event.Post.UpdateAt != 20 {
		t.Fatalf("unexpected parsed websocket event: %#v", event)
	}
}
func TestParseMattermostEventRejectsInvalidPost(t *testing.T) {
	if _, err := parseMattermostEvent(json.RawMessage(`{"type":"posted","post":"not-json"}`)); err == nil {
		t.Fatal("expected invalid post error")
	}
}
