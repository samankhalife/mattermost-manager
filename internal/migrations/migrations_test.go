package migrations

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestNamesReturnsMigrationsInOrder(t *testing.T) {
	names, err := Names()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != initialSchema.Version {
		t.Fatalf("Names() = %v", names)
	}
}

func TestChecksumAliases(t *testing.T) {
	want, err := Checksum(initialSchema.Version)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{initialSchema.Path, "0000_baseline_v1.sql"} {
		got, err := Checksum(name)
		if err != nil {
			t.Fatalf("Checksum(%q): %v", name, err)
		}
		if got != want {
			t.Fatalf("Checksum(%q) = %q, want %q", name, got, want)
		}
	}
	if _, err := Checksum("sql/0001_removed.sql"); err == nil {
		t.Fatal("Checksum accepted an unknown migration")
	}
}

func TestInitialSchemaContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS mattermost_realtime_ingestion_settings",
		"CREATE TABLE IF NOT EXISTS mattermost_realtime_included_channels",
		"CREATE TABLE IF NOT EXISTS mattermost_events",
		"CREATE TABLE IF NOT EXISTS notifier_messages",
		"CREATE TABLE IF NOT EXISTS notifier_realtime_events",
		"lease_token TEXT",
		"sender_username TEXT",
		"first_assigned_to_agent_id",
		"sync_status TEXT NOT NULL DEFAULT 'active'",
		"members_count INTEGER NOT NULL DEFAULT 0",
		"panel_email TEXT",
		"account_id TEXT",
		"catalog.users.view",
		"catalog.users.manage",
		"target_mode TEXT NOT NULL DEFAULT 'legacy'",
		"target_snapshot JSONB",
		"channel_id BIGINT REFERENCES mattermost_channels(id) ON DELETE SET NULL",
		"go_broadcast_delivery_channel_target_unique",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("initial schema does not contain %q", fragment)
		}
	}
}

