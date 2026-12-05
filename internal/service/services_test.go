package service

import (
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"testing"
)

func TestSanitizedMattermostName(t *testing.T) {
	if got := mattermost.SanitizeName("Tier 1 / Support"); got != "tier-1-support" {
		t.Fatalf("got %q", got)
	}
}
func TestTagColor(t *testing.T) {
	if got := tagColor("QC"); got != "#06B6D4" {
		t.Fatalf("got %s", got)
	}
	if got := tagColor("other"); got != "#6B7280" {
		t.Fatalf("got %s", got)
	}
}
