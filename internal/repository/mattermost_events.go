package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrLeaseLost means a worker tried to finish work after its lease was replaced or expired.
var ErrLeaseLost = errors.New("event lease is no longer held")

const (
	EventPending   = "pending"
	EventLeased    = "leased"
	EventSucceeded = "succeeded"
	EventFailed    = "failed"
)

// MattermostEvent is a durable inbox record. LeaseToken is intentionally not persisted in
// payloads; it is a fencing value which must accompany completion or failure.
type MattermostEvent struct {
	ID                                              int64
	IdempotencyKey, EventType, MattermostPostID     string
	MattermostChannelID                             string
	OccurredAt                                      *time.Time
	ReceivedAt, AvailableAt                         time.Time
	Status, LeaseOwner, LeaseToken, LastError       string
	LeasedAt, LeaseExpiresAt, SucceededAt, FailedAt *time.Time
	AttemptCount, MaxAttempts                       int
	RawEvent                                        json.RawMessage
	CreatedAt, UpdatedAt                            time.Time
}

// RealtimeOutboxEvent is a durable event published only after notifier state commits.
type RealtimeOutboxEvent struct {
	ID, NotifierMessageID                           int64
	IdempotencyKey, Topic, EventType                string
	Payload                                         json.RawMessage
	Status, LeaseOwner, LeaseToken, LastError       string
	AvailableAt                                     time.Time
	LeasedAt, LeaseExpiresAt, SucceededAt, FailedAt *time.Time
	AttemptCount, MaxAttempts                       int
	CreatedAt, UpdatedAt                            time.Time
}

type NewMattermostEvent struct {
	IdempotencyKey, EventType, MattermostPostID, MattermostChannelID string
	OccurredAt                                                       *time.Time
	RawEvent                                                         any
	MaxAttempts                                                      int
}

type NewRealtimeOutboxEvent struct {
	NotifierMessageID                int64
	IdempotencyKey, Topic, EventType string
	Payload                          any
	MaxAttempts                      int
}

type ClaimOptions struct {
	Owner    string
	LeaseFor time.Duration
	Limit    int
}

type RetryOptions struct {
	BaseDelay time.Duration
	MaxDelay  time.Duration
}

// MattermostEventRepository documents the inbox and realtime outbox operations.
type MattermostEventRepository interface {
	InsertMattermostEvent(context.Context, NewMattermostEvent) (MattermostEvent, bool, error)
	ClaimMattermostEvents(context.Context, ClaimOptions) ([]MattermostEvent, error)
	SucceedMattermostEvent(context.Context, MattermostEvent) error
	FailMattermostEvent(context.Context, MattermostEvent, error, RetryOptions) error
	InsertRealtimeOutboxEvent(context.Context, NewRealtimeOutboxEvent) (RealtimeOutboxEvent, bool, error)
	ClaimRealtimeOutboxEvents(context.Context, ClaimOptions) ([]RealtimeOutboxEvent, error)
	SucceedRealtimeOutboxEvent(context.Context, RealtimeOutboxEvent) error
	FailRealtimeOutboxEvent(context.Context, RealtimeOutboxEvent, error, RetryOptions) error
}

const mattermostEventColumns = `id,idempotency_key,event_type,COALESCE(mattermost_post_id,''),COALESCE(mattermost_channel_id,''),occurred_at,received_at,status,available_at,COALESCE(lease_owner,''),COALESCE(lease_token,''),leased_at,lease_expires_at,attempt_count,max_attempts,COALESCE(last_error,''),succeeded_at,failed_at,raw_event,created_at,updated_at`
const realtimeOutboxColumns = `id,notifier_message_id,idempotency_key,topic,event_type,payload,status,available_at,COALESCE(lease_owner,''),COALESCE(lease_token,''),leased_at,lease_expires_at,attempt_count,max_attempts,COALESCE(last_error,''),succeeded_at,failed_at,created_at,updated_at`

func (s *SQL) InsertMattermostEvent(ctx context.Context, event NewMattermostEvent) (MattermostEvent, bool, error) {
	return InsertMattermostEventTx(ctx, s.db, event)
}

