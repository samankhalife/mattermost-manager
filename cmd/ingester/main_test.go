package main

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

func TestEventKeyUsesEventTypePostAndEventTimestamp(t *testing.T) {
	event := mattermost.PostEvent{
		Type: mattermost.PostEdited,
		Post: mattermost.Post{ID: "post-1", CreateAt: 10, Props: map[string]any{"update_at": float64(20)}},
	}
	if got, want := eventKey(event), "post_edited:post-1:20"; got != want {
		t.Fatalf("eventKey() = %q, want %q", got, want)
	}

	event.Type = mattermost.PostDeleted
	event.Post.Props = map[string]any{"delete_at": float64(30)}
	if got, want := eventKey(event), "post_deleted:post-1:30"; got != want {
		t.Fatalf("eventKey() = %q, want %q", got, want)
	}
}

func TestEnqueueUpdatesLastEventOnlyForNewEvent(t *testing.T) {
	tests := []struct {
		name     string
		inserted int64
	}{
		{name: "new event", inserted: 1},
		{name: "duplicate event", inserted: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			event := mattermost.PostEvent{
				Type:      mattermost.PostPosted,
				ChannelID: "channel-1",
				Post:      mattermost.Post{ID: "post-1", UserID: "user-1", CreateAt: 10},
			}
			mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO mattermost_events (`)).
				WithArgs(eventKey(event), string(event.Type), event.Post.ID, event.ChannelID, event.Post.CreateAt, sqlmock.AnyArg()).
				WillReturnResult(sqlmock.NewResult(0, tt.inserted))
			if tt.inserted == 1 {
				mock.ExpectExec(regexp.QuoteMeta(`UPDATE mattermost_realtime_ingestion_settings SET last_event_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE singleton=TRUE`)).
					WillReturnResult(sqlmock.NewResult(0, 1))
			}

			if err := enqueue(context.Background(), db, event); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestShouldIngestAcceptsOnlyConfiguredHumanPosts(t *testing.T) {
	enabled := map[string]int64{"channel-1": 1}
	ownUsers := map[string]struct{}{"bot-1": {}}
	base := mattermost.PostEvent{ChannelID: "channel-1", Post: mattermost.Post{ID: "post-1", UserID: "customer-1"}}

	if !shouldIngest(base, enabled, ownUsers) {
		t.Fatal("shouldIngest() rejected configured human post")
	}

	for name, event := range map[string]mattermost.PostEvent{
		"channel is not explicitly enabled": {ChannelID: "channel-2", Post: base.Post},
		"broadcast boolean marker":          {ChannelID: "channel-1", Post: mattermost.Post{ID: "post-1", UserID: "integration-1", Props: map[string]any{"from_broadcast": true}}},
		"broadcast string marker":           {ChannelID: "channel-1", Post: mattermost.Post{ID: "post-1", UserID: "integration-1", Props: map[string]any{"from_broadcast": "true"}}},
		"system post":                       {ChannelID: "channel-1", Post: mattermost.Post{ID: "post-1", UserID: "system", Props: map[string]any{"type": "system_join_channel"}}},
		"missing sender":                    {ChannelID: "channel-1", Post: mattermost.Post{ID: "post-1"}},
		"missing post":                      {ChannelID: "channel-1", Post: mattermost.Post{UserID: "customer-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			if shouldIngest(event, enabled, ownUsers) {
				t.Fatal("shouldIngest() accepted excluded event")
			}
		})
	}

	agentReply := base
	agentReply.Post.UserID = "bot-1"
	agentReply.Post.RootID = "root-1"
	agentReply.Post.Message = "reply"
	if !shouldIngest(agentReply, enabled, ownUsers) {
		t.Fatal("shouldIngest() rejected managed Agent reply")
	}

	endCommand := agentReply
	endCommand.Post.Message = " /end "
	if !shouldIngest(endCommand, enabled, ownUsers) {
		t.Fatal("shouldIngest() rejected managed Agent /end command in a thread")
	}
	normalIntegrationPost := base
	normalIntegrationPost.Post.UserID = "integration-1"
	normalIntegrationPost.Post.Props = map[string]any{"from_broadcast": false}
	if !shouldIngest(normalIntegrationPost, enabled, ownUsers) {
		t.Fatal("shouldIngest() rejected non-broadcast integration post")
	}
}
