package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSetIngestionChannelEnabledUsesPostgresUpsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO mattermost_realtime_included_channels (mattermost_channel_id,enabled,membership_status,membership_checked_at,created_at,updated_at)`)).
		WithArgs("c1", true).
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := New(db).SetIngestionChannelEnabled(context.Background(), "c1", true); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateIngestionChannelMembershipValidatesError(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := New(db).UpdateIngestionChannelMembership(context.Background(), "c1", IngestionMembershipError, nil, time.Now()); err == nil {
		t.Fatal("expected actionable error validation failure")
	}
}

func TestListIngestionChannelsScansMembershipState(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Truncate(time.Second)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT ` + ingestionChannelColumns + ` FROM mattermost_realtime_included_channels ORDER BY mattermost_channel_id`)).
		WillReturnRows(sqlmock.NewRows([]string{"mattermost_channel_id", "enabled", "membership_status", "membership_checked_at", "membership_error", "created_at", "updated_at"}).
			AddRow("c1", true, IngestionMembershipMember, now, nil, now, now).
			AddRow("c2", false, IngestionMembershipNotMember, now, nil, now, now))

	channels, err := New(db).ListIngestionChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 2 || channels[0].MembershipStatus != IngestionMembershipMember || channels[1].MembershipStatus != IngestionMembershipNotMember {
		t.Fatalf("channels = %+v", channels)
	}
	if channels[0].MembershipCheckedAt == nil {
		t.Fatal("membership check time was not scanned")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestIngestionGlobalStatusScansDiagnostics(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Truncate(time.Second)
	mock.ExpectQuery(`SELECT settings.enabled`).WillReturnRows(sqlmock.NewRows([]string{
		"enabled", "connection_status", "activation_at", "connected_at", "disconnected_at", "last_event_at", "last_reconciled_at", "last_error_at", "last_error", "reconnect_count", "updated_at", "selected_channel_count",
	}).AddRow(true, "connected", now, now, nil, now, now, nil, nil, int64(2), now, 3))

	status, err := New(db).IngestionGlobalStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.LastReconciledAt == nil || status.SelectedChannelCount != 3 || status.ConnectionStatus != "connected" {
		t.Fatalf("status = %+v", status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSetIngestionGlobalEnabledClearsStaleDisconnection(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Truncate(time.Second)
	mock.ExpectQuery(`WITH updated AS`).WithArgs(true).WillReturnRows(sqlmock.NewRows([]string{
		"enabled", "connection_status", "activation_at", "connected_at", "disconnected_at", "last_event_at", "last_reconciled_at", "last_error_at", "last_error", "reconnect_count", "updated_at", "selected_channel_count",
	}).AddRow(true, "disconnected", now, nil, nil, nil, now, nil, nil, int64(0), now, 2))

	status, err := New(db).SetIngestionGlobalEnabled(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if status.DisconnectedAt != nil {
		t.Fatalf("disconnected_at = %v, want nil", status.DisconnectedAt)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestIngestionChannelMapsNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT").WithArgs("missing").WillReturnError(errors.New("unexpected"))
	_, err = New(db).IngestionChannel(context.Background(), "missing")
	if err == nil || err.Error() != "unexpected" {
		t.Fatalf("error = %v", err)
	}
}
