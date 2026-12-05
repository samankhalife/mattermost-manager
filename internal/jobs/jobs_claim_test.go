package jobs

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func TestBroadcastTeamRejectsUnclaimableSendingDelivery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("INSERT INTO go_broadcast_deliveries").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM broadcasts WHERE id=$1 FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_broadcast_deliveries SET status='sending'")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status FROM go_broadcast_deliveries WHERE broadcast_id=$1 AND channel_id=$2")).WithArgs(int64(7), int64(9)).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("sending"))

	h := Handlers{DB: db}
	err = h.BroadcastTeam(context.Background(), queue.Job{Payload: []byte(`{"broadcast_id":7,"team_id":2,"channel_id":9,"mattermost_channel_id":"channel-9","channel_name":"off-topic"}`)})
	if err == nil {
		t.Fatal("expected sending delivery to remain retryable")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
