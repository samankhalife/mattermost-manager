// Package queue implements the Go-owned durable MariaDB outbox.
package queue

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

// ErrLeaseLost prevents a stale worker from completing a job reclaimed by another worker.
var ErrLeaseLost = errors.New("job lease is no longer held")

// Job is the durable lease state passed to a handler for one processing attempt.
type Job struct {
	ID                                                  int64
	Type, IdempotencyKey, Status, LeaseToken, LastError string
	Payload                                             json.RawMessage
	Attempts, MaxAttempts                               int
	AvailableAt, LeasedUntil                            time.Time
}

// Store owns durable job leases and coarse distributed locks in PostgreSQL.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

// New constructs a store with a replaceable clock for deterministic lease tests.
func New(db *sql.DB) *Store     { return &Store{DB: db, Now: time.Now} }
func (s *Store) now() time.Time { return s.Now().UTC() }

// Executor permits enqueueing through either a database handle or an open transaction.
type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Enqueue is idempotent: an existing key, including a terminal job, is never re-run.
func (s *Store) Enqueue(ctx context.Context, typ, key string, payload any, maxAttempts int) error {
	return s.EnqueueWith(ctx, s.DB, typ, key, payload, maxAttempts)
}

// EnqueueWith writes the outbox record through caller-owned transaction boundaries.
func (s *Store) EnqueueWith(ctx context.Context, executor Executor, typ, key string, payload any, maxAttempts int) error {
	if typ == "" || key == "" {
		return errors.New("job type and idempotency key are required")
	}
	if executor == nil {
		return errors.New("job executor is required")
	}
	if maxAttempts < 1 {
		maxAttempts = 8
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	_, err = executor.ExecContext(ctx, `INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`, typ, key, body, maxAttempts, s.now())
	return err
}

// Claim atomically leases one ready or abandoned job. SKIP LOCKED lets workers claim independently.
func (s *Store) Claim(ctx context.Context, leaseFor time.Duration) (*Job, error) {
	if leaseFor <= 0 {
		leaseFor = 30 * time.Second
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	now, until := s.now(), s.now().Add(leaseFor)
	j := &Job{}
	err = s.DB.QueryRowContext(ctx, `WITH candidate AS (
		SELECT id FROM go_outbox_jobs
		WHERE ((status='pending' AND available_at <= $1) OR (status='leased' AND leased_until < $2))
		  AND attempts < max_attempts
		ORDER BY id
		FOR UPDATE SKIP LOCKED
		LIMIT 1
	), claimed AS (
		UPDATE go_outbox_jobs j
		SET status='leased', lease_token=$3, leased_until=$4, attempts=j.attempts+1, updated_at=$5
		FROM candidate
		WHERE j.id=candidate.id
		RETURNING j.id,j.job_type,j.idempotency_key,j.payload,j.status,j.attempts,j.max_attempts,j.available_at,j.leased_until,j.lease_token,COALESCE(j.last_error,'')
	)
	SELECT * FROM claimed`, now, now, token, until, now).Scan(&j.ID, &j.Type, &j.IdempotencyKey, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts, &j.AvailableAt, &j.LeasedUntil, &j.LeaseToken, &j.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim job: %w", err)
	}
	return j, nil
}

// Succeed finalizes a job only while the caller still owns its lease token.
func (s *Store) Succeed(ctx context.Context, j Job) error {
	r, err := s.DB.ExecContext(ctx, `UPDATE go_outbox_jobs SET status='succeeded',completed_at=$1,leased_until=NULL,lease_token=NULL,last_error=NULL WHERE id=$2 AND status='leased' AND lease_token=$3`, s.now(), j.ID, j.LeaseToken)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}

// Fail releases an owned lease for retry, or makes the job terminal after its attempt budget.
func (s *Store) Fail(ctx context.Context, j Job, cause error, backoff time.Duration) error {
	if backoff <= 0 {
		backoff = time.Second
	}
	status := "pending"
	completed := any(nil)
	available := s.now().Add(backoff)
	if j.Attempts >= j.MaxAttempts {
		status = "failed"
		completed = s.now()
		available = s.now()
	}
	r, err := s.DB.ExecContext(ctx, `UPDATE go_outbox_jobs SET status=$1,available_at=$2,completed_at=$3,leased_until=NULL,lease_token=NULL,last_error=$4 WHERE id=$5 AND status='leased' AND lease_token=$6`, status, available, completed, cause.Error(), j.ID, j.LeaseToken)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}

// AcquireLock takes a named cross-process lease only when no live owner remains.
func (s *Store) AcquireLock(ctx context.Context, name string, leaseFor time.Duration) (string, bool, error) {
	token, e := randomToken()
	if e != nil {
		return "", false, e
	}
	now := s.now()
	until := now.Add(leaseFor)
	var got string
	e = s.DB.QueryRowContext(ctx, `INSERT INTO go_job_locks AS l (lock_name,lease_token,leased_until)
		VALUES ($1,$2,$3)
		ON CONFLICT (lock_name) DO UPDATE
		SET lease_token=EXCLUDED.lease_token, leased_until=EXCLUDED.leased_until
		WHERE l.leased_until < $4
		RETURNING lease_token`, name, token, until, now).Scan(&got)
	if errors.Is(e, sql.ErrNoRows) {
		return "", false, nil
	}
	if e != nil {
		return "", false, e
	}
	return token, got == token, nil
}

// ReleaseLock uses the token so a stale owner cannot delete a successor's lease.
func (s *Store) ReleaseLock(ctx context.Context, name, token string) error {
	_, e := s.DB.ExecContext(ctx, `DELETE FROM go_job_locks WHERE lock_name=$1 AND lease_token=$2`, name, token)
	return e
}
func randomToken() (string, error) {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
