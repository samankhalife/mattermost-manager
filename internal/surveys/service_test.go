package surveys

import (
	"context"
	"database/sql/driver"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestValidateTemplateAndRender(t *testing.T) {
	in := TemplateInput{Name: "CSAT", Title: "Title", Message: "Hi {{agent_name}}", OptionLabels: []string{"1", "2", "3", "4", "5"}, AllowedVariables: []string{"agent_name"}}
	if err := ValidateTemplate(in); err != nil {
		t.Fatal(err)
	}
	got, err := Render(in.Message, map[string]string{"agent_name": "A"})
	if err != nil || got != "Hi A" {
		t.Fatalf("Render=%q,%v", got, err)
	}
	if _, err = Render("{{unsafe}}", nil); err == nil {
		t.Fatal("unsafe variable accepted")
	}
}
func TestRespondCreatesAndChangesResponse(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, _ := New(db, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	token := "abc"
	hash := hashToken(token)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT t.survey_id").WithArgs(hash).WillReturnRows(sqlmock.NewRows([]string{"survey_id", "score", "expires_at", "status", "recipient", "channel", "post"}).AddRow(7, 4, now.Add(time.Hour), "sent", "user", "chan", "post"))
	mock.ExpectQuery("SELECT response_changes_enabled").WillReturnRows(sqlmock.NewRows([]string{"response_changes_enabled"}).AddRow(true))
	mock.ExpectQuery("SELECT id,current_score").WithArgs(int64(7), "user").WillReturnError(driver.ErrBadConn)
	// Non-NoRows errors must abort.
	if _, err = s.Respond(context.Background(), InteractiveRequest{Token: token, MattermostUserID: "user", ChannelID: "chan", PostID: "post", OccurredAt: now}); err == nil {
		t.Fatal("expected query error")
	}
}
func TestUpdateCampaignRejectsImmutableState(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	s, _ := New(db, nil)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status,jsonb_build_object").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"status", "before"}).AddRow("sending", []byte(`{}`)))
	mock.ExpectRollback()
	_, err := s.UpdateCampaign(context.Background(), 2, CampaignInput{Name: "Monthly", TemplateVersionID: 1, TargetMode: "selected_channels", Locale: "fa", AudienceRules: map[string]any{}}, 1)
	if err != ErrConflict {
		t.Fatalf("err=%v", err)
	}
}

func TestTransitionCampaignRejectsInvalidState(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	s, _ := New(db, nil)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM survey_campaigns WHERE id=$1 FOR UPDATE`)).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("completed"))
	mock.ExpectRollback()
	if _, err := s.TransitionCampaign(context.Background(), 2, "sending", 1); err != ErrInvalidTransition {
		t.Fatalf("err=%v", err)
	}
}
func TestSettingsValidation(t *testing.T) {
	if validateSettings(Settings{LowScoreThreshold: 4, SatisfiedScoreThreshold: 4}) == nil {
		t.Fatal("expected threshold error")
	}
	if validateSettings(Settings{LowScoreThreshold: 2, SatisfiedScoreThreshold: 4, ConversationExpiryHours: 72, CampaignExpiryDays: 7, DeliveryBatchSize: 10, DeliveryRatePerMinute: 10}) != nil {
		t.Fatal("valid settings rejected")
	}
}
