package httpapi

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/service"
)

// ChannelIngestionAdapter exposes the application ingestion selection service
// through the HTTP-specific pagination/filter contract.
type ChannelIngestionAdapter struct {
	Selection *service.IngestionSelectionService
	Channels  repository.IngestionChannelRepository
	Discovery mattermost.ChannelDiscovery
}

// Catalog joins live Mattermost visibility with persisted selection state before paginating the operator view.
func (a *ChannelIngestionAdapter) Catalog(ctx context.Context, query ChannelIngestionCatalogQuery) (ChannelIngestionCatalog, error) {
	visible, err := mattermost.DiscoverVisibleChannels(ctx, a.Discovery)
	if err != nil {
		return ChannelIngestionCatalog{}, err
	}
	selections, err := a.Channels.ListIngestionChannels(ctx)
	if err != nil {
		return ChannelIngestionCatalog{}, err
	}
	selected := make(map[string]repository.IngestionChannel, len(selections))
	for _, item := range selections {
		selected[item.MattermostChannelID] = item
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	team := strings.TrimSpace(query.Team)
	visibilityFilter := strings.TrimSpace(query.Visibility)
	membership := strings.TrimSpace(query.Membership)
	items := make([]ChannelIngestionChannel, 0, len(visible))
	for _, item := range visible {
		if team != "" && item.Team.ID != team {
			continue
		}
		visibility, visibilityErr := mattermost.ChannelVisibilityFromType(item.Channel.Type)
		if visibilityErr != nil {
			return ChannelIngestionCatalog{}, visibilityErr
		}
		if visibilityFilter != "" && visibility != visibilityFilter {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(item.Channel.Name), search) && !strings.Contains(strings.ToLower(item.Channel.DisplayName), search) && !strings.Contains(strings.ToLower(item.Team.DisplayName), search) {
			continue
		}
		state, ok := selected[item.Channel.ID]
		memberState := repository.IngestionMembershipMember
		if ok && state.MembershipStatus != "" {
			memberState = state.MembershipStatus
		}
		if membership != "" && memberState != membership {
			continue
		}
		row := ChannelIngestionChannel{ID: item.Channel.ID, Name: item.Channel.Name, DisplayName: item.Channel.DisplayName, TeamID: item.Team.ID, TeamName: item.Team.DisplayName, Visibility: visibility, Membership: memberState}
		if ok {
			row.Enabled = state.Enabled
			row.MembershipChecked = state.MembershipCheckedAt
			if state.MembershipError != nil {
				row.MembershipError = *state.MembershipError
			}
		}
		items = append(items, row)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].TeamName == items[j].TeamName {
			return items[i].DisplayName < items[j].DisplayName
		}
		return items[i].TeamName < items[j].TeamName
	})
	total := len(items)
	start := (query.Page - 1) * query.PerPage
	if start > total {
		start = total
	}
	end := start + query.PerPage
	if end > total {
		end = total
	}
	return ChannelIngestionCatalog{Channels: items[start:end], Total: total}, nil
}

// SetChannelEnabled delegates membership-sensitive changes to the selection service and returns the persisted result.
func (a *ChannelIngestionAdapter) SetChannelEnabled(ctx context.Context, channelID string, enabled bool) (ChannelIngestionChannel, error) {
	var err error
	if enabled {
		err = a.Selection.Enable(ctx, channelID)
	} else {
		err = a.Selection.Disable(ctx, channelID)
	}
	if errors.Is(err, repository.ErrNotFound) {
		return ChannelIngestionChannel{}, ErrChannelIngestionNotFound
	}
	if err != nil {
		return ChannelIngestionChannel{}, err
	}
	state, err := a.Channels.IngestionChannel(ctx, channelID)
	if err != nil {
		return ChannelIngestionChannel{}, err
	}
	result := ChannelIngestionChannel{ID: channelID, Enabled: state.Enabled, Membership: state.MembershipStatus, MembershipChecked: state.MembershipCheckedAt}
	if state.MembershipError != nil {
		result.MembershipError = *state.MembershipError
	}
	return result, nil
}

// Refresh uses the selection read path because listing performs the catalog reconciliation required by the HTTP API.
func (a *ChannelIngestionAdapter) Refresh(ctx context.Context) (ChannelIngestionRefresh, error) {
	if _, err := a.Selection.List(ctx); err != nil {
		return ChannelIngestionRefresh{}, err
	}
	return ChannelIngestionRefresh{RefreshedAt: time.Now().UTC()}, nil
}

// GlobalStatus reads the singleton operator state without triggering remote discovery.
func (a *ChannelIngestionAdapter) GlobalStatus(ctx context.Context) (any, error) {
	return a.Selection.GlobalStatus(ctx)
}

// SetGlobalEnabled changes the singleton operator switch.
func (a *ChannelIngestionAdapter) SetGlobalEnabled(ctx context.Context, enabled bool) (any, error) {
	status, err := a.Selection.SetGlobalEnabled(ctx, enabled)
	var prerequisite service.ErrIngestionPrerequisite
	if errors.As(err, &prerequisite) {
		return nil, ErrRealtimeIngestionPrerequisite{Message: prerequisite.Message}
	}
	return status, err
}

// Status exposes worker health and selection counts without leaking service-layer types into the API contract.
func (a *ChannelIngestionAdapter) Status(ctx context.Context) (ChannelIngestionStatus, error) {
	state, err := a.Selection.List(ctx)
	if err != nil {
		return ChannelIngestionStatus{}, err
	}
	selected := 0
	for _, channel := range state.Channels {
		if channel.Enabled {
			selected++
		}
	}
	data := map[string]any{"enabled": state.Global.Enabled, "connection_status": state.Global.ConnectionStatus, "activation_at": state.Global.ActivationAt, "connected_at": state.Global.ConnectedAt, "disconnected_at": state.Global.DisconnectedAt, "last_event_at": state.Global.LastEventAt, "last_error_at": state.Global.LastErrorAt, "last_error": state.Global.LastError, "reconnect_count": state.Global.ReconnectCount, "updated_at": state.Global.UpdatedAt, "counts": map[string]int{"selected": selected}}
	return ChannelIngestionStatus{Status: state.Global.ConnectionStatus, Data: data}, nil
}
