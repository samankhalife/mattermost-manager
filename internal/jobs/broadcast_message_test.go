package jobs

import "testing"

func TestRenderBroadcastMessageGeneralWithTitle(t *testing.T) {
	got := renderBroadcastMessage("general", "  Maintenance notice  ", "  Services restart tonight.  ")
	want := "## Maintenance notice\n\nServices restart tonight."
	if got != want {
		t.Fatalf("renderBroadcastMessage() = %q, want %q", got, want)
	}
}

func TestRenderBroadcastMessageGeneralWithoutTitle(t *testing.T) {
	got := renderBroadcastMessage("general", "   ", "  Services restart tonight.  ")
	want := "Services restart tonight."
	if got != want {
		t.Fatalf("renderBroadcastMessage() = %q, want %q", got, want)
	}
}

func TestRenderBroadcastMessageDoesNotPrependIncidentTitles(t *testing.T) {
	message := "### New Update\n\nIncident status changed."
	for _, kind := range []string{"incident", "incident_update", "incident_custom_update"} {
		t.Run(kind, func(t *testing.T) {
			got := renderBroadcastMessage(kind, "Stored incident title", "  "+message+"  ")
			if got != message {
				t.Fatalf("renderBroadcastMessage() = %q, want %q", got, message)
			}
		})
	}
}
