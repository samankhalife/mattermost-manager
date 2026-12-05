package analytics

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const DefaultOperationsTimezone = "Asia/Tehran"

// CaptureOperationsSnapshot persists one finalized end-of-day notifier snapshot.
func (s *Service) CaptureOperationsSnapshot(ctx context.Context, date time.Time, timezone string) error {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return fmt.Errorf("invalid operations snapshot timezone: %w", err)
	}
	localDate := date.In(location)
	snapshotDate := time.Date(localDate.Year(), localDate.Month(), localDate.Day(), 0, 0, 0, 0, location)
	dayStart := snapshotDate.UTC()
	dayEnd := snapshotDate.AddDate(0, 0, 1).UTC()
	if s.now().Before(dayEnd) {
		return errors.New("operations snapshot date is not complete")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	lockKey := snapshotDate.Unix() / 86400
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('analytics_operations_daily_snapshots'),$1)`, lockKey); err != nil {
		return fmt.Errorf("lock operations daily snapshot: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO analytics_operations_daily_snapshots(
 snapshot_date,timezone,conversations_created,conversations_resolved,
 conversations_active,conversations_waiting,conversations_incident,open_backlog,
 captured_at,is_provisional,updated_at)
SELECT $1::date,$2,
 (SELECT COUNT(*) FROM analytics_conversation_facts WHERE opened_at >= $3 AND opened_at < $4),
 (SELECT COUNT(DISTINCT l.channel_notification_id) FROM acknowledgment_logs l JOIN channel_notifications n ON n.id=l.channel_notification_id WHERE l.action='archived' AND l.created_at >= $3 AND l.created_at < $4 AND n.merged_into_notification_id IS NULL),
 COUNT(*) FILTER(WHERE n.is_incident=FALSE AND n.workflow_status='active'),
 COUNT(*) FILTER(WHERE n.is_incident=FALSE AND n.workflow_status='waiting'),
 COUNT(*) FILTER(WHERE n.is_incident=TRUE),
 COUNT(*),$4,FALSE,CURRENT_TIMESTAMP
FROM channel_notifications n WHERE n.is_archived=FALSE AND n.closed_at IS NULL
ON CONFLICT(snapshot_date,timezone) DO UPDATE SET
 conversations_created=EXCLUDED.conversations_created,
 conversations_resolved=EXCLUDED.conversations_resolved,
 conversations_active=EXCLUDED.conversations_active,
 conversations_waiting=EXCLUDED.conversations_waiting,
 conversations_incident=EXCLUDED.conversations_incident,
 open_backlog=EXCLUDED.open_backlog,
 captured_at=EXCLUDED.captured_at,is_provisional=FALSE,updated_at=CURRENT_TIMESTAMP`, snapshotDate.Format("2006-01-02"), timezone, dayStart, dayEnd)
	if err != nil {
		return fmt.Errorf("capture operations daily snapshot: %w", err)
	}
	return tx.Commit()
}
