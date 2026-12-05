package database

import (
	"context"
	"testing"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/config"
)

func TestOpenAcceptsEscapedConnectionValues(t *testing.T) {
	cfg := config.Config{
		DBHost:       "db.example.test",
		DBPort:       "5432",
		DBName:       "manager/reports",
		DBUser:       "user@example.com",
		DBPassword:   "p@ss word?&",
		DBSSLMode:    "disable",
		DBConnectTTL: time.Second,
		DBMaxOpen:    2,
		DBMaxIdle:    1,
		DBPing:       false,
	}

	db, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if got := db.Driver(); got == nil {
		t.Fatal("Open() returned a database without a driver")
	}
}