// InsertMattermostEventTx is transaction-safe: pass the same *sql.Tx used to write notifier state.
func InsertMattermostEventTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, event NewMattermostEvent) (MattermostEvent, bool, error) {
	var result MattermostEvent
	if event.IdempotencyKey == "" || event.EventType == "" {
		return result, false, errors.New("event idempotency key and type are required")
	}
	body, err := json.Marshal(event.RawEvent)
	if err != nil {
		return result, false, fmt.Errorf("marshal mattermost event: %w", err)
	}
	if event.MaxAttempts < 1 {
		event.MaxAttempts = 8
	}
	err = scanMattermostEvent(q.QueryRowContext(ctx, `INSERT INTO mattermost_events (idempotency_key,event_type,mattermost_post_id,mattermost_channel_id,occurred_at,raw_event,max_attempts) VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7) ON CONFLICT (idempotency_key) DO NOTHING RETURNING `+mattermostEventColumns, event.IdempotencyKey, event.EventType, event.MattermostPostID, event.MattermostChannelID, event.OccurredAt, body, event.MaxAttempts), &result)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	return result, err == nil, err
}

func (s *SQL) InsertRealtimeOutboxEvent(ctx context.Context, event NewRealtimeOutboxEvent) (RealtimeOutboxEvent, bool, error) {
	return InsertRealtimeOutboxEventTx(ctx, s.db, event)
}

// InsertRealtimeOutboxEventTx atomically deduplicates by idempotency key within its transaction.
func InsertRealtimeOutboxEventTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, event NewRealtimeOutboxEvent) (RealtimeOutboxEvent, bool, error) {
	var result RealtimeOutboxEvent
	if event.NotifierMessageID < 1 || event.IdempotencyKey == "" || event.Topic == "" || event.EventType == "" {
		return result, false, errors.New("outbox notifier message id, idempotency key, topic, and type are required")
	}
	body, err := json.Marshal(event.Payload)
	if err != nil {
		return result, false, fmt.Errorf("marshal realtime outbox payload: %w", err)
	}
	if event.MaxAttempts < 1 {
		event.MaxAttempts = 8
	}
	err = scanRealtimeOutboxEvent(q.QueryRowContext(ctx, `INSERT INTO notifier_realtime_events (notifier_message_id,idempotency_key,topic,event_type,payload,max_attempts) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (idempotency_key) DO NOTHING RETURNING `+realtimeOutboxColumns, event.NotifierMessageID, event.IdempotencyKey, event.Topic, event.EventType, body, event.MaxAttempts), &result)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	return result, err == nil, err
}

