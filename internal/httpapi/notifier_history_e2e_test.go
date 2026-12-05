package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

func TestNotifierHistoryReturnsCompleteChronologicalAuditTimeline(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	startedAt := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	columns := []string{
		"id", "action", "agent_id", "agent_name", "subject_id", "subject_name",
		"previous_agent_id", "previous_agent_name", "product_id", "product", "tag_id", "tag",
		"previous_product_id", "previous_product", "previous_tag_id", "previous_tag",
		"notes", "new_notes", "changes", "created_at", "edited_at", "deleted_at",
	}
	rows := sqlmock.NewRows(columns).
		AddRow(1, "acknowledged", 1, "Lead", nil, nil, nil, nil, 10, "Core", 20, "Question", nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(time.Minute), nil, nil).
		AddRow(2, "assigned", 1, "Lead", 2, "Agent A", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(2*time.Minute), nil, nil).
		AddRow(3, "assigned", 1, "Lead", 3, "Agent B", 2, "Agent A", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(3*time.Minute), nil, nil).
		AddRow(4, "unassigned", 1, "Lead", nil, nil, 3, "Agent B", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(4*time.Minute), nil, nil).
		AddRow(5, "product_tag_changed", 1, "Lead", nil, nil, nil, nil, 11, "Cloud", 21, "Incident", 10, "Core", 20, "Question", nil, nil, []byte("{}"), startedAt.Add(5*time.Minute), nil, nil).
		AddRow(6, "commented", 1, "Lead", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "first note", nil, []byte("{}"), startedAt.Add(6*time.Minute), startedAt.Add(7*time.Minute), nil).
		AddRow(-1, "note_edited", 1, "Lead", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "first note", "updated note", []byte("{}"), startedAt.Add(7*time.Minute), nil, nil).
		AddRow(-2, "commented_deleted", 1, "Lead", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "updated note", nil, []byte("{}"), startedAt.Add(8*time.Minute), nil, nil).
		AddRow(7, "closed", 2, "Agent A", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "/end", nil, []byte("{}"), startedAt.Add(9*time.Minute), nil, nil).
		AddRow(8, "archived", 1, "Lead", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(10*time.Minute), nil, nil).
		AddRow(9, "unarchived", 1, "Lead", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, []byte("{}"), startedAt.Add(11*time.Minute), nil, nil)

	mock.ExpectQuery("SELECT EXISTS").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery("SELECT posted_at").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"posted_at"}).AddRow(startedAt))
	mock.ExpectQuery("SELECT l\\.id,l\\.action").WithArgs(int64(42)).WillReturnRows(rows)

	principal := auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"operations.notifier.manage": {}}}
	response := noteRequest(t, db, principal, http.MethodGet, "/api/v1/notifier/42/history", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}

	var payload struct {
		Data []struct {
			Action              string  `json:"action"`
			ActorName           string  `json:"actor_name"`
			SubjectName         string  `json:"subject_name"`
			PreviousAgentName   string  `json:"previous_agent_name"`
			ProductName         string  `json:"product_name"`
			PreviousProductName string  `json:"previous_product_name"`
			TagName             string  `json:"tag_name"`
			PreviousTagName     string  `json:"previous_tag_name"`
			Notes               string  `json:"notes"`
			NewNotes            *string `json:"new_notes"`
			CreatedAt           string  `json:"created_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	wantActions := []string{"started", "acknowledged", "assigned", "assigned", "unassigned", "product_tag_changed", "commented", "note_edited", "commented_deleted", "closed", "archived", "unarchived"}
	if len(payload.Data) != len(wantActions) {
		t.Fatalf("actions=%v", payload.Data)
	}
	for index, action := range wantActions {
		if payload.Data[index].Action != action {
			t.Fatalf("action[%d]=%q want %q", index, payload.Data[index].Action, action)
		}
		if index > 0 && payload.Data[index].CreatedAt < payload.Data[index-1].CreatedAt {
			t.Fatalf("timeline is not chronological at %d", index)
		}
	}
	if got := payload.Data[3]; got.ActorName != "Lead" || got.PreviousAgentName != "Agent A" || got.SubjectName != "Agent B" {
		t.Fatalf("reassignment metadata=%+v", got)
	}
	if got := payload.Data[5]; got.PreviousProductName != "Core" || got.ProductName != "Cloud" || got.PreviousTagName != "Question" || got.TagName != "Incident" {
		t.Fatalf("product/tag metadata=%+v", got)
	}
	if got := payload.Data[7]; got.Notes != "first note" || got.NewNotes == nil || *got.NewNotes != "updated note" {
		t.Fatalf("note edit metadata=%+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
