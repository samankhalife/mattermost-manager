package mattermost

import (
	"context"
	"fmt"
	"testing"
)

type discoveryStub struct {
	teams    map[int][]Team
	channels map[string]map[int][]Channel
	err      error
	calls    []string
}

func (s *discoveryStub) ListMyTeams(_ context.Context, page, perPage int) ([]Team, error) {
	s.calls = append(s.calls, fmt.Sprintf("teams/%d/%d", page, perPage))
	if s.err != nil {
		return nil, s.err
	}
	return s.teams[page], nil
}

func (s *discoveryStub) ListMyTeamChannels(_ context.Context, teamID string, page, perPage int) ([]Channel, error) {
	s.calls = append(s.calls, fmt.Sprintf("channels/%s/%d/%d", teamID, page, perPage))
	if s.err != nil {
		return nil, s.err
	}
	return s.channels[teamID][page], nil
}

func TestDiscoverVisibleChannelsPaginatesTeamsAndChannels(t *testing.T) {
	teams := make([]Team, 200)
	channels := map[string]map[int][]Channel{}
	for i := range teams {
		teams[i] = Team{ID: fmt.Sprintf("t%d", i)}
		channels[teams[i].ID] = map[int][]Channel{0: {{ID: fmt.Sprintf("c%d", i), TeamID: teams[i].ID}}}
	}
	stub := &discoveryStub{
		teams:    map[int][]Team{0: teams, 1: {{ID: "t-last"}}},
		channels: channels,
	}
	stub.channels["t-last"] = map[int][]Channel{0: make([]Channel, 200), 1: {{ID: "private", TeamID: "t-last", Type: "P"}}}
	for i := range stub.channels["t-last"][0] {
		stub.channels["t-last"][0][i] = Channel{ID: fmt.Sprintf("last-%d", i), TeamID: "t-last"}
	}

	visible, err := DiscoverVisibleChannels(context.Background(), stub)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(visible), 401; got != want {
		t.Fatalf("visible channels = %d, want %d", got, want)
	}
	if visible[len(visible)-1].Channel.ID != "private" || visible[len(visible)-1].Channel.Type != "P" {
		t.Fatalf("last visible channel = %+v", visible[len(visible)-1].Channel)
	}
	for _, want := range []string{"teams/0/200", "teams/1/200", "channels/t-last/0/200", "channels/t-last/1/200"} {
		found := false
		for _, got := range stub.calls {
			found = found || got == want
		}
		if !found {
			t.Errorf("missing call %q in %v", want, stub.calls)
		}
	}
}

func TestDiscoverVisibleChannelsIncludesActionableError(t *testing.T) {
	stub := &discoveryStub{err: fmt.Errorf("denied")}
	_, err := DiscoverVisibleChannels(context.Background(), stub)
	if err == nil || err.Error() != "list visible Mattermost teams page 0: denied" {
		t.Fatalf("error = %v", err)
	}
}
