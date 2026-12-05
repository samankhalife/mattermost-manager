package broadcast

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func incidentBroadcastRows(id int64, kind string) *sqlmock.Rows {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	return sqlmock.NewRows([]string{
		"id", "channel_name", "title", "message", "total_teams", "sent_count",
		"skipped_count", "failed_count", "status", "target_mode", "created_at", "updated_at",
	}).AddRow(id, "incidents", "API outage", "Investigating", 2, 0, 0, 0, "queued", kind, now, now)
}

func TestCreateIncidentPublicationReturnsExistingBroadcastIdempotently(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incidents WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM broadcasts WHERE kind='incident' AND incident_id=$1`)).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(73))
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id,channel_name,COALESCE(title,''),message,total_teams,sent_count,skipped_count,failed_count,status,COALESCE(target_mode,'legacy'),created_at,updated_at FROM broadcasts WHERE id=$1`)).
		WithArgs(int64(73)).
		WillReturnRows(incidentBroadcastRows(73, TargetProducts))

	service := Service{DB: db, Queue: queue.New(db)}
	item, queued, err := service.CreateIncidentPublication(context.Background(), 5, 41, IncidentPublicationInput{
		ChannelName: "incidents",
		Title:       "API outage",
		Message:     "Investigating",
		ProductIDs:  []int64{3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item == nil || item.ID != 73 || queued != 0 {
		t.Fatalf("publication = %#v, queued = %d", item, queued)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishIncidentUpdateReturnsExistingBroadcastIdempotently(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incidents WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incident_updates WHERE id=$1 AND incident_id=$2`)).
		WithArgs(int64(92), int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(92))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM broadcasts WHERE kind='incident_update' AND incident_id=$1 AND incident_update_id=$2`)).
		WithArgs(int64(41), int64(92)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(74))
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id,channel_name,COALESCE(title,''),message,total_teams,sent_count,skipped_count,failed_count,status,COALESCE(target_mode,'legacy'),created_at,updated_at FROM broadcasts WHERE id=$1`)).
		WithArgs(int64(74)).
		WillReturnRows(incidentBroadcastRows(74, TargetChannels))

	service := Service{DB: db, Queue: queue.New(db)}
	item, queued, err := service.PublishIncidentUpdate(context.Background(), 5, 41, IncidentUpdateInput{
		IncidentUpdateID: 92,
		Message:          "Monitoring",
	})
	if err != nil {
		t.Fatal(err)
	}
	if item == nil || item.ID != 74 || queued != 0 {
		t.Fatalf("publication = %#v, queued = %d", item, queued)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublishIncidentUpdateRejectsUpdateOwnedByAnotherIncident(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incidents WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incident_updates WHERE id=$1 AND incident_id=$2`)).
		WithArgs(int64(92), int64(41)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()

	service := Service{DB: db, Queue: queue.New(db)}
	item, queued, err := service.PublishIncidentUpdate(context.Background(), 5, 41, IncidentUpdateInput{
		IncidentUpdateID: 92,
		Message:          "Monitoring",
	})
	if err == nil || item != nil || queued != 0 {
		t.Fatalf("publication = %#v, queued = %d, err = %v", item, queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateIncidentPublicationRollsBackWhenOutboxEnqueueFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM external_incidents WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM broadcasts WHERE kind='incident' AND incident_id=$1`)).
		WithArgs(int64(41)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(`SELECT DISTINCT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id`).
		WithArgs("incidents", int64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "mattermost_team_id", "name", "mattermost_channel_id"}).
			AddRow(9, 2, "incidents", "remote-channel"))
	mock.ExpectQuery(`INSERT INTO broadcasts`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(73))
	mock.ExpectExec(`INSERT INTO go_broadcast_deliveries`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(`INSERT INTO go_outbox_jobs`).
		WillReturnError(errors.New("outbox unavailable"))
	mock.ExpectRollback()

	service := Service{DB: db, Queue: queue.New(db)}
	item, queued, err := service.CreateIncidentPublication(context.Background(), 5, 41, IncidentPublicationInput{
		ChannelName: "incidents",
		Title:       "API outage",
		Message:     "Investigating",
		ProductIDs:  []int64{3},
	})
	if err == nil || item != nil || queued != 0 {
		t.Fatalf("publication = %#v, queued = %d, err = %v", item, queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
