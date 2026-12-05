package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed sql/*.sql
var files embed.FS

type Mode string

const (
	Fresh Mode = "fresh"
	Adopt Mode = "adopt"
)

type migration struct {
	Path    string
	Version string
}

var initialSchema = migration{
	Path:    "sql/0000_baseline_v1.sql",
	Version: "sql/0000_baseline_v1.sql",
}

const migrationAdvisoryLockID int64 = 0x4d4d4d4947524154

var migrations = []migration{initialSchema}

type Status struct {
	Mode        string   `json:"mode"`
	Applied     []string `json:"applied"`
	Pending     []string `json:"pending"`
	ChecksumsOK bool     `json:"checksums_ok"`
}

func Checksum(name string) (string, error) {
	item, ok := findMigration(name)
	if !ok {
		return "", fmt.Errorf("unknown migration %q", name)
	}
	data, err := files.ReadFile(item.Path)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

func Names() ([]string, error) {
	names := make([]string, 0, len(migrations))
	for _, item := range migrations {
		names = append(names, item.Version)
	}
	return names, nil
}

func RunMode(ctx context.Context, db *sql.DB, mode Mode) error {
	if mode == Adopt {
		return fmt.Errorf("adopt migration mode is unsupported after migration history was squashed; reset the database and use fresh mode")
	}
	if mode != Fresh {
		return fmt.Errorf("migration mode must be fresh")
	}
	return runLocked(ctx, db)
}

func Run(ctx context.Context, db *sql.DB) error {
	return runLocked(ctx, db)
}

// runLocked holds one PostgreSQL session lock across ledger setup and every migration transaction.
func runLocked(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Close()

	if _, err = conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrationAdvisoryLockID)
	}()

	if err = ledger(ctx, conn); err != nil {
		return err
	}
	return runMigrations(ctx, conn)
}

type migrationStore interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

func runMigrations(ctx context.Context, db migrationStore) error {
	for index, item := range migrations {
		applied, err := migrationApplied(ctx, db, item.Version)
		if err != nil {
			return err
		}
		if applied {
			if err := validateApplied(ctx, db, item); err != nil {
				return err
			}
			continue
		}
		if index == 0 {
			if err := ensureEmpty(ctx, db); err != nil {
				if promoteErr := promoteLegacy(ctx, db); promoteErr != nil {
					var count int
					if countErr := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM go_schema_migrations`).Scan(&count); countErr == nil && count == 0 {
						return err
					}
					return promoteErr
				}
				continue
			}
		}
		if err := applyOne(ctx, db, item); err != nil {
			return err
		}
	}
	return nil
}

func ledger(ctx context.Context, db migrationStore) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS go_schema_migrations (version VARCHAR(255) NOT NULL PRIMARY KEY, checksum CHAR(64) NOT NULL DEFAULT '', applied_at TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	if err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	_, err = db.ExecContext(ctx, `ALTER TABLE go_schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64) NOT NULL DEFAULT ''`)
	return err
}

func promoteLegacy(ctx context.Context, db migrationStore) error {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM go_schema_migrations`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return errors.New("legacy migration ledger is empty")
	}
	for _, legacy := range legacyBaselineV1 {
		var stored string
		err := db.QueryRowContext(ctx, `SELECT checksum FROM go_schema_migrations WHERE version=$1`, legacy.Version).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("legacy migration history is incomplete; missing %s", legacy.Version)
		}
		if err != nil {
			return err
		}
		if stored != legacy.Checksum {
			return fmt.Errorf("legacy migration checksum mismatch for %s", legacy.Version)
		}
	}
	checksum, err := Checksum(initialSchema.Version)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO go_schema_migrations(version, checksum, applied_at) VALUES ($1,$2,CURRENT_TIMESTAMP) ON CONFLICT DO NOTHING`, initialSchema.Version, checksum)
	return err
}

func migrationApplied(ctx context.Context, db migrationStore, version string) (bool, error) {
	var applied bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM go_schema_migrations WHERE version=$1)`, version).Scan(&applied); err != nil {
		return false, err
	}
	return applied, nil
}

func ensureEmpty(ctx context.Context, db migrationStore) error {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name NOT IN ('go_schema_migrations')`).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("fresh mode requires an empty database; found %d existing tables", count)
	}
	return nil
}

func validateApplied(ctx context.Context, db migrationStore, item migration) error {
	checksum, err := Checksum(item.Version)
	if err != nil {
		return err
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT checksum FROM go_schema_migrations WHERE version=$1`, item.Version).Scan(&stored); err != nil {
		return err
	}
	if stored != checksum {
		return fmt.Errorf("migration checksum mismatch for %s", item.Version)
	}
	return nil
}

func applyOne(ctx context.Context, db migrationStore, item migration) error {
	checksum, err := Checksum(item.Version)
	if err != nil {
		return err
	}
	body, err := files.ReadFile(item.Path)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = execStatements(ctx, tx, string(body)); err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO go_schema_migrations(version, checksum, applied_at) VALUES ($1, $2, $3)`, item.Version, checksum, time.Now().UTC())
	}
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("apply migration %s: %w", item.Version, err)
	}
	return tx.Commit()
}

func execStatements(ctx context.Context, tx *sql.Tx, body string) error {
	for _, statement := range strings.Split(body, ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" || strings.HasPrefix(statement, "--") && !strings.Contains(statement, "\n") {
			continue
		}
		if strings.HasPrefix(statement, "--") {
			if newline := strings.IndexByte(statement, '\n'); newline >= 0 {
				statement = strings.TrimSpace(statement[newline+1:])
			}
		}
		if statement == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func GetStatus(ctx context.Context, db *sql.DB) (Status, error) {
	status := Status{Mode: "fresh", ChecksumsOK: true}
	for _, item := range migrations {
		want, err := Checksum(item.Version)
		if err != nil {
			return status, err
		}
		var got string
		err = db.QueryRowContext(ctx, `SELECT checksum FROM go_schema_migrations WHERE version=$1`, item.Version).Scan(&got)
		if errors.Is(err, sql.ErrNoRows) {
			status.Pending = append(status.Pending, item.Version)
			continue
		}
		if err != nil {
			return status, err
		}
		status.Applied = append(status.Applied, item.Version)
		if got != want {
			status.ChecksumsOK = false
		}
	}
	return status, nil
}

func findMigration(name string) (migration, bool) {
	for _, item := range migrations {
		if item.Version == name || item.Path == name || strings.TrimPrefix(item.Path, "sql/") == name {
			return item, true
		}
	}
	return migration{}, false
}

// ValidateLaravel is retained for CLI compatibility and validates an adoptable PostgreSQL schema.
func ValidateLaravel(ctx context.Context, db *sql.DB) error {
	for _, table := range []string{"agents", "permissions", "tags", "customers", "products", "product_tags", "mattermost_configs", "mattermost_teams", "mattermost_channels", "channel_notifications", "broadcasts", "acknowledgment_logs", "processed_customer_posts", "agent_tag", "customer_tag", "mattermost_team_tag", "permission_tag", "agent_permission"} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1`, table).Scan(&count); err != nil || count != 1 {
			return fmt.Errorf("required legacy table %q is missing", table)
		}
	}
	return nil
}

// Frozen pre-baseline migration history. Keep these checksums immutable.
type legacyMigration struct {
	Version  string
	Checksum string
}

// legacyBaselineV1 is immutable history used only to promote databases that
// completed the pre-baseline migration chain without replaying its DDL.
var legacyBaselineV1 = []legacyMigration{
	{Version: "sql/0000_initial_schema.sql", Checksum: "0028aa8d2177bca867237eda000979f8a9ba9a03954492dd63620665db6691f8"},
	{Version: "sql/0001_runtime_process_instances.sql", Checksum: "ac08d7023ac249b76e5f52162d66f1e3c1f46f06e5fcf50285e3127229f5d207"},
	{Version: "sql/0002_jwt_auth.sql", Checksum: "a72251586566e596e66c056783963c30c9058d08d07adccc9146b2d3513bd353"},
	{Version: "sql/0003_notifier_note_lifecycle.sql", Checksum: "43c119118373e6a242f4c25fd0c637b7c7909448bfe1cfa2727fa2d8b6d71d77"},
	{Version: "sql/0004_analytics.sql", Checksum: "db7a4d4e6d68c45f02a27b942152b1558398c217787a129d33d2c291fe67c800"},
	{Version: "sql/0005_surveys.sql", Checksum: "d614bc77d2ce20029f8fc03a8012f8d05c91d8dca14c0ccbd28c7c121f978318"},
	{Version: "sql/0006_settings_domain.sql", Checksum: "3886654702af65391d9fbc2a21b3d9c976cd8a38f554b8422f803812cf092eff"},
	{Version: "sql/0007_incidents.sql", Checksum: "4a2d5d4469c14099a5212092e509bd07c8cd302a44f08ee73768b87084126890"},
	{Version: "sql/0008_agent_protection.sql", Checksum: "ed892118d7ff9835f257358209002ee534553122c777f01d2d5f64ffb7771001"},
	{Version: "sql/0009_incident_broadcast_threads.sql", Checksum: "0d2abfe565edd630307a457926ff5d5d795fcffac7ac3c89a98529ddaa0a44ff"},
	{Version: "sql/0010_team_default_locale.sql", Checksum: "74e043b8d489c147b4faa6c72c6024d988f8e2e0dc22618b27fa32bf91a3ed21"},
	{Version: "sql/0011_notifier_audit_history.sql", Checksum: "9e74f75d37adddf515aa05ca7ec0fbd9c0d9c60c0ffbe46b309a78c56edbd07e"},
	{Version: "sql/0012_workload_recovery.sql", Checksum: "b33eb8c381c943630dbf0184620ea98239724367f23d1335b6155794b9153400"},
	{Version: "sql/0013_channel_remote_creation.sql", Checksum: "00417663b0807a2c090d801e35ca121ab23a46338aec69c1cc89048e11a83072"},
	{Version: "sql/0014_external_integrations.sql", Checksum: "a1e3f60f874695e060b34f847b11d0317e97dbb79926b05b14427edaa40b238d"},
	{Version: "sql/0015_jira_data_center.sql", Checksum: "04f3ce9d6334f4162add1ddddf01f905f2e11edc8991e1611eb84115a6012e92"},
	{Version: "sql/0016_incident_custom_updates.sql", Checksum: "d201abd4a84255e029f827a4ee3e23bd3074ee25a5863560ab8cda31a57d6d60"},
	{Version: "sql/0017_notifier_history_changes.sql", Checksum: "6b7734abe5e58d3a34504ea5dd54d5b88e734f905990b1553ed32972d7e08c88"},
	{Version: "sql/0018_permission_resource_model.sql", Checksum: "d523ea4f89ca1fa749afbc526b5dbb75687ffce5919b37f60fe30710102d5af9"},
	{Version: "sql/0019_permission_descriptions.sql", Checksum: "ad2b7b5ef815a3f87fd249fa8931af37dc35fb28c687fd9d228964af2ff777d4"},
	{Version: "sql/0020_builtin_role_permissions.sql", Checksum: "993036caa5aad2e270e5604372e12922f6f2a9e1ebd4837b62093abc8ad46457"},
	{Version: "sql/0021_remove_deprecated_roles.sql", Checksum: "922b35130d52cae651412a326b375fa03d711bcdd3d3da80a238b741e166274f"},
	{Version: "sql/0022_sync_builtin_role_colors.sql", Checksum: "8a66ed9a401c4d3f34f2824683215cdc5781b8f86c1768378784538ff42f10d3"},
	{Version: "sql/0023_analytics_lifecycle_aggregates.sql", Checksum: "5a2f92444eef6ebd73e12c5e0d17f873ea8025f1383565ab22eb8f1a16d7f2c6"},
	{Version: "sql/0024_operations_daily_snapshots.sql", Checksum: "1c160202f985a56825edeee785dfc585b91ad8b5b400d1e1bfaee8a7a095b82c"},
	{Version: "sql/0025_notifier_thread_merge.sql", Checksum: "7488f71ff4a7a28eba80b524b114316e6aecc70ab586c00bad90d6a577367520"},
	{Version: "sql/0026_channel_visibility.sql", Checksum: "72be153dca6a2617a0abe9e66199f3f121560efa5ef5a6e407a54f41da2d34b4"},
}