func (s *SQL) ClaimMattermostEvents(ctx context.Context, options ClaimOptions) ([]MattermostEvent, error) {
	owner, token, leaseFor, limit, err := claimValues(options)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, claimMattermostEventsSQL, limit, owner, token, leaseFor.String())
	if err != nil {
		return nil, fmt.Errorf("claim mattermost events: %w", err)
	}
	defer rows.Close()
	var events []MattermostEvent
	for rows.Next() {
		var event MattermostEvent
		if err := scanMattermostEvent(rows, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *SQL) ClaimRealtimeOutboxEvents(ctx context.Context, options ClaimOptions) ([]RealtimeOutboxEvent, error) {
	owner, token, leaseFor, limit, err := claimValues(options)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, claimRealtimeOutboxSQL, limit, owner, token, leaseFor.String())
	if err != nil {
		return nil, fmt.Errorf("claim realtime outbox events: %w", err)
	}
	defer rows.Close()
	var events []RealtimeOutboxEvent
	for rows.Next() {
		var event RealtimeOutboxEvent
		if err := scanRealtimeOutboxEvent(rows, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// SucceedMattermostEvent fences completion on both owner and unique lease token.
func (s *SQL) SucceedMattermostEvent(ctx context.Context, event MattermostEvent) error {
	return succeedMattermostEvent(ctx, s.db, event)
}
func SucceedMattermostEventTx(ctx context.Context, tx *sql.Tx, event MattermostEvent) error {
	return succeedMattermostEvent(ctx, tx, event)
}
func succeedMattermostEvent(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, event MattermostEvent) error {
	return fencedExec(ctx, q, `UPDATE mattermost_events SET status='succeeded',lease_owner=NULL,lease_token=NULL,leased_at=NULL,lease_expires_at=NULL,last_error=NULL,succeeded_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='leased' AND lease_owner=$2 AND lease_token=$3 AND lease_expires_at>CURRENT_TIMESTAMP`, event.ID, event.LeaseOwner, event.LeaseToken)
}
func (s *SQL) SucceedRealtimeOutboxEvent(ctx context.Context, event RealtimeOutboxEvent) error {
	return succeedRealtimeOutboxEvent(ctx, s.db, event)
}
func SucceedRealtimeOutboxEventTx(ctx context.Context, tx *sql.Tx, event RealtimeOutboxEvent) error {
	return succeedRealtimeOutboxEvent(ctx, tx, event)
}
func succeedRealtimeOutboxEvent(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, event RealtimeOutboxEvent) error {
	return fencedExec(ctx, q, `UPDATE notifier_realtime_events SET status='succeeded',lease_owner=NULL,lease_token=NULL,leased_at=NULL,lease_expires_at=NULL,last_error=NULL,succeeded_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='leased' AND lease_owner=$2 AND lease_token=$3 AND lease_expires_at>CURRENT_TIMESTAMP`, event.ID, event.LeaseOwner, event.LeaseToken)
}

func (s *SQL) FailMattermostEvent(ctx context.Context, event MattermostEvent, cause error, retry RetryOptions) error {
	return failMattermostEvent(ctx, s.db, event, cause, retry)
}
func FailMattermostEventTx(ctx context.Context, tx *sql.Tx, event MattermostEvent, cause error, retry RetryOptions) error {
	return failMattermostEvent(ctx, tx, event, cause, retry)
}
func failMattermostEvent(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, event MattermostEvent, cause error, retry RetryOptions) error {
	return failLeased(ctx, q, "mattermost_events", event.ID, event.LeaseOwner, event.LeaseToken, event.AttemptCount, event.MaxAttempts, cause, retry)
}
func (s *SQL) FailRealtimeOutboxEvent(ctx context.Context, event RealtimeOutboxEvent, cause error, retry RetryOptions) error {
	return failRealtimeOutboxEvent(ctx, s.db, event, cause, retry)
}
func FailRealtimeOutboxEventTx(ctx context.Context, tx *sql.Tx, event RealtimeOutboxEvent, cause error, retry RetryOptions) error {
	return failRealtimeOutboxEvent(ctx, tx, event, cause, retry)
}
func failRealtimeOutboxEvent(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, event RealtimeOutboxEvent, cause error, retry RetryOptions) error {
	return failLeased(ctx, q, "notifier_realtime_events", event.ID, event.LeaseOwner, event.LeaseToken, event.AttemptCount, event.MaxAttempts, cause, retry)
}

// RetryDelay uses 1x, 2x, 4x... backoff and saturates at maxDelay without duration overflow.
func RetryDelay(attempt int, baseDelay, maxDelay time.Duration) time.Duration {
	if baseDelay <= 0 {
		baseDelay = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = time.Minute
	}
	if baseDelay >= maxDelay {
		return maxDelay
	}
	for attempt > 1 && baseDelay < maxDelay {
		if baseDelay > maxDelay/2 {
			return maxDelay
		}
		baseDelay *= 2
		attempt--
	}
	return baseDelay
}

func failLeased(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, table string, id int64, owner, token string, attempts, maxAttempts int, cause error, retry RetryOptions) error {
	if cause == nil {
		cause = errors.New("event processing failed")
	}
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	status, available, failedAt := EventPending, time.Now().UTC().Add(RetryDelay(attempts, retry.BaseDelay, retry.MaxDelay)), any(nil)
	if attempts >= maxAttempts {
		status, available, failedAt = EventFailed, time.Now().UTC(), "CURRENT_TIMESTAMP"
	}
	query := fmt.Sprintf(`UPDATE %s SET status=$1,available_at=$2,lease_owner=NULL,lease_token=NULL,leased_at=NULL,lease_expires_at=NULL,last_error=$3,failed_at=CASE WHEN $4 THEN CURRENT_TIMESTAMP ELSE NULL END,updated_at=CURRENT_TIMESTAMP WHERE id=$5 AND status='leased' AND lease_owner=$6 AND lease_token=$7 AND lease_expires_at>CURRENT_TIMESTAMP`, table)
	_ = failedAt
	return fencedExec(ctx, q, query, status, available, cause.Error(), status == EventFailed, id, owner, token)
}

func fencedExec(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, query string, args ...any) error {
	result, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}

func claimValues(options ClaimOptions) (string, string, time.Duration, int, error) {
	if options.Owner == "" {
		return "", "", 0, 0, errors.New("lease owner is required")
	}
	if options.LeaseFor <= 0 {
		options.LeaseFor = 30 * time.Second
	}
	if options.Limit <= 0 {
		options.Limit = 1
	}
	if options.Limit > 100 {
		options.Limit = 100
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", "", 0, 0, err
	}
	return options.Owner, hex.EncodeToString(b), options.LeaseFor, options.Limit, nil
}

func scanMattermostEvent(row interface{ Scan(...any) error }, event *MattermostEvent) error {
	return row.Scan(&event.ID, &event.IdempotencyKey, &event.EventType, &event.MattermostPostID, &event.MattermostChannelID, &event.OccurredAt, &event.ReceivedAt, &event.Status, &event.AvailableAt, &event.LeaseOwner, &event.LeaseToken, &event.LeasedAt, &event.LeaseExpiresAt, &event.AttemptCount, &event.MaxAttempts, &event.LastError, &event.SucceededAt, &event.FailedAt, &event.RawEvent, &event.CreatedAt, &event.UpdatedAt)
}
func scanRealtimeOutboxEvent(row interface{ Scan(...any) error }, event *RealtimeOutboxEvent) error {
	return row.Scan(&event.ID, &event.NotifierMessageID, &event.IdempotencyKey, &event.Topic, &event.EventType, &event.Payload, &event.Status, &event.AvailableAt, &event.LeaseOwner, &event.LeaseToken, &event.LeasedAt, &event.LeaseExpiresAt, &event.AttemptCount, &event.MaxAttempts, &event.LastError, &event.SucceededAt, &event.FailedAt, &event.CreatedAt, &event.UpdatedAt)
}

const claimMattermostEventsSQL = `WITH expired AS (UPDATE mattermost_events SET status='failed',lease_owner=NULL,lease_token=NULL,leased_at=NULL,lease_expires_at=NULL,failed_at=CURRENT_TIMESTAMP,last_error=COALESCE(last_error,'lease expired after maximum attempts'),updated_at=CURRENT_TIMESTAMP WHERE status='leased' AND lease_expires_at<=CURRENT_TIMESTAMP AND attempt_count>=max_attempts), candidates AS (SELECT id FROM mattermost_events WHERE ((status='pending' AND available_at<=CURRENT_TIMESTAMP) OR (status='leased' AND lease_expires_at<=CURRENT_TIMESTAMP)) AND attempt_count<max_attempts ORDER BY available_at,received_at,id FOR UPDATE SKIP LOCKED LIMIT $1), claimed AS (UPDATE mattermost_events e SET status='leased',lease_owner=$2,lease_token=$3,leased_at=CURRENT_TIMESTAMP,lease_expires_at=CURRENT_TIMESTAMP+$4::interval,attempt_count=e.attempt_count+1,updated_at=CURRENT_TIMESTAMP FROM candidates c WHERE e.id=c.id RETURNING e.*) SELECT ` + mattermostEventColumns + ` FROM claimed ORDER BY id`
const claimRealtimeOutboxSQL = `WITH expired AS (UPDATE notifier_realtime_events SET status='failed',lease_owner=NULL,lease_token=NULL,leased_at=NULL,lease_expires_at=NULL,failed_at=CURRENT_TIMESTAMP,last_error=COALESCE(last_error,'lease expired after maximum attempts'),updated_at=CURRENT_TIMESTAMP WHERE status='leased' AND lease_expires_at<=CURRENT_TIMESTAMP AND attempt_count>=max_attempts), candidates AS (SELECT id FROM notifier_realtime_events WHERE ((status='pending' AND available_at<=CURRENT_TIMESTAMP) OR (status='leased' AND lease_expires_at<=CURRENT_TIMESTAMP)) AND attempt_count<max_attempts ORDER BY available_at,created_at,id FOR UPDATE SKIP LOCKED LIMIT $1), claimed AS (UPDATE notifier_realtime_events e SET status='leased',lease_owner=$2,lease_token=$3,leased_at=CURRENT_TIMESTAMP,lease_expires_at=CURRENT_TIMESTAMP+$4::interval,attempt_count=e.attempt_count+1,updated_at=CURRENT_TIMESTAMP FROM candidates c WHERE e.id=c.id RETURNING e.*) SELECT ` + realtimeOutboxColumns + ` FROM claimed ORDER BY id`
