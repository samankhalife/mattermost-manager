package broadcast

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func TestBroadcastJSONIncludesHistoryFields(t *testing.T) {
	createdAt := time.Date(2026, time.October, 22, 12, 41, 35, 0, time.UTC)
	updatedAt := createdAt.Add(time.Minute)
	value := Broadcast{
		ID:           7,
		ChannelName:  "off-topic",
		Title:        "Announcement",
		Message:      "Scheduled maintenance",
		Status:       "completed",
		TargetMode:   "all_teams",
		TargetCount:  4,
		TotalTeams:   4,
		SentCount:    3,
		SkippedCount: 0,
		FailedCount:  1,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"id":            float64(7),
		"channel_name":  "off-topic",
		"title":         "Announcement",
		"message":       "Scheduled maintenance",
		"status":        "completed",
		"target_mode":   "all_teams",
		"target_count":  float64(4),
		"total_teams":   float64(4),
		"sent_count":    float64(3),
		"skipped_count": float64(0),
		"failed_count":  float64(1),
		"created_at":    createdAt.Format(time.RFC3339),
		"updated_at":    updatedAt.Format(time.RFC3339),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Broadcast JSON = %#v, want %#v", got, want)
	}
}

func TestRetryFailedResetsDeliveryAndQueuesSnapshottedChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT team_id,channel_id,COALESCE(mattermost_channel_id,''),channel_name FROM go_broadcast_deliveries WHERE broadcast_id=$1 AND status=$2`)).WithArgs(int64(7), "failed").WillReturnRows(sqlmock.NewRows([]string{"team_id", "channel_id", "mattermost_channel_id", "channel_name"}).AddRow(2, 9, "remote-channel", "town-square"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE go_broadcast_deliveries SET status='pending',last_error=NULL,started_at=NULL,completed_at=NULL,updated_at=CURRENT_TIMESTAMP(6) WHERE broadcast_id=$1 AND status IN ('failed','skipped','sending') AND channel_id=$2`)).WithArgs(int64(7), int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_id,mattermost_channel_id,channel_name) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (broadcast_id,channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET mattermost_channel_id=EXCLUDED.mattermost_channel_id,channel_name=EXCLUDED.channel_name`)).WithArgs(int64(7), int64(2), int64(9), "remote-channel", "town-square").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	s := Service{DB: db, Queue: queue.New(db)}
	n, err := s.RetryFailed(context.Background(), 7)
	if err != nil || n != 1 {
		t.Fatalf("RetryFailed = %d, %v", n, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestReplayReopensSendingDeliveryAndQueuesSnapshottedChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT team_id,channel_id,COALESCE(mattermost_channel_id,''),channel_name FROM go_broadcast_deliveries WHERE broadcast_id=$1`)).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"team_id", "channel_id", "mattermost_channel_id", "channel_name"}).AddRow(3, 10, "remote-channel", "off-topic"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE go_broadcast_deliveries SET status='pending',last_error=NULL,started_at=NULL,completed_at=NULL,updated_at=CURRENT_TIMESTAMP(6) WHERE broadcast_id=$1 AND status IN ('failed','skipped','sending') AND channel_id=$2`)).WithArgs(int64(8), int64(10)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO go_broadcast_deliveries (broadcast_id,team_id,channel_id,mattermost_channel_id,channel_name) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (broadcast_id,channel_id) WHERE channel_id IS NOT NULL DO UPDATE SET mattermost_channel_id=EXCLUDED.mattermost_channel_id,channel_name=EXCLUDED.channel_name`)).WithArgs(int64(8), int64(3), int64(10), "remote-channel", "off-topic").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	s := Service{DB: db, Queue: queue.New(db)}
	n, err := s.Replay(context.Background(), 8)
	if err != nil || n != 1 {
		t.Fatalf("Replay = %d, %v", n, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestCreateAllTeamsTargetsCanonicalOffTopicChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := `SELECT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1 ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("off-topic").WillReturnRows(sqlmock.NewRows([]string{"id", "mattermost_team_id", "name", "mattermost_channel_id"}).AddRow(4, 2, "off-topic", "remote-4").AddRow(8, 3, "off-topic", "remote-8"))
	mock.ExpectQuery("INSERT INTO broadcasts").WithArgs(int64(3), "off-topic", nil, "hello", 2, TargetAllTeams, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11))
	for _, row := range []struct {
		channelID, teamID int64
		remote            string
	}{{4, 2, "remote-4"}, {8, 3, "remote-8"}} {
		mock.ExpectExec("INSERT INTO go_broadcast_deliveries").WithArgs(int64(11), row.teamID, row.channelID, row.remote, "off-topic").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectQuery("SELECT id,channel_name").WithArgs(int64(11)).WillReturnRows(sqlmock.NewRows([]string{"id", "channel_name", "title", "message", "total_teams", "sent_count", "skipped_count", "failed_count", "status", "target_mode", "created_at", "updated_at"}).AddRow(11, "off-topic", "", "hello", 2, 0, 0, 0, "queued", TargetAllTeams, time.Now(), time.Now()))
	s := Service{DB: db, Queue: queue.New(db)}
	_, queued, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetAllTeams, ChannelName: "off-topic", Message: "hello"})
	if err != nil || queued != 2 {
		t.Fatalf("CreateTargeted queued=%d err=%v", queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestCreateSelectedTeamsTargetsCanonicalOffTopicChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := `SELECT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1 AND c.mattermost_team_id IN ($2,$3) ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("off-topic", int64(2), int64(3)).WillReturnRows(sqlmock.NewRows([]string{"id", "mattermost_team_id", "name", "mattermost_channel_id"}).AddRow(4, 2, "off-topic", "remote-4").AddRow(8, 3, "off-topic", "remote-8"))
	mock.ExpectQuery("INSERT INTO broadcasts").WithArgs(int64(3), "off-topic", nil, "hello", 2, TargetTeams, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(12))
	for _, row := range []struct {
		channelID, teamID int64
		remote            string
	}{{4, 2, "remote-4"}, {8, 3, "remote-8"}} {
		mock.ExpectExec("INSERT INTO go_broadcast_deliveries").WithArgs(int64(12), row.teamID, row.channelID, row.remote, "off-topic").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectQuery("SELECT id,channel_name").WithArgs(int64(12)).WillReturnRows(sqlmock.NewRows([]string{"id", "channel_name", "title", "message", "total_teams", "sent_count", "skipped_count", "failed_count", "status", "target_mode", "created_at", "updated_at"}).AddRow(12, "off-topic", "", "hello", 2, 0, 0, 0, "queued", TargetTeams, time.Now(), time.Now()))
	s := Service{DB: db, Queue: queue.New(db)}
	_, queued, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetTeams, TeamIDs: []int64{2, 3}, ChannelName: "off-topic", Message: "hello"})
	if err != nil || queued != 2 {
		t.Fatalf("CreateTargeted queued=%d err=%v", queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestCreateProductTargetsDistinctTeamsWithSharedChannel(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := `SELECT DISTINCT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id JOIN mattermost_team_product tp ON tp.mattermost_team_id=t.id JOIN products p ON p.id=tp.product_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND p.is_active=TRUE AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1 AND tp.product_id IN ($2,$3) ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("off-topic", int64(2), int64(5)).WillReturnRows(sqlmock.NewRows([]string{"id", "mattermost_team_id", "name", "mattermost_channel_id"}).AddRow(4, 2, "off-topic", "remote-4").AddRow(8, 3, "off-topic", "remote-8"))
	mock.ExpectQuery("INSERT INTO broadcasts").WithArgs(int64(3), "off-topic", nil, "hello", 2, TargetProducts, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(13))
	for _, row := range []struct {
		channelID, teamID int64
		remote            string
	}{{4, 2, "remote-4"}, {8, 3, "remote-8"}} {
		mock.ExpectExec("INSERT INTO go_broadcast_deliveries").WithArgs(int64(13), row.teamID, row.channelID, row.remote, "off-topic").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectQuery("SELECT id,channel_name").WithArgs(int64(13)).WillReturnRows(sqlmock.NewRows([]string{"id", "channel_name", "title", "message", "total_teams", "sent_count", "skipped_count", "failed_count", "status", "target_mode", "created_at", "updated_at"}).AddRow(13, "off-topic", "", "hello", 2, 0, 0, 0, "queued", TargetProducts, time.Now(), time.Now()))
	s := Service{DB: db, Queue: queue.New(db)}
	_, queued, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetProducts, ProductIDs: []int64{2, 5, 2}, ChannelName: "off-topic", Message: "hello"})
	if err != nil || queued != 2 {
		t.Fatalf("CreateTargeted queued=%d err=%v", queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestCreateProductsRequiresProductAndChannel(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Service{DB: db}
	if _, _, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetProducts, ChannelName: "off-topic", Message: "hello"}); err == nil {
		t.Fatal("expected product validation error")
	}
	if _, _, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetProducts, ProductIDs: []int64{2}, Message: "hello"}); err == nil {
		t.Fatal("expected channel validation error")
	}
}

func TestCreateSelectedChannelsAllowsMultipleChannelsInTeamAndDeduplicates(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := `SELECT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.id IN ($1,$2) ORDER BY c.id LIMIT 1001`
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(int64(4), int64(5)).WillReturnRows(sqlmock.NewRows([]string{"id", "mattermost_team_id", "name", "mattermost_channel_id"}).AddRow(4, 2, "announcements", "remote-4").AddRow(5, 2, "general", "remote-5"))
	mock.ExpectQuery("INSERT INTO broadcasts").WithArgs(int64(3), "", nil, "hello", 2, TargetChannels, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11))
	for _, row := range []struct {
		id           int64
		name, remote string
	}{{4, "announcements", "remote-4"}, {5, "general", "remote-5"}} {
		mock.ExpectExec("INSERT INTO go_broadcast_deliveries").WithArgs(int64(11), int64(2), row.id, row.remote, row.name).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("INSERT INTO go_outbox_jobs").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectQuery("SELECT id,channel_name").WithArgs(int64(11)).WillReturnRows(sqlmock.NewRows([]string{"id", "channel_name", "title", "message", "total_teams", "sent_count", "skipped_count", "failed_count", "status", "target_mode", "created_at", "updated_at"}).AddRow(11, "", "", "hello", 2, 0, 0, 0, "queued", TargetChannels, time.Now(), time.Now()))
	s := Service{DB: db, Queue: queue.New(db)}
	_, queued, err := s.CreateTargeted(context.Background(), 3, CreateInput{TargetMode: TargetChannels, ChannelIDs: []int64{4, 5, 4}, Message: "hello"})
	if err != nil || queued != 2 {
		t.Fatalf("CreateTargeted queued=%d err=%v", queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}
