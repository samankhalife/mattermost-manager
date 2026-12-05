package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/repository"
)

// IngestionSelectionService controls the application's database selection for
// realtime ingestion. It deliberately has no Mattermost write operations: bot
// membership is administered outside this application.
type IngestionSelectionService struct {
	Channels  repository.IngestionChannelRepository
	Configs   repository.MattermostConfigStore
	Discovery mattermost.ChannelDiscovery
	Now       func() time.Time
}

// ErrIngestionPrerequisite identifies an operator-fixable activation conflict.
type ErrIngestionPrerequisite struct {
	Message string
}

func (e ErrIngestionPrerequisite) Error() string { return e.Message }

// IngestionSelectionStatus combines the global worker state with per-channel eligibility.
type IngestionSelectionStatus struct {
	Global   repository.IngestionGlobalStatus
	Channels []repository.IngestionChannel
}

// List refreshes observed Mattermost membership before returning the local ingestion selection.
func (s *IngestionSelectionService) List(ctx context.Context) (IngestionSelectionStatus, error) {
	if s.Channels == nil {
		return IngestionSelectionStatus{}, fmt.Errorf("ingestion channel repository is required")
	}
	if err := s.refreshObservedMembership(ctx); err != nil {
		return IngestionSelectionStatus{}, err
	}
	global, err := s.Channels.IngestionGlobalStatus(ctx)
	if err != nil {
		return IngestionSelectionStatus{}, err
	}
	channels, err := s.Channels.ListIngestionChannels(ctx)
	if err != nil {
		return IngestionSelectionStatus{}, err
	}
	return IngestionSelectionStatus{Global: global, Channels: channels}, nil
}

// Enable discovers the current account-visible channels immediately before
// changing the local selection. A channel that is absent from that discovery is
// not member/visible and cannot be enabled. No Mattermost membership is added.
func (s *IngestionSelectionService) Enable(ctx context.Context, channelID string) error {
	if s.Channels == nil || s.Discovery == nil {
		return fmt.Errorf("ingestion channel repository and Mattermost discovery are required")
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return fmt.Errorf("mattermost channel ID is required")
	}
	visible, err := mattermost.DiscoverVisibleChannels(ctx, s.Discovery)
	if err != nil {
		message := actionableDiscoveryError(err)
		_ = s.Channels.UpdateIngestionChannelMembership(ctx, channelID, repository.IngestionMembershipError, &message, s.now())
		_ = s.Channels.SetIngestionChannelEnabled(ctx, channelID, false)
		return fmt.Errorf("cannot enable ingestion for channel %q: %s", channelID, message)
	}
	for _, candidate := range visible {
		if candidate.Channel.ID == channelID {
			if err := s.Channels.UpdateIngestionChannelMembership(ctx, channelID, repository.IngestionMembershipMember, nil, s.now()); err != nil {
				return err
			}
			return s.Channels.SetIngestionChannelEnabled(ctx, channelID, true)
		}
	}
	message := "configured Mattermost account is not a member of or cannot view this channel; add it externally, then retry"
	if err := s.Channels.UpdateIngestionChannelMembership(ctx, channelID, repository.IngestionMembershipNotMember, nil, s.now()); err != nil {
		return err
	}
	if err := s.Channels.SetIngestionChannelEnabled(ctx, channelID, false); err != nil {
		return err
	}
	return fmt.Errorf("cannot enable ingestion for channel %q: %s", channelID, message)
}

const ingestionHeartbeatStaleAfter = 10 * time.Second

// GlobalStatus reads diagnostics without contacting Mattermost.
func (s *IngestionSelectionService) GlobalStatus(ctx context.Context) (repository.IngestionGlobalStatus, error) {
	if s.Channels == nil {
		return repository.IngestionGlobalStatus{}, fmt.Errorf("ingestion channel repository is required")
	}
	status, err := s.Channels.IngestionGlobalStatus(ctx)
	if err != nil {
		return repository.IngestionGlobalStatus{}, err
	}
	status.WorkerHealth = workerHealth(status.LastReconciledAt, s.now())
	return status, nil
}