func TestRunModeRejectsAdoptAfterSquash(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	err = RunMode(context.Background(), db, Adopt)
	if err == nil || !strings.Contains(err.Error(), "adopt migration mode is unsupported") {
		t.Fatalf("RunMode adopt error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectMigrationLock(mock sqlmock.Sqlmock) {
	mock.ExpectExec(regexp.QuoteMeta(`SELECT pg_advisory_lock($1)`)).
		WithArgs(migrationAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectMigrationUnlock(mock sqlmock.Sqlmock) {
	mock.ExpectExec(regexp.QuoteMeta(`SELECT pg_advisory_unlock($1)`)).
		WithArgs(migrationAdvisoryLockID).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestRunRejectsNonEmptyUntrackedDatabase(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	expectMigrationLock(mock)
	mock.ExpectExec(regexp.QuoteMeta(`CREATE TABLE IF NOT EXISTS go_schema_migrations (version VARCHAR(255) NOT NULL PRIMARY KEY, checksum CHAR(64) NOT NULL DEFAULT '', applied_at TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP)`)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(`ALTER TABLE go_schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64) NOT NULL DEFAULT ''`)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM go_schema_migrations WHERE version=$1)`)).WithArgs(initialSchema.Version).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name NOT IN ('go_schema_migrations')`)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM go_schema_migrations`)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	expectMigrationUnlock(mock)

	err = Run(context.Background(), db)
	if err == nil || !strings.Contains(err.Error(), "legacy migration ledger is empty") {
		t.Fatalf("Run error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunValidatesAppliedChecksum(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	expectMigrationLock(mock)
	mock.ExpectExec(regexp.QuoteMeta(`CREATE TABLE IF NOT EXISTS go_schema_migrations (version VARCHAR(255) NOT NULL PRIMARY KEY, checksum CHAR(64) NOT NULL DEFAULT '', applied_at TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP)`)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(`ALTER TABLE go_schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64) NOT NULL DEFAULT ''`)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM go_schema_migrations WHERE version=$1)`)).WithArgs(initialSchema.Version).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT checksum FROM go_schema_migrations WHERE version=$1`)).WithArgs(initialSchema.Version).WillReturnRows(sqlmock.NewRows([]string{"checksum"}).AddRow("wrong"))
	expectMigrationUnlock(mock)

	err = Run(context.Background(), db)
	if err == nil || !strings.Contains(err.Error(), "migration checksum mismatch") {
		t.Fatalf("Run error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunReleasesMigrationLockWhenLedgerFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	expectMigrationLock(mock)
	mock.ExpectExec(regexp.QuoteMeta(`CREATE TABLE IF NOT EXISTS go_schema_migrations (version VARCHAR(255) NOT NULL PRIMARY KEY, checksum CHAR(64) NOT NULL DEFAULT '', applied_at TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP)`)).
		WillReturnError(errors.New("ledger unavailable"))
	expectMigrationUnlock(mock)

	err = Run(context.Background(), db)
	if err == nil || !strings.Contains(err.Error(), "create migration ledger") {
		t.Fatalf("Run error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPermissionResourceModelMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"ADD COLUMN IF NOT EXISTS domain",
		"CREATE TABLE IF NOT EXISTS permission_implications",
		"dashboard.view",
		"surveys.templates.view",
		"surveys.responses.export",
		"broadcasts.incidents.view",
		"broadcasts.incidents.publish",
		"settings.incident-sources.view",
		"settings.incident-sources.manage",
		"settings.incident-sources.sync",
		"analytics.settings.manage",
		"assignable=FALSE",
		"permissions_resource_action_uq",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("permission resource migration does not contain %q", fragment)
		}
	}
}

func TestPermissionDescriptionMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, slug := range []string{
		"catalog.users.view",
		"operations.notifier.manage",
		"broadcasts.incidents.publish",
		"surveys.responses.user-data.view",
		"settings.integrations.credentials.rotate",
		"settings.system-health.recovery.payload",
	} {
		if !strings.Contains(text, "('"+slug+"'") {
			t.Errorf("permission description migration does not cover %s", slug)
		}
	}
}

func TestBuiltinRolePermissionMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"('Admin','settings.system-health.recovery.payload')",
		"('Team Lead','surveys.responses.export')",
		"('Team Lead','analytics.user-data.view')",
		"('Tier 2','broadcasts.incidents.publish')",
		"('Development','catalog.channels.manage')",
		"DELETE FROM permission_tag",
		"p.assignable=TRUE",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("builtin role migration does not contain %q", fragment)
		}
	}
	for _, forbidden := range []string{
		"('QC','operations.notifier.manage')",
		"('Abuse','operations.notifier.manage')",
		"('BIZ-Sales','surveys.campaigns.manage')",
		"('BIZ-Sales','surveys.campaigns.send')",
	} {
		if strings.Contains(text, forbidden) {
			t.Errorf("builtin role migration contains forbidden assignment %q", forbidden)
		}
	}
}

func TestDeprecatedRoleRemovalMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, role := range []string{"Abuse", "BIZ-Account", "BIZ-Sales"} {
		if !strings.Contains(text, "'"+role+"'") {
			t.Errorf("deprecated role migration does not remove %s", role)
		}
	}
}

func TestBuiltinRoleColorMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"('Development', '#3B82F6')",
		"('Tier 1', '#10B981')",
		"('Tier 2', '#F59E0B')",
		"('Team Lead', '#EF4444')",
		"('QC', '#06B6D4')",
		"('Admin', '#6B7280')",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("builtin role color migration does not contain %q", fragment)
		}
	}
}

func TestGetStatusReportsPendingMigrations(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, item := range migrations {
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT checksum FROM go_schema_migrations WHERE version=$1`)).WithArgs(item.Version).WillReturnError(sql.ErrNoRows)
	}
	status, err := GetStatus(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Applied) != 0 || len(status.Pending) != len(migrations) || status.Pending[0] != initialSchema.Version || !status.ChecksumsOK {
		t.Fatalf("status = %+v", status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestChannelVisibilityMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"CHECK (type IS NOT NULL AND BTRIM(type) IN ('O', 'P', 'public', 'private'))",
		"VALIDATE CONSTRAINT mattermost_channels_visibility_migration_check",
		"RENAME COLUMN type TO visibility",
		"WHEN 'O' THEN 'public'",
		"WHEN 'P' THEN 'private'",
		"DEFAULT 'public'",
		"CHECK (visibility IN ('public', 'private'))",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("visibility migration does not contain %q", fragment)
		}
	}
	if strings.Contains(text, "DO $$") {
		t.Fatal("migration runner splits on semicolons and cannot execute procedural blocks")
	}
	if strings.Contains(text, "WHEN 'I'") {
		t.Fatal("channel migration must reject team-only I instead of mapping it")
	}
}

