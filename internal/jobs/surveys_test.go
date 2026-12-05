package jobs

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func TestSurveyCloseConfirmationRejectsInvalidPayload(t *testing.T) {
	h := Handlers{}
	if err := h.SurveyCloseConfirmation(context.Background(), queue.Job{Payload: []byte(`{}`)}); err == nil {
		t.Fatal("expected invalid payload error")
	}
}

func TestSurveyCloseConfirmationSkipsEmptyTemplateMessage(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(v.close_confirmation_text,'')")).WillReturnRows(sqlmock.NewRows([]string{"message"}).AddRow(""))
	h := Handlers{DB: db}
	err = h.SurveyCloseConfirmation(context.Background(), queue.Job{Payload: []byte(`{"notification_id":1,"channel_id":"channel","root_post_id":"root"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
