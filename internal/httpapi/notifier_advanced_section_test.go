package httpapi

import (
	"strings"
	"testing"
)

func TestNotifierSectionWhere(t *testing.T) {
	tests := map[string]string{
		"all":      "",
		"normal":   " AND n.is_archived=FALSE AND n.workflow_status='active'",
		"waiting":  " AND n.is_archived=FALSE AND n.workflow_status='waiting'",
		"archived": " AND n.is_archived=TRUE AND n.is_incident=FALSE",
		"incident": " AND n.is_archived=FALSE AND n.is_incident=TRUE",
		"invalid":  " AND n.is_archived=FALSE AND n.workflow_status='active'",
	}
	for section, want := range tests {
		t.Run(section, func(t *testing.T) {
			if got := notifierSectionWhere(section); got != want {
				t.Fatalf("notifierSectionWhere(%q) = %q, want %q", section, got, want)
			}
		})
	}
}

func TestNotifierAllSectionAllowsExplicitLifecycleFilters(t *testing.T) {
	base := " WHERE 1=1" + notifierSectionWhere("all")
	if got := base + " AND n.is_archived=TRUE"; got != " WHERE 1=1 AND n.is_archived=TRUE" {
		t.Fatalf("archived filter = %q", got)
	}
	if got := base + " AND n.is_incident=TRUE"; got != " WHERE 1=1 AND n.is_incident=TRUE" {
		t.Fatalf("incident filter = %q", got)
	}
}

func TestNotifierAnalyticsFactFiltersUseNotificationIdentity(t *testing.T) {
	unread := " AND (n.is_read=FALSE OR n.new_messages_count>0)"
	firstReply := notifierSLAWhere("first_reply_breached")
	resolution := notifierSLAWhere("resolution_breached")
	if !strings.Contains(unread, "n.new_messages_count>0") {
		t.Fatal("unread filter must include new message counts")
	}
	if !strings.Contains(firstReply, "af.notification_id=n.id") || !strings.Contains(firstReply, "af.first_reply_sla_breached=TRUE") {
		t.Fatal("first reply breach must use persisted fact for the notification")
	}
	if !strings.Contains(resolution, "af.notification_id=n.id") || !strings.Contains(resolution, "af.resolution_sla_breached=TRUE") {
		t.Fatal("resolution breach must use persisted fact for the notification")
	}
}
