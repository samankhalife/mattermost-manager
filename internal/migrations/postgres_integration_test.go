package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestChannelRemoteCreationMigrationCollapsesDuplicates(t *testing.T) {
	dsn := os.Getenv("CHANNEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CHANNEL_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("channel_migration_%d", time.Now().UnixNano())
	if !regexp.MustCompile(`^[a-z0-9_]+$`).MatchString(schema) {
		t.Fatal("unsafe schema")
	}
	ctx := context.Background()
	if _, err = db.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE`) })
	if _, err = db.ExecContext(ctx, `SET search_path TO `+schema); err != nil {
		t.Fatal(err)
	}
	ddl := `CREATE TABLE agents(id BIGINT PRIMARY KEY); CREATE TABLE mattermost_teams(id BIGINT PRIMARY KEY); CREATE TABLE mattermost_channels(id BIGINT PRIMARY KEY,name TEXT NOT NULL,display_name TEXT NOT NULL,mattermost_channel_id TEXT NOT NULL UNIQUE,mattermost_team_id BIGINT NOT NULL,agent_id BIGINT,purpose TEXT,header TEXT,type TEXT NOT NULL DEFAULT 'O',is_active BOOLEAN NOT NULL DEFAULT TRUE,members JSONB,sync_status TEXT NOT NULL DEFAULT 'active',last_seen_at TIMESTAMPTZ,created_at TIMESTAMPTZ,updated_at TIMESTAMPTZ); CREATE TABLE go_broadcast_deliveries(id BIGINT PRIMARY KEY,broadcast_id BIGINT,channel_id BIGINT);`
	if _, err = db.ExecContext(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO mattermost_teams(id) VALUES(1); INSERT INTO mattermost_channels(id,name,display_name,mattermost_channel_id,mattermost_team_id,purpose,is_active,sync_status,updated_at) VALUES (10,'devops','Draft','temp-1',1,'draft note',TRUE,'active',NOW()-INTERVAL '1 hour'),(11,'devops','DevOps','remote-1',1,NULL,TRUE,'active',NOW()); INSERT INTO go_broadcast_deliveries(id,broadcast_id,channel_id) VALUES(1,5,10)`); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("sql/0013_channel_remote_creation.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = execStatements(ctx, tx, string(body)); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// A previously failed deployment may retry this migration after rollback.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = execStatements(ctx, tx, string(body)); err != nil {
		_ = tx.Rollback()
		t.Fatalf("migration is not retry-safe: %v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var count int
	var remote, note string
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*),MAX(mattermost_channel_id),MAX(COALESCE(internal_note,'')) FROM mattermost_channels WHERE mattermost_team_id=1 AND name='devops'`).Scan(&count, &remote, &note); err != nil {
		t.Fatal(err)
	}
	if count != 1 || remote != "remote-1" || note != "draft note" {
		t.Fatalf("count=%d remote=%s note=%s", count, remote, note)
	}
}
