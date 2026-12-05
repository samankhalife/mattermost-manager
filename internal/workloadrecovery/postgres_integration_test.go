package workloadrecovery

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
)

func recoveryTestDB(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("WORKLOAD_RECOVERY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WORKLOAD_RECOVERY_TEST_DATABASE_URL is not set")
	}
	schema := temporarySchema(t)
	admin, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE`)
		_ = admin.Close()
	})
	scopedURL, err := withSearchPath(url, schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("pgx", scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err = migrations.RunMode(ctx, db, migrations.Fresh); err != nil {
		t.Fatal(err)
	}
	return db
}

func temporarySchema(t *testing.T) string {
	t.Helper()
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		t.Fatal(err)
	}
	return "workload_recovery_test_" + hex.EncodeToString(bytes)
}

func withSearchPath(rawURL, schema string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func TestPostgresRecoveryLifecycle(t *testing.T) {
	db := recoveryTestDB(t)
	ctx := context.Background()
	var actor int64
	if err := db.QueryRowContext(ctx, `INSERT INTO agents(name,email,password,is_super_admin,status) VALUES('Admin','admin@test','x',TRUE,'active') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	var worker, processor, activeLease, expiredLease, succeeded int64
	mustID := func(query string, args ...any) int64 {
		var id int64
		if err := db.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	worker = mustID(`INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,status,attempts,max_attempts,completed_at,last_error) VALUES('analytics_refresh_facts','wr-worker','{}','failed',8,8,CURRENT_TIMESTAMP,'timeout token=secret') RETURNING id`)
	processor = mustID(`INSERT INTO mattermost_events(idempotency_key,event_type,status,attempt_count,max_attempts,failed_at,last_error,raw_event) VALUES('wr-event','posted','failed',8,8,CURRENT_TIMESTAMP,'bad', '{}') RETURNING id`)
	activeLease = mustID(`INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,status,attempts,max_attempts,leased_until,lease_token) VALUES('analytics_refresh_facts','wr-active','{}','leased',1,8,CURRENT_TIMESTAMP+INTERVAL '1 minute','active') RETURNING id`)
	expiredLease = mustID(`INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,status,attempts,max_attempts,leased_until,lease_token) VALUES('analytics_refresh_facts','wr-expired','{}','leased',1,8,CURRENT_TIMESTAMP-INTERVAL '1 minute','expired') RETURNING id`)
	succeeded = mustID(`INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,status,attempts,max_attempts,completed_at) VALUES('analytics_refresh_facts','wr-done','{}','succeeded',1,8,CURRENT_TIMESTAMP) RETURNING id`)
	s, _ := New(db)
	list, err := s.List(ctx, ListInput{Source: WorkerJob, Status: "failed", Page: 1, PerPage: 25})
	if err != nil || len(list.Data) != 1 || list.Data[0].ID != worker {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if _, err = s.Apply(ctx, actor, WorkerJob, worker, ActionInput{Action: Retry, Reason: "dependency restored", RequestID: "pg-worker"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(ctx, actor, ProcessorEvent, processor, ActionInput{Action: Retry, Reason: "dependency restored", RequestID: "pg-processor"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(ctx, actor, WorkerJob, activeLease, ActionInput{Action: RecoverLease, Reason: "recover", RequestID: "pg-active"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("active lease err=%v", err)
	}
	if _, err = s.Apply(ctx, actor, WorkerJob, expiredLease, ActionInput{Action: RecoverLease, Reason: "recover", RequestID: "pg-expired"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(ctx, actor, WorkerJob, succeeded, ActionInput{Action: Retry, Reason: "retry", RequestID: "pg-done"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("succeeded err=%v", err)
	}
	if _, err = s.Apply(ctx, actor, WorkerJob, worker, ActionInput{Action: Discard, Reason: "obsolete", RequestID: "pg-discard"}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = db.QueryRowContext(ctx, `SELECT status FROM go_outbox_jobs WHERE id=$1`, worker).Scan(&status); err != nil || status != "discarded" {
		t.Fatalf("status=%s err=%v", status, err)
	}
	var claimed int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM go_outbox_jobs WHERE id=$1 AND ((status='pending' AND available_at<=CURRENT_TIMESTAMP) OR (status='leased' AND leased_until<CURRENT_TIMESTAMP)) AND attempts<max_attempts`, worker).Scan(&claimed); err != nil || claimed != 0 {
		t.Fatalf("discarded claimable=%d err=%v", claimed, err)
	}
	var audits int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workload_recovery_audit WHERE actor_agent_id=$1`, actor).Scan(&audits); err != nil || audits < 6 {
		t.Fatalf("audits=%d err=%v", audits, err)
	}
}

func TestPostgresConcurrentRetryOnlyOnce(t *testing.T) {
	db := recoveryTestDB(t)
	ctx := context.Background()
	var actor, id int64
	_ = db.QueryRowContext(ctx, `INSERT INTO agents(name,email,password,is_super_admin,status) VALUES('Admin','admin@test','x',TRUE,'active') RETURNING id`).Scan(&actor)
	_ = db.QueryRowContext(ctx, `INSERT INTO go_outbox_jobs(job_type,idempotency_key,payload,status,attempts,max_attempts,completed_at,last_error) VALUES('analytics_refresh_facts','concurrent','{}','failed',8,8,CURRENT_TIMESTAMP,'timeout') RETURNING id`).Scan(&id)
	s, _ := New(db)
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(n int) {
			_, err := s.Apply(ctx, actor, WorkerJob, id, ActionInput{Action: Retry, Reason: "retry", RequestID: time.Now().String()})
			results <- err
		}(i)
	}
	var success int
	for i := 0; i < 2; i++ {
		if <-results == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("successful retries=%d", success)
	}
}
