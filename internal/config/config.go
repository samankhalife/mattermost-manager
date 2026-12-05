package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

type Config struct {
	AppEnv                          string
	AppDebug                        bool
	HTTPAddr                        string
	LogLevel                        slog.Level
	DBConnection                    string
	DBHost                          string
	DBPort                          string
	DBName                          string
	DBUser                          string
	DBPassword                      string
	DBSSLMode                       string
	DBConnectTTL                    time.Duration
	DBMaxOpen                       int
	DBMaxIdle                       int
	DBPing                          bool
	WorkerConcurrency               int
	WorkerLease                     time.Duration
	WorkerPoll                      time.Duration
	RuntimeHeartbeatInterval        time.Duration
	RuntimeHealthStaleAfter         time.Duration
	RuntimeHealthDeadAfter          time.Duration
	JWTIssuer                       string
	JWTAudience                     string
	JWTActiveKID                    string
	JWTPrivateKeyFile               string
	JWTPublicKeysDir                string
	JWTAccessTTL                    time.Duration
	JWTRefreshTTL                   time.Duration
	JWTClockSkew                    time.Duration
	JWTWSTicketTTL                  time.Duration
	SideEffectFence                 bool
	ShadowReadsOnly                 bool
	WebhookSecret                   string
	WebhookSecretRequired           bool
	IntegrationEncryptionKey        []byte
	IntegrationEncryptionKeyVersion int
}