func workerHealth(lastReconciledAt *time.Time, now time.Time) string {
	if lastReconciledAt == nil {
		return "not_seen"
	}
	if now.Sub(lastReconciledAt.UTC()) > ingestionHeartbeatStaleAfter {
		return "stale"
	}
	return "running"
}

// SetGlobalEnabled changes the global operator switch without altering channel selections.
func (s *IngestionSelectionService) SetGlobalEnabled(ctx context.Context, enabled bool) (repository.IngestionGlobalStatus, error) {
	if s.Channels == nil {
		return repository.IngestionGlobalStatus{}, fmt.Errorf("ingestion channel repository is required")
	}
	if enabled {
		configs := s.Configs
		if configs == nil {
			configs, _ = s.Channels.(repository.MattermostConfigStore)
		}
		if configs == nil {
			return repository.IngestionGlobalStatus{}, fmt.Errorf("Mattermost config store is required")
		}
		if _, err := configs.ActiveMattermostConfig(ctx); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return repository.IngestionGlobalStatus{}, ErrIngestionPrerequisite{Message: "save and activate a Mattermost connection before enabling realtime ingestion"}
			}
			return repository.IngestionGlobalStatus{}, fmt.Errorf("load active Mattermost configuration: %w", err)
		}
		channels, err := s.Channels.ListIngestionChannels(ctx)
		if err != nil {
			return repository.IngestionGlobalStatus{}, err
		}
		for _, channel := range channels {
			if channel.Enabled {
				status, setErr := s.Channels.SetIngestionGlobalEnabled(ctx, true)
				status.WorkerHealth = workerHealth(status.LastReconciledAt, s.now())
				return status, setErr
			}
		}
		return repository.IngestionGlobalStatus{}, ErrIngestionPrerequisite{Message: "select at least one Mattermost channel before enabling realtime ingestion"}
	}
	status, err := s.Channels.SetIngestionGlobalEnabled(ctx, false)
	status.WorkerHealth = workerHealth(status.LastReconciledAt, s.now())
	return status, err
}

// Disable only changes the local selection; it deliberately preserves external
// Mattermost membership.
func (s *IngestionSelectionService) Disable(ctx context.Context, channelID string) error {
	if s.Channels == nil {
		return fmt.Errorf("ingestion channel repository is required")
	}
	return s.Channels.SetIngestionChannelEnabled(ctx, strings.TrimSpace(channelID), false)
}

func (s *IngestionSelectionService) refreshObservedMembership(ctx context.Context) error {
	if s.Discovery == nil {
		return fmt.Errorf("Mattermost discovery is required")
	}
	channels, err := s.Channels.ListIngestionChannels(ctx)
	if err != nil {
		return err
	}
	if len(channels) == 0 {
		return nil
	}
	visible, err := mattermost.DiscoverVisibleChannels(ctx, s.Discovery)
	if err != nil {
		message := actionableDiscoveryError(err)
		for _, channel := range channels {
			if updateErr := s.Channels.UpdateIngestionChannelMembership(ctx, channel.MattermostChannelID, repository.IngestionMembershipError, &message, s.now()); updateErr != nil {
				return updateErr
			}
		}
		return fmt.Errorf("discover Mattermost channel membership: %w", err)
	}
	visibleIDs := make(map[string]struct{}, len(visible))
	for _, channel := range visible {
		visibleIDs[channel.Channel.ID] = struct{}{}
	}
	for _, channel := range channels {
		status := repository.IngestionMembershipNotMember
		if _, ok := visibleIDs[channel.MattermostChannelID]; ok {
			status = repository.IngestionMembershipMember
		}
		if err := s.Channels.UpdateIngestionChannelMembership(ctx, channel.MattermostChannelID, status, nil, s.now()); err != nil {
			return err
		}
	}
	return nil
}

func (s *IngestionSelectionService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func actionableDiscoveryError(err error) string {
	return "unable to verify Mattermost membership: " + err.Error() + "; verify Mattermost connectivity and bot membership, then retry"
}