func TestExternalIntegrationsMigrationContract(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS external_integrations",
		"CREATE TABLE IF NOT EXISTS integration_credentials",
		"CREATE TABLE IF NOT EXISTS integration_link_rules",
		"CREATE TABLE IF NOT EXISTS notification_external_links",
		"CREATE TABLE IF NOT EXISTS note_external_deliveries",
		"CREATE TABLE IF NOT EXISTS external_integration_events",
		"CREATE TABLE IF NOT EXISTS integration_sync_state",
		"provider IN ('jira_cloud','mattermost')",
		"ciphertext BYTEA NOT NULL",
		"nonce BYTEA NOT NULL",
		"UNIQUE (notification_id, integration_id, external_type, external_id)",
		"UNIQUE (idempotency_key)",
		"UNIQUE (integration_id, dedupe_hash)",
		"external_integration_events_provider_event_uq",
		"settings.integrations.view",
		"settings.integrations.manage",
		"settings.integrations.credentials.rotate",
		"settings.integrations.sync",
		"operations.notifier.integrations.view",
		"operations.notifier.integrations.use",
		"operations.notifier.integrations.post",
		"ON CONFLICT(agent_id,permission_id) DO NOTHING",
		"ON CONFLICT(permission_id,tag_id) DO NOTHING",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("external integrations migration does not contain %q", fragment)
		}
	}
	for _, required := range []string{"ciphertext BYTEA NOT NULL", "nonce BYTEA NOT NULL"} {
		if !strings.Contains(text, required) {
			t.Errorf("baseline lacks encrypted integration credential field %q", required)
		}
	}
}

func TestJiraDataCenterMigrationPreservesExistingProviders(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, provider := range []string{"'jira_cloud'", "'jira_data_center'", "'mattermost'"} {
		if !strings.Contains(text, provider) {
			t.Fatalf("migration missing provider %s", provider)
		}
	}
	if !strings.Contains(text, "DROP CONSTRAINT IF EXISTS external_integrations_provider_check") || !strings.Contains(text, "ADD CONSTRAINT external_integrations_provider_check") {
		t.Fatal("migration must replace the existing provider constraint forward-only")
	}
}

func TestSettingsDomainMigrationPreservesLegacyAccess(t *testing.T) {
	body, err := files.ReadFile(initialSchema.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, fragment := range []string{
		"settings.mattermost.view",
		"settings.mattermost.manage",
		"settings.realtime-ingestion.view",
		"settings.realtime-ingestion.manage",
		"settings.system-health.view",
		"surveys.settings.view",
		"analytics.settings.view",
		"broadcasts.settings.view",
		"broadcasts.settings.manage",
		"ON CONFLICT(agent_id,permission_id) DO NOTHING",
		"ON CONFLICT(permission_id,tag_id) DO NOTHING",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("settings migration does not contain %q", fragment)
		}
	}
}

func TestProductSeedsContainOnlyExampleProductAndTag(t *testing.T) {
	if len(ProductSeeds) != 1 {
		t.Fatalf("got %d default products, want 1", len(ProductSeeds))
	}
	p := ProductSeeds[0]
	if p.Name != "test" || p.Slug != "test" || !p.Active || p.Order != 0 || len(p.Tags) != 1 {
		t.Fatalf("unexpected default product: %+v", p)
	}
	if tag := p.Tags[0]; tag.Name != "test-product-tag" || tag.Slug != "test-product-tag" || !tag.Active || tag.Order != 0 {
		t.Fatalf("unexpected default tag: %+v", tag)
	}
}

