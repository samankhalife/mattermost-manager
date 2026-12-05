// Package schemavalidate checks the read-only database contract used by both applications.
package schemavalidate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/samankhalife/mattermost-manager/internal/migrations"
)

// Requirement describes a required legacy relation and its exact database properties.
type Requirement struct {
	Table, Column, Index, DataType string
	Nullable                       *bool
}

// Result contains every check, including failures, so reports are actionable.
type Result struct {
	Passed bool    `json:"passed"`
	Checks []Check `json:"checks"`
}

// Check is one schema or migration assertion.
type Check struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

func nullable(v bool) *bool { return &v }

// DefaultRequirements is the minimum legacy contract used by Go handlers.
var DefaultRequirements = []Requirement{
	{Table: "agents"}, {Table: "mattermost_teams"}, {Table: "mattermost_channels"}, {Table: "mattermost_configs"}, {Table: "tags"}, {Table: "agent_tag"}, {Table: "mattermost_team_tag"}, {Table: "broadcasts"}, {Table: "channel_notifications"},
	{Table: "agents", Column: "id", DataType: "bigint", Nullable: nullable(false)}, {Table: "agents", Column: "email", DataType: "varchar", Nullable: nullable(false)}, {Table: "agents", Column: "status", DataType: "varchar", Nullable: nullable(false)},
	{Table: "mattermost_teams", Column: "id", DataType: "bigint", Nullable: nullable(false)}, {Table: "mattermost_teams", Column: "mattermost_team_id", DataType: "varchar"},
	{Table: "channel_notifications", Column: "id", DataType: "bigint", Nullable: nullable(false)}, {Table: "channel_notifications", Column: "mattermost_post_id", DataType: "varchar"},
	{Table: "channel_notifications", Index: "idx_notifications_archived_acknowledged"}, {Table: "channel_notifications", Index: "idx_notifications_archived_posted"}, {Table: "channel_notifications", Index: "idx_notifications_channel_posted"}, {Table: "channel_notifications", Index: "idx_notifications_team_posted"},
	{Table: "broadcasts", Column: "id", DataType: "bigint", Nullable: nullable(false)}, {Table: "broadcasts", Column: "status", DataType: "varchar", Nullable: nullable(false)},
	{Table: "permissions", Column: "domain", DataType: "character varying", Nullable: nullable(false)},
	{Table: "permissions", Column: "resource", DataType: "character varying", Nullable: nullable(false)},
	{Table: "permissions", Column: "action", DataType: "character varying", Nullable: nullable(false)},
	{Table: "permissions", Column: "is_system", DataType: "boolean", Nullable: nullable(false)},
	{Table: "permissions", Column: "is_sensitive", DataType: "boolean", Nullable: nullable(false)},
	{Table: "permissions", Column: "assignable", DataType: "boolean", Nullable: nullable(false)},
	{Table: "permissions", Index: "permissions_resource_action_uq"},
	{Table: "tags", Column: "is_system", DataType: "boolean", Nullable: nullable(false)},
	{Table: "tags", Column: "is_mutable", DataType: "boolean", Nullable: nullable(false)},
	{Table: "permission_implications"},
	{Table: "permission_implications", Index: "permission_implications_implied_idx"},
}

// Validate performs information_schema reads and never mutates the database.
func Validate(ctx context.Context, db *sql.DB, reqs []Requirement) (Result, error) {
	if db == nil {
		return Result{}, fmt.Errorf("database is nil")
	}
	if len(reqs) == 0 {
		reqs = DefaultRequirements
	}
	r := Result{Passed: true}
	for _, q := range reqs {
		kind, name, query, args := "table", q.Table, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1`, []any{q.Table}
		if q.Column != "" {
			kind, name = "column", q.Table+"."+q.Column
			query = `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=$1 AND column_name=$2 AND ($3::text='' OR data_type=$4::text) AND ($5::integer IS NULL OR is_nullable=$6::text)`
			n := any(nil)
			want := ""
			if q.Nullable != nil {
				n = 1
				if *q.Nullable {
					want = "YES"
				} else {
					want = "NO"
				}
			}
			args = []any{q.Table, q.Column, q.DataType, q.DataType, n, want}
		}
		if q.Index != "" {
			kind, name = "index", q.Table+"."+q.Index
			query = `SELECT COUNT(*) FROM pg_catalog.pg_indexes WHERE schemaname=current_schema() AND tablename=$1 AND indexname=$2`
			args = []any{q.Table, q.Index}
		}
		var n int
		err := db.QueryRowContext(ctx, query, args...).Scan(&n)
		add(&r, Check{Kind: kind, Name: name, OK: err == nil && n > 0, Detail: detail(err, n)})
	}
	// Laravel's migration table is optional for fresh Go-managed databases.
	var schemaCols int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='go_schema_migrations' AND column_name IN ('version','checksum','applied_at')`).Scan(&schemaCols)
	add(&r, Check{Kind: "go_migration_ledger", Name: "go_schema_migrations", OK: err == nil && schemaCols == 3, Detail: detail(err, schemaCols)})
	names, err := migrations.Names()
	if err != nil {
		return r, err
	}
	for _, name := range names {
		want, e := migrations.Checksum(name)
		if e != nil {
			return r, e
		}
		var got string
		err = db.QueryRowContext(ctx, `SELECT checksum FROM go_schema_migrations WHERE version=$1`, name).Scan(&got)
		add(&r, Check{Kind: "migration_checksum", Name: name, OK: err == nil && strings.EqualFold(got, want), Detail: checksumDetail(err, got, want)})
	}
	return r, nil
}
func add(r *Result, c Check) { r.Checks = append(r.Checks, c); r.Passed = r.Passed && c.OK }
func detail(err error, n int) string {
	if err != nil {
		return err.Error()
	}
	if n == 0 {
		return "not found"
	}
	return ""
}
func checksumDetail(err error, got, want string) string {
	if err != nil {
		return err.Error()
	}
	if !strings.EqualFold(got, want) {
		return "stored checksum does not match embedded migration; expected sha256=" + want
	}
	return "sha256=" + want
}
