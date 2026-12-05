package incidents

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestUpdatesFiltersByIncidentID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	publishedAt := time.Date(2026, 10, 28, 15, 25, 24, 0, time.UTC)
	query := regexp.QuoteMeta(`SELECT id,incident_id,external_id,status,message,published_at FROM external_incident_updates WHERE incident_id=$1 ORDER BY published_at DESC`)
	mock.ExpectQuery(query).
		WithArgs(int64(4)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "incident_id", "external_id", "status", "message", "published_at"}).
			AddRow(int64(39), int64(4), "update-39", "resolved", "Service restored", publishedAt))

	updates, err := New(db).Updates(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].IncidentID != 4 || updates[0].PublishedAt != publishedAt {
		t.Fatalf("unexpected updates: %+v", updates)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdatesReturnsEmptyList(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	query := regexp.QuoteMeta(`SELECT id,incident_id,external_id,status,message,published_at FROM external_incident_updates WHERE incident_id=$1 ORDER BY published_at DESC`)
	mock.ExpectQuery(query).
		WithArgs(int64(99)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "incident_id", "external_id", "status", "message", "published_at"}))

	updates, err := New(db).Updates(context.Background(), 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 0 {
		t.Fatalf("expected no updates, got %+v", updates)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
