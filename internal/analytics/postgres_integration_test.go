package analytics

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/samankhalife/mattermost-manager/internal/migrations"
)

func openAnalyticsPostgres(t *testing.T) (*sql.DB, context.Context) {
	t.Helper()
	dsn := os.Getenv("ANALYTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ANALYTICS_TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := migrations.RunMode(ctx, db, migrations.Fresh); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return db, ctx
}

func TestRefreshFactsRebuildsMutableConversation(t *testing.T) {
	db, ctx := openAnalyticsPostgres(t)
	defer db.Close()

	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO agents(id,name,email,password,status,mattermost_user_id,created_at,updated_at) VALUES(1,'Agent A','a@example.com','x','active','agent-mm',$1,$1)`, now)
	mustExec(`INSERT INTO channel_notifications(id,mattermost_post_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,message,posted_at,created_at,updated_at) VALUES(1,'root-1','channel-1','team-1','customer-mm','help',$1,$1,$1)`, now)
	mustExec(`INSERT INTO mattermost_events(idempotency_key,event_type,mattermost_post_id,mattermost_channel_id,status,succeeded_at,raw_event,created_at,updated_at) VALUES('event-root','posted','root-1','channel-1','succeeded',$1,'{}',$1,$1)`, now)
	mustExec(`INSERT INTO notifier_messages(mattermost_post_id,last_mattermost_event_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,sender_username,root_post_id,message,raw_post,create_at_ms,received_at,created_at,updated_at) SELECT 'root-1',id,'channel-1','team-1','customer-mm','customer',NULL,'help','{}',$2,$1,$1,$1 FROM mattermost_events WHERE idempotency_key='event-root'`, now, now.UnixMilli())

	service, _ := New(db)
	next, processed, err := service.RefreshFacts(ctx, 0, 100)
	if err != nil || next != 1 || processed != 1 {
		t.Fatalf("initial refresh next=%d processed=%d err=%v", next, processed, err)
	}

	repliedAt := now.Add(5 * time.Minute)
	mustExec(`INSERT INTO mattermost_events(idempotency_key,event_type,mattermost_post_id,mattermost_channel_id,status,succeeded_at,raw_event,created_at,updated_at) VALUES('event-reply','posted','reply-1','channel-1','succeeded',$1,'{}',$1,$1)`, repliedAt)
	mustExec(`INSERT INTO notifier_messages(mattermost_post_id,last_mattermost_event_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,sender_username,root_post_id,message,raw_post,create_at_ms,received_at,created_at,updated_at) SELECT 'reply-1',id,'channel-1','team-1','agent-mm','agent','root-1','reply','{}',$2,$1,$1,$1 FROM mattermost_events WHERE idempotency_key='event-reply'`, repliedAt, repliedAt.UnixMilli())

	next, processed, err = service.RefreshFacts(ctx, next, 100)
	if err != nil || next != 1 || processed != 1 {
		t.Fatalf("reply refresh next=%d processed=%d err=%v", next, processed, err)
	}
	var agentMessages int
	var firstReply sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT agent_message_count,first_agent_reply_at FROM analytics_conversation_facts WHERE notification_id=1`).Scan(&agentMessages, &firstReply); err != nil {
		t.Fatal(err)
	}
	if agentMessages != 1 || !firstReply.Valid || !firstReply.Time.Equal(repliedAt) {
		t.Fatalf("reply fact agent_messages=%d first_reply=%v", agentMessages, firstReply)
	}

	closedAt := now.Add(10 * time.Minute)
	mustExec(`UPDATE channel_notifications SET closed_at=$1,closed_by_agent_id=1,updated_at=$1 WHERE id=1`, closedAt)
	next, processed, err = service.RefreshFacts(ctx, next, 100)
	if err != nil || next != 1 || processed != 1 {
		t.Fatalf("close refresh next=%d processed=%d err=%v", next, processed, err)
	}
	var resolved bool
	var resolutionSeconds sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT is_resolved,resolution_seconds FROM analytics_conversation_facts WHERE notification_id=1`).Scan(&resolved, &resolutionSeconds); err != nil {
		t.Fatal(err)
	}
	if !resolved || !resolutionSeconds.Valid || resolutionSeconds.Int64 != 600 {
		t.Fatalf("close fact resolved=%v resolution_seconds=%v", resolved, resolutionSeconds)
	}
}

func TestOperationsPostgresLifecycle(t *testing.T) {
	db, ctx := openAnalyticsPostgres(t)
	defer db.Close()

	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO agents(id,name,email,password,status,created_at,updated_at) VALUES(1,'Agent A','a@example.com','x','active',$1,$1)`, now)
	mustExec(`INSERT INTO mattermost_teams(id,name,display_name,mattermost_team_id,visibility,is_active,sync_status,members_count,created_at,updated_at) VALUES(1,'support','Support','team-1','public',TRUE,'active',10,$1,$1)`, now)
	mustExec(`INSERT INTO mattermost_channels(id,name,display_name,mattermost_channel_id,mattermost_team_id,visibility,is_active,sync_status,created_at,updated_at) VALUES(1,'help','Help','channel-1',1,'public',TRUE,'active',$1,$1)`, now)
	mustExec(`INSERT INTO channel_notifications(id,mattermost_post_id,mattermost_channel_id,mattermost_team_id,mattermost_user_id,message,posted_at,created_at,updated_at) VALUES
	 (1,'post-1','channel-1','team-1','user-1','resolved',$1,$1,$1),
	 (2,'post-2','channel-1','team-1','user-2','incident',$2,$2,$2),
	 (3,'post-3','channel-1','team-1','user-3','unanswered',$3,$3,$3),
	 (4,'post-4','channel-1','team-1','user-4','previous',$4,$4,$4)`, now.Add(-72*time.Hour), now.Add(-24*time.Hour), now.Add(-12*time.Hour), now.Add(-40*24*time.Hour))
	mustExec(`INSERT INTO analytics_conversation_facts(notification_id,root_post_id,customer_user_id,customer_username,team_id,team_name,channel_id,channel_name,opened_at,first_customer_message_at,first_agent_reply_at,first_reply_agent_id,first_reply_seconds,resolved_at,resolver_agent_id,resolution_seconds,current_owner_agent_id,first_owner_agent_id,is_resolved,is_archived,is_incident,workflow_status,first_reply_sla_breached,resolution_sla_breached,created_at,updated_at) VALUES
	 (1,'post-1','user-1','customer1','team-1','Support','channel-1','Help',$1,$1,$2,1,600,$3,1,7200,1,1,TRUE,FALSE,FALSE,'active',FALSE,FALSE,$1,$3),
	 (2,'post-2','user-2','customer2','team-1','Support','channel-1','Help',$4,$4,NULL,NULL,NULL,NULL,NULL,NULL,1,1,FALSE,FALSE,TRUE,'incident',TRUE,FALSE,$4,$4),
	 (3,'post-3','user-3','customer3','team-1','Support','channel-1','Help',$5,$5,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,FALSE,FALSE,FALSE,'waiting',TRUE,FALSE,$5,$5),
	 (4,'post-4','user-4','customer4','team-1','Support','channel-1','Help',$6,$6,$7,1,1200,$8,1,3600,1,1,TRUE,FALSE,FALSE,'active',TRUE,FALSE,$6,$8)`,
		now.Add(-72*time.Hour), now.Add(-71*time.Hour-50*time.Minute), now.Add(-48*time.Hour), now.Add(-24*time.Hour), now.Add(-12*time.Hour), now.Add(-40*24*time.Hour), now.Add(-40*24*time.Hour+20*time.Minute), now.Add(-39*24*time.Hour))
	mustExec(`INSERT INTO analytics_refresh_state(singleton,data_through,last_succeeded_at) VALUES(TRUE,$1,$1) ON CONFLICT(singleton) DO UPDATE SET data_through=EXCLUDED.data_through,last_succeeded_at=EXCLUDED.last_succeeded_at`, now.Add(-time.Hour))
	mustExec(`INSERT INTO csat_surveys(id,notification_id,customer_user_id,team_id,channel_id,resolver_agent_id,issued_at,expires_at,status,created_at,updated_at) VALUES(1,1,'user-1','team-1','channel-1',1,$1,$2,'responded',$1,$1)`, now.Add(-36*time.Hour), now.Add(36*time.Hour))
	mustExec(`INSERT INTO csat_responses(survey_id,score,submitted_at,created_at) VALUES(1,4,$1,$1)`, now.Add(-24*time.Hour))

	service, _ := New(db)
	service.Now = func() time.Time { return now }
	filter := Filter{Preset: PresetCustom, From: now.Add(-7 * 24 * time.Hour), To: now, Timezone: "UTC", Scope: ScopeTotal, Compare: true}
	summary, err := service.OperationsSummary(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Open.Current != 2 || summary.Resolved.Current != 1 || !summary.FirstReplyAverageSeconds.Available || summary.FirstReplyAverageSeconds.Current != 600 {
		t.Fatalf("summary=%+v", summary)
	}
	points, _, err := service.OperationsTimeseries(ctx, filter)
	if err != nil || len(points) != 7 {
		t.Fatalf("timeseries len=%d err=%v", len(points), err)
	}
	attention, _, err := service.Attention(ctx, filter, 10)
	if err != nil || len(attention) != 2 || attention[0].Reason != "incident" {
		t.Fatalf("attention=%+v err=%v", attention, err)
	}
	breakdown, _, err := service.Breakdown(ctx, filter, ScopeTeam, 1, 10, 0)
	if err != nil || len(breakdown) != 1 || breakdown[0].Name != "Support" {
		t.Fatalf("breakdown=%+v err=%v", breakdown, err)
	}
	csat, err := service.CSATSummary(ctx, filter)
	if err != nil || !csat.Configured || csat.Responses != 1 || csat.Distribution[4] != 1 {
		t.Fatalf("csat=%+v err=%v", csat, err)
	}
}
