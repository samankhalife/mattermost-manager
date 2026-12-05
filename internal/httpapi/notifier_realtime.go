package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type notifierRealtimeExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// enqueueNotifierUpdate publishes state changes through the same durable outbox as ingested messages.
func enqueueNotifierUpdate(ctx context.Context, q notifierRealtimeExecer, notificationID int64, eventType, action string) error {
	payload, err := json.Marshal(map[string]any{
		"notification_id": notificationID,
		"action":          action,
	})
	if err != nil {
		return err
	}
	key := fmt.Sprintf("notification:%d:%s:%d", notificationID, action, time.Now().UnixNano())
	_, err = q.ExecContext(ctx, `INSERT INTO notifier_realtime_events(notifier_message_id,idempotency_key,topic,event_type,payload)
SELECT m.id,$2,'notifier',$3,$4::jsonb
FROM channel_notifications n
JOIN notifier_messages m ON m.mattermost_post_id=n.mattermost_post_id OR m.root_post_id=n.mattermost_post_id
WHERE n.id=$1
ORDER BY m.create_at_ms DESC,m.id DESC
LIMIT 1`, notificationID, key, eventType, payload)
	return err
}
