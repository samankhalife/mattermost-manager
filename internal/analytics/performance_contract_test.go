package analytics

import (
	"strings"
	"testing"
)

func TestPerformanceLifecycleContract(t *testing.T) {
	if got := performanceLifecycle(LifecycleCurrent); got != "e.notification_is_archived=FALSE" {
		t.Fatalf("current lifecycle=%q", got)
	}
	if got := performanceLifecycle(LifecycleArchived); !strings.Contains(got, "e.archive_at >= $2") {
		t.Fatalf("archived lifecycle=%q", got)
	}
	if got := performanceLifecycle(LifecycleAll); !strings.Contains(got, "e.notification_is_archived=FALSE") || !strings.Contains(got, "e.archive_at") {
		t.Fatalf("all lifecycle=%q", got)
	}
}

func TestPerformanceScopeUsesCurrentNotificationIdentity(t *testing.T) {
	cases := []struct {
		scope Scope
		want  string
	}{
		{ScopeAgent, "n.assigned_to_agent_id"},
		{ScopeTeam, "n.mattermost_team_id"},
		{ScopeChannel, "n.mattermost_channel_id"},
		{ScopeUser, "n.mattermost_user_id"},
	}
	for _, tc := range cases {
		where, args := performanceScope(ResolvedFilter{Filter: Filter{Scope: tc.scope, ScopeID: "7"}}, 4)
		if !strings.Contains(where, tc.want) || len(args) != 1 || args[0] != "7" {
			t.Fatalf("scope %s where=%q args=%#v", tc.scope, where, args)
		}
	}
}
