package config

import (
	"os"
	"testing"
)

func TestLoadUsesPostgresDefaults(t *testing.T) {
	setJWTEnv(t)
	for _, key := range []string{"DB_CONNECTION", "DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD", "DB_SSLMODE"} {
		os.Unsetenv(key)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DBConnection != "postgres" || cfg.DBPort != "5432" || cfg.DBUser != "postgres" || cfg.DBSSLMode != "disable" {
		t.Fatalf("unexpected PostgreSQL defaults: %+v", cfg)
	}
}

func TestLoadRejectsNonPostgresConnection(t *testing.T) {
	setJWTEnv(t)
	t.Setenv("DB_CONNECTION", "mysql")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted non-PostgreSQL connection")
	}
}

func setJWTEnv(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_ACTIVE_KID", "test")
	t.Setenv("JWT_PRIVATE_KEY_FILE", "/tmp/private.pem")
	t.Setenv("JWT_PUBLIC_KEYS_DIR", "/tmp/public")
}

func TestIntegrationEncryptionKey(t *testing.T) {
	setJWTEnv(t)
	t.Setenv("INTEGRATION_ENCRYPTION_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.IntegrationEncryptionKey) != 32 || cfg.IntegrationEncryptionKeyVersion != 1 {
		t.Fatalf("unexpected integration encryption config: key=%d version=%d", len(cfg.IntegrationEncryptionKey), cfg.IntegrationEncryptionKeyVersion)
	}
	t.Setenv("INTEGRATION_ENCRYPTION_KEY", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid integration encryption key error")
	}
}

func TestParseLevel(t *testing.T) {
	for _, value := range []string{"", "debug", "info", "warn", "error"} {
		if _, err := parseLevel(value); err != nil {
			t.Errorf("parseLevel(%q): %v", value, err)
		}
	}
	if _, err := parseLevel("verbose"); err == nil {
		t.Fatal("expected invalid level error")
	}
}
