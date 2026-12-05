package jobs

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func TestMarkDeliveryCommitsTerminalOutcomeAndAggregateTogether(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM broadcasts WHERE id=$1 FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT kind='incident' FROM broadcasts WHERE id=$1")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"incident"}).AddRow(false))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_broadcast_deliveries SET status=$1")).WithArgs("sent", "post-1", nil, nil, int64(7), int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE broadcasts b SET sent_count=summary.sent_count")).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	h := Handlers{DB: db}
	if err = h.markDelivery(context.Background(), broadcastPayload{BroadcastID: 7, ChannelID: 9}, "sent", "post-1", nil); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFailDeliveryMarksAttemptFailedForQueueRetry(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cause := errors.New("permanent Mattermost failure")
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM broadcasts WHERE id=$1 FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT kind='incident' FROM broadcasts WHERE id=$1")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"incident"}).AddRow(false))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE go_broadcast_deliveries SET status=$1")).WithArgs("failed", nil, nil, cause.Error(), int64(7), int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE broadcasts b SET sent_count=summary.sent_count")).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	h := Handlers{DB: db}
	err = h.failDelivery(context.Background(), broadcastPayload{BroadcastID: 7, ChannelID: 9}, queue.Job{Attempts: 1, MaxAttempts: 8}, cause)
	if !errors.Is(err, cause) {
		t.Fatalf("failDelivery error = %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRecomputeBroadcastRequiresEverySnapshottedDelivery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec(regexp.QuoteMeta("UPDATE broadcasts b SET sent_count=summary.sent_count")).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	if err = recomputeBroadcast(context.Background(), db, 7); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
