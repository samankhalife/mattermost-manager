package incidents

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestDetailIncidentTitleSkipsGlobalStatusAndTimelineHeadings(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><html><body>
		<header><h1>Operational</h1></header>
		<main>
			<h2>11/6/2026</h2>
			<section>
				<h2>External reachability degradation for prefix 185.194.188.0/22 - Goethe DC</h2>
				<article x-data="{ timestamp: true }"><h3>Fixed</h3><time datetime="2026-11-07T23:07:43Z"></time><div class="prose-sm">Resolved.</div></article>
				<article x-data="{ timestamp: true }"><h3>Reported</h3><time datetime="2026-11-06T17:00:00Z"></time><div class="prose-sm">Investigating.</div></article>
			</section>
		</main>
	</body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	const want = "External reachability degradation for prefix 185.194.188.0/22 - Goethe DC"
	if got := detailIncidentTitle(root); got != want {
		t.Fatalf("detailIncidentTitle() = %q, want %q", got, want)
	}
	if got := incidentTitle("Operational", want); got != want {
		t.Fatalf("incidentTitle() = %q, want list fallback %q", got, want)
	}
}

func TestIncidentTitlePreservesSpecificDetailTitle(t *testing.T) {
	const detail = "Specific detail title"
	if got := incidentTitle(detail, "List title"); got != detail {
		t.Fatalf("incidentTitle() = %q, want %q", got, detail)
	}
}

func TestDiscardSyntheticInitialResolved(t *testing.T) {
	startedAt := time.Date(2026, 10, 25, 6, 21, 0, 0, time.UTC)
	updates := []ExternalUpdate{
		{Status: "resolved", Message: "Header status", PublishedAt: startedAt},
		{Status: "investigating", Message: "We are investigating", PublishedAt: startedAt},
		{Status: "resolved", Message: "Service restored", PublishedAt: startedAt.Add(6 * time.Hour)},
	}

	filtered := discardSyntheticInitialResolved(updates)

	if len(filtered) != 2 {
		t.Fatalf("expected synthetic update to be removed, got %+v", filtered)
	}
	if filtered[0].Status != "investigating" || filtered[1].Message != "Service restored" {
		t.Fatalf("unexpected filtered updates: %+v", filtered)
	}
}

func TestDiscardSyntheticInitialResolvedPreservesLegitimateUpdates(t *testing.T) {
	startedAt := time.Date(2026, 10, 25, 6, 21, 0, 0, time.UTC)
	tests := []struct {
		name    string
		updates []ExternalUpdate
	}{
		{
			name: "resolved is the only initial event",
			updates: []ExternalUpdate{
				{Status: "resolved", Message: "Service restored", PublishedAt: startedAt},
			},
		},
		{
			name: "resolved events have distinct timestamps",
			updates: []ExternalUpdate{
				{Status: "resolved", Message: "First resolution", PublishedAt: startedAt},
				{Status: "investigating", Message: "New investigation", PublishedAt: startedAt.Add(time.Hour)},
			},
		},
		{
			name: "initial event is not resolved",
			updates: []ExternalUpdate{
				{Status: "investigating", Message: "We are investigating", PublishedAt: startedAt},
				{Status: "resolved", Message: "Service restored", PublishedAt: startedAt.Add(time.Hour)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filtered := discardSyntheticInitialResolved(tt.updates)
			if len(filtered) != len(tt.updates) {
				t.Fatalf("expected all legitimate updates to remain, got %+v", filtered)
			}
		})
	}
}