func Load() (Config, error) {
	debug, err := envBool("APP_DEBUG", false)
	if err != nil {
		return Config{}, err
	}
	ping, err := envBool("DB_PING_ON_STARTUP", true)
	if err != nil {
		return Config{}, err
	}
	sideEffectFence, err := envBool("SIDE_EFFECT_FENCE", false)
	if err != nil {
		return Config{}, err
	}
	shadowReadsOnly, err := envBool("SHADOW_READS_ONLY", false)
	if err != nil {
		return Config{}, err
	}
	webhookSecretRequired, err := envBool("WEBHOOK_SECRET_REQUIRED", false)
	if err != nil {
		return Config{}, err
	}
	maxOpen, err := envInt("DB_MAX_OPEN_CONNS", 10)
	if err != nil {
		return Config{}, err
	}
	maxIdle, err := envInt("DB_MAX_IDLE_CONNS", 5)
	if err != nil {
		return Config{}, err
	}
	level, err := parseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		return Config{}, err
	}
	integrationKeyVersion, err := envInt("INTEGRATION_ENCRYPTION_KEY_VERSION", 1)
	if err != nil {
		return Config{}, err
	}
	integrationKey, err := integrationEncryptionKey(os.Getenv("INTEGRATION_ENCRYPTION_KEY"))
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		AppEnv: env("APP_ENV", "local"), AppDebug: debug, HTTPAddr: env("HTTP_ADDR", ":8080"), LogLevel: level,
		DBConnection: env("DB_CONNECTION", "postgres"), DBHost: env("DB_HOST", "127.0.0.1"), DBPort: env("DB_PORT", "5432"), DBName: env("DB_DATABASE", "mattermost_manager"),
		DBUser: env("DB_USERNAME", "postgres"), DBPassword: os.Getenv("DB_PASSWORD"), DBSSLMode: env("DB_SSLMODE", "disable"),
		DBConnectTTL: 5 * time.Second, DBMaxOpen: maxOpen, DBMaxIdle: maxIdle, DBPing: ping,
		WorkerConcurrency: retryEnv("WORKER_CONCURRENCY", 2), WorkerLease: durationEnv("WORKER_LEASE", 30*time.Second), WorkerPoll: durationEnv("WORKER_POLL", time.Second),
		RuntimeHeartbeatInterval: durationEnv("RUNTIME_HEARTBEAT_INTERVAL", 5*time.Second), RuntimeHealthStaleAfter: durationEnv("RUNTIME_HEALTH_STALE_AFTER", 15*time.Second), RuntimeHealthDeadAfter: durationEnv("RUNTIME_HEALTH_DEAD_AFTER", 30*time.Second),
		JWTIssuer: env("JWT_ISSUER", "mattermost-manager"), JWTAudience: env("JWT_AUDIENCE", "mattermost-manager-api"), JWTActiveKID: os.Getenv("JWT_ACTIVE_KID"), JWTPrivateKeyFile: os.Getenv("JWT_PRIVATE_KEY_FILE"), JWTPublicKeysDir: os.Getenv("JWT_PUBLIC_KEYS_DIR"), JWTAccessTTL: durationEnv("JWT_ACCESS_TTL", 10*time.Minute), JWTRefreshTTL: durationEnv("JWT_REFRESH_TTL", 7*24*time.Hour), JWTClockSkew: durationEnv("JWT_CLOCK_SKEW", 30*time.Second), JWTWSTicketTTL: durationEnv("JWT_WS_TICKET_TTL", 30*time.Second),
		SideEffectFence: sideEffectFence, ShadowReadsOnly: shadowReadsOnly, WebhookSecret: os.Getenv("WEBHOOK_SECRET"), WebhookSecretRequired: webhookSecretRequired,
		IntegrationEncryptionKey: integrationKey, IntegrationEncryptionKeyVersion: integrationKeyVersion,
	}
	if cfg.DBConnection != "postgres" {
		return Config{}, errors.New("DB_CONNECTION must be postgres")
	}
	if cfg.DBHost == "" || cfg.DBPort == "" || cfg.DBName == "" || cfg.DBUser == "" {
		return Config{}, errors.New("DB_HOST, DB_PORT, DB_DATABASE, and DB_USERNAME must be set")
	}
	if cfg.DBMaxOpen < 1 || cfg.DBMaxIdle < 0 || cfg.DBMaxIdle > cfg.DBMaxOpen {
		return Config{}, errors.New("DB_MAX_IDLE_CONNS must be between 0 and DB_MAX_OPEN_CONNS")
	}
	if cfg.WorkerConcurrency < 1 {
		return Config{}, errors.New("WORKER_CONCURRENCY must be at least 1")
	}
	if cfg.RuntimeHealthStaleAfter <= cfg.RuntimeHeartbeatInterval || cfg.RuntimeHealthDeadAfter <= cfg.RuntimeHealthStaleAfter {
		return Config{}, errors.New("runtime health thresholds must satisfy heartbeat < stale < dead")
	}
	if cfg.JWTAccessTTL >= cfg.JWTRefreshTTL {
		return Config{}, errors.New("JWT_ACCESS_TTL must be shorter than JWT_REFRESH_TTL")
	}
	if cfg.JWTClockSkew > time.Minute {
		return Config{}, errors.New("JWT_CLOCK_SKEW must not exceed one minute")
	}
	if cfg.WebhookSecretRequired && cfg.WebhookSecret == "" {
		return Config{}, errors.New("WEBHOOK_SECRET must be set when WEBHOOK_SECRET_REQUIRED=true")
	}
	if cfg.IntegrationEncryptionKeyVersion < 1 {
		return Config{}, errors.New("INTEGRATION_ENCRYPTION_KEY_VERSION must be positive")
	}
	return cfg, nil
}

func integrationEncryptionKey(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(decoded) != 32 {
		return nil, errors.New("INTEGRATION_ENCRYPTION_KEY must be base64 for exactly 32 bytes")
	}
	return decoded, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func envBool(key string, fallback bool) (bool, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be boolean: %w", key, err)
	}
	return parsed, nil
}
func envInt(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return parsed, nil
}
func durationEnv(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, e := time.ParseDuration(v); e == nil && d > 0 {
			return d
		}
	}
	return fallback
}
func retryEnv(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, e := strconv.Atoi(v); e == nil && n >= 0 {
			return n
		}
	}
	return fallback
}
func parseLevel(value string) (slog.Level, error) {
	switch value {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error")
	}
}
