package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/samankhalife/mattermost-manager/internal/schemavalidate"
)

func main() {
	jsonOutput := flag.Bool("json", false, "emit JSON")
	dsn := flag.String("dsn", os.Getenv("PARITY_DATABASE_DSN"), "read-only PostgreSQL DSN (for example: postgres://user:password@localhost:5432/mattermost?sslmode=disable)")
	flag.Parse()
	if strings.TrimSpace(*dsn) == "" {
		log.Fatal("-dsn or PARITY_DATABASE_DSN is required")
	}
	db, err := sql.Open("pgx", *dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	result, err := schemavalidate.Validate(context.Background(), db, nil)
	if err != nil {
		log.Fatal(err)
	}
	if *jsonOutput {
		_ = json.NewEncoder(os.Stdout).Encode(result)
	} else {
		for _, c := range result.Checks {
			fmt.Printf("%-9s %-50s %v %s\n", c.Kind, c.Name, c.OK, c.Detail)
		}
		fmt.Printf("schema valid: %v\n", result.Passed)
	}
	if !result.Passed {
		os.Exit(2)
	}
}
