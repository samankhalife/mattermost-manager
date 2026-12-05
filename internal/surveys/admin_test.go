package surveys

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPagedResultCalculatesResponseMetadata(t *testing.T) {
	result := pagedResult([]int{1, 2}, 41, Page{Page: 2, PerPage: 20})
	if result.Page != 2 || result.PerPage != 20 || result.Total != 41 || result.TotalPages != 3 || !result.HasMore {
		t.Fatalf("pagedResult() = %+v", result)
	}
}

func TestNormalizePageBoundsPerPage(t *testing.T) {
	page := normalizePage(Page{Page: 0, PerPage: 5000})
	if page.Page != 1 || page.PerPage != 200 {
		t.Fatalf("normalizePage() = %+v", page)
	}
}

func TestResponseWhereIncludesReportFilters(t *testing.T) {
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(7 * 24 * time.Hour)
	where, args := responseWhere(ResponseFilter{CampaignID: 7, SurveyType: ConversationCSAT, ResolverID: 3, TeamID: 4, ChannelID: 5, Score: 2, Search: "customer", From: &from, To: &to})
	for _, fragment := range []string{"s.campaign_id=$1", "s.survey_type=$2", "s.resolver_agent_id=$3", "t.id=$4", "ch.id=$5", "r.current_score=$6", "r.last_submitted_at >= $7", "r.last_submitted_at < $8", "ILIKE $9"} {
		if !strings.Contains(where, fragment) {
			t.Fatalf("responseWhere() = %q, missing %q", where, fragment)
		}
	}
	if len(args) != 9 || args[8] != "%customer%" {
		t.Fatalf("responseWhere args = %#v", args)
	}
}

func TestListResponsesFiltersBySurveyType(t *testing.T) {
	for _, test := range []struct {
		name       string
		surveyType SurveyType
	}{
		{name: "general campaign", surveyType: GeneralCampaign},
		{name: "conversation CSAT", surveyType: ConversationCSAT},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM survey_responses r JOIN surveys s ON s.id=r.survey_id LEFT JOIN survey_campaigns c ON c.id=s.campaign_id LEFT JOIN channel_notifications n ON n.id=s.notification_id LEFT JOIN customers cu ON cu.mattermost_user_id=r.mattermost_user_id LEFT JOIN mattermost_teams t ON t.mattermost_team_id=s.mattermost_team_id LEFT JOIN mattermost_channels ch ON ch.mattermost_channel_id=s.mattermost_channel_id LEFT JOIN agents a ON a.id=s.resolver_agent_id WHERE s.survey_type=$1`)).
				WithArgs(test.surveyType).
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectQuery(regexp.QuoteMeta(`SELECT r.id,r.survey_id,s.survey_type,COALESCE(c.name,''),COALESCE('Conversation #'||s.notification_id::text,''),r.mattermost_user_id,COALESCE(cu.name,n.sender_name,n.sender_username,r.mattermost_user_id),COALESCE(t.display_name,t.name,n.team_name,''),COALESCE(ch.display_name,ch.name,n.channel_name,''),COALESCE(a.name,''),r.current_score,r.revision_count,r.first_submitted_at,r.last_submitted_at FROM survey_responses r JOIN surveys s ON s.id=r.survey_id LEFT JOIN survey_campaigns c ON c.id=s.campaign_id LEFT JOIN channel_notifications n ON n.id=s.notification_id LEFT JOIN customers cu ON cu.mattermost_user_id=r.mattermost_user_id LEFT JOIN mattermost_teams t ON t.mattermost_team_id=s.mattermost_team_id LEFT JOIN mattermost_channels ch ON ch.mattermost_channel_id=s.mattermost_channel_id LEFT JOIN agents a ON a.id=s.resolver_agent_id WHERE s.survey_type=$1 ORDER BY r.last_submitted_at DESC,r.id DESC LIMIT $2 OFFSET $3`)).
				WithArgs(test.surveyType, 20, 0).
				WillReturnRows(sqlmock.NewRows([]string{"id", "survey_id", "survey_type", "campaign_name", "conversation", "mattermost_user_id", "user", "team", "channel", "resolver", "current_score", "revision_count", "first_submitted_at", "last_submitted_at"}))

			result, err := (&Service{DB: db}).ListResponses(context.Background(), 0, test.surveyType, Page{Page: 1, PerPage: 20})
			if err != nil {
				t.Fatal(err)
			}
			if result.Total != 0 || len(result.Data) != 0 {
				t.Fatalf("unexpected result: %+v", result)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