func TestAdminSeederPermissionAndTagFixtures(t *testing.T) {
	if got := len(permissions); got != 26 {
		t.Fatalf("permissions=%d want=26", got)
	}
	if permissions[0].Slug != "catalog.users.view" || permissions[25].Slug != "broadcasts.settings.manage" {
		t.Fatal("AdminSeeder permission slugs changed")
	}
	if got := len(organizationalTags); got != 6 {
		t.Fatalf("organizational tags=%d want=6", got)
	}
	if organizationalTags[0].Name != "Development" || organizationalTags[5].Name != "Admin" {
		t.Fatal("AdminSeeder organizational tags changed")
	}
}

func TestDefaultRolePermissionsAreValid(t *testing.T) {
	for _, role := range organizationalTags {
		rolePermissions, ok := defaultRolePermissions[role.Name]
		if !ok {
			t.Errorf("role %q has no default permission mapping", role.Name)
			continue
		}
		if len(rolePermissions) == 0 {
			t.Errorf("role %q has an empty default permission mapping", role.Name)
		}
		seen := make(map[string]struct{}, len(rolePermissions))
		for _, slug := range rolePermissions {
			if strings.TrimSpace(slug) == "" {
				t.Errorf("role %q references an empty permission slug", role.Name)
			}
			if _, ok := seen[slug]; ok {
				t.Errorf("role %q contains duplicate permission %q", role.Name, slug)
			}
			seen[slug] = struct{}{}
		}
	}
	if len(defaultRolePermissions) != len(organizationalTags) {
		t.Errorf("default role mappings=%d want=%d", len(defaultRolePermissions), len(organizationalTags))
	}
}

func TestAdminRoleIncludesSensitiveModernPermissions(t *testing.T) {
	for _, slug := range []string{
		"catalog.permissions.manage", "surveys.responses.user-data.view", "surveys.responses.export",
		"analytics.user-data.view", "analytics.export", "settings.integrations.credentials.rotate",
		"settings.system-health.recovery.manage", "settings.system-health.recovery.payload",
	} {
		if !containsPermission(defaultRolePermissions["Admin"], slug) {
			t.Errorf("Admin role is missing sensitive permission %q", slug)
		}
	}
}

func TestOperationalRolesHaveNotifierAccess(t *testing.T) {
	for _, role := range []string{"Tier 1", "Tier 2", "Team Lead", "QC"} {
		if !containsPermission(defaultRolePermissions[role], "operations.notifier.view") {
			t.Errorf("role %q must be able to view notifier", role)
		}
	}
	for _, role := range []string{"Tier 1", "Tier 2", "Team Lead"} {
		if !containsPermission(defaultRolePermissions[role], "operations.notifier.manage") {
			t.Errorf("role %q must be able to manage notifier", role)
		}
	}
	if containsPermission(defaultRolePermissions["QC"], "operations.notifier.manage") {
		t.Error("QC must remain read-only in notifier")
	}
	if !containsPermission(defaultRolePermissions["Tier 2"], "broadcasts.incidents.publish") {
		t.Error("Tier 2 must be able to publish incidents")
	}
	for _, slug := range []string{"surveys.responses.user-data.view", "surveys.responses.export", "analytics.user-data.view", "analytics.export"} {
		if !containsPermission(defaultRolePermissions["Team Lead"], slug) {
			t.Errorf("Team Lead is missing approved reporting permission %q", slug)
		}
	}
	for _, slug := range []string{"catalog.teams.manage", "catalog.channels.manage", "catalog.products.manage"} {
		if !containsPermission(defaultRolePermissions["Development"], slug) {
			t.Errorf("Development is missing approved catalog permission %q", slug)
		}
	}
}

func containsPermission(permissionSlugs []string, want string) bool {
	for _, slug := range permissionSlugs {
		if slug == want {
			return true
		}
	}
	return false
}
