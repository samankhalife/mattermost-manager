package mattermost

import (
	"context"
	"fmt"
)

// VisibleChannel is a channel currently visible to the configured Mattermost
// account. Visibility is determined by Mattermost and therefore includes both
// public and private channels to which that account currently belongs.
type VisibleChannel struct {
	Team    Team
	Channel Channel
}

// ChannelDiscovery exposes only read-only endpoints used to determine which
// channels the configured Mattermost account can consume.
type ChannelDiscovery interface {
	ListMyTeams(context.Context, int, int) ([]Team, error)
	ListMyTeamChannels(context.Context, string, int, int) ([]Channel, error)
}

const discoveryPageSize = 200

// DiscoverVisibleChannels reads every team and channel visible to the current
// Mattermost account. The /users/me endpoints intentionally model current
// membership, rather than all channels in a team, so private channels are only
// returned when the account is a member.
func DiscoverVisibleChannels(ctx context.Context, client ChannelDiscovery) ([]VisibleChannel, error) {
	var result []VisibleChannel
	for teamPage := 0; ; teamPage++ {
		teams, err := client.ListMyTeams(ctx, teamPage, discoveryPageSize)
		if err != nil {
			return nil, fmt.Errorf("list visible Mattermost teams page %d: %w", teamPage, err)
		}
		for _, team := range teams {
			for channelPage := 0; ; channelPage++ {
				channels, err := client.ListMyTeamChannels(ctx, team.ID, channelPage, discoveryPageSize)
				if err != nil {
					return nil, fmt.Errorf("list visible Mattermost channels for team %q page %d: %w", team.ID, channelPage, err)
				}
				for _, channel := range channels {
					result = append(result, VisibleChannel{Team: team, Channel: channel})
				}
				if len(channels) < discoveryPageSize {
					break
				}
			}
		}
		if len(teams) < discoveryPageSize {
			break
		}
	}
	return result, nil
}
