package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/samankhalife/mattermost-manager/internal/config"
	"github.com/samankhalife/mattermost-manager/internal/database"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: cli db migrate --mode fresh|adopt| seed|status|verify | enqueue-sync ...")
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		slog.Error("database error", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if os.Args[1] == "db" {
		if err := dbCommand(ctx, db, os.Args[2:]); err != nil {
			slog.Error("database operation failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := migrations.Run(ctx, db); err != nil {
		slog.Error("migration error", "error", err)
		os.Exit(1)
	}
	store := queue.New(db)
	var runErr error
	switch os.Args[1] {
	case "enqueue-sync":
		runErr = store.Enqueue(ctx, "sync_notifications", "sync_notifications", map[string]any{}, 8)
	case "enqueue-broadcast":
		if len(os.Args) < 5 {
			runErr = fmt.Errorf("enqueue-broadcast requires broadcast-id team-id channel-name [message]")
		} else {
			bid, e1 := strconv.ParseInt(os.Args[2], 10, 64)
			tid, e2 := strconv.ParseInt(os.Args[3], 10, 64)
			if e1 != nil || e2 != nil {
				runErr = fmt.Errorf("ids must be integers")
			} else {
				msg := ""
				if len(os.Args) > 5 {
					msg = os.Args[5]
				}
				runErr = store.Enqueue(ctx, "broadcast_team", fmt.Sprintf("broadcast:%d:team:%d", bid, tid), map[string]any{"broadcast_id": bid, "team_id": tid, "channel_name": os.Args[4], "message": msg}, 8)
			}
		}
	case "diagnostics":
		runErr = diagnostics(ctx, db)
	default:
		fmt.Fprintln(os.Stderr, "unknown command:", os.Args[1])
		os.Exit(2)
	}
	if runErr != nil {
		slog.Error("operation failed", "error", runErr)
		os.Exit(1)
	}
}

func dbCommand(ctx context.Context, db *sql.DB, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("db requires migrate, seed, status, or verify")
	}
	switch args[0] {
	case "migrate":
		f := flag.NewFlagSet("db migrate", flag.ContinueOnError)
		mode := f.String("mode", "fresh", "migration mode (fresh)")
		// Retained so older automation can pass the flag; fresh migration itself is non-destructive.
		f.Bool("backup-ack", false, "deprecated compatibility flag")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if *mode != "fresh" {
			return fmt.Errorf("--mode must be fresh")
		}
		return migrations.RunMode(ctx, db, migrations.Mode(*mode))
	case "seed":
		f := flag.NewFlagSet("db seed", flag.ContinueOnError)
		email := f.String("admin-email", os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), "required bootstrap admin email")
		password := f.String("admin-password", os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"), "required bootstrap admin password")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		return migrations.Seed(ctx, db, *email, *password)
	case "status":
		s, err := migrations.GetStatus(ctx, db)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(s)
	case "verify":
		status, err := migrations.GetStatus(ctx, db)
		if err != nil {
			return err
		}
		if status.Mode == "adopt" {
			return migrations.ValidateLaravel(ctx, db)
		}
		if !status.ChecksumsOK || len(status.Pending) > 0 {
			return fmt.Errorf("fresh database migration state is incomplete")
		}
		return nil
	default:
		return fmt.Errorf("unknown db command %s", args[0])
	}
}
func diagnostics(ctx context.Context, db *sql.DB) error {
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"database": "ok"})
}
