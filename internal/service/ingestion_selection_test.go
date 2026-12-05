package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/repository"
)

type ingestionRepoStub struct {
	channels []repository.IngestionChannel
	global   repository.IngestionGlobalStatus
	set      []bool
	updates  []string
}

func (r *ingestionRepoStub) ListIngestionChannels(context.Context) ([]repository.IngestionChannel, error) {
	return r.channels, nil
}
func (r *ingestionRepoStub) IngestionChannel(_ context.Context, id string) (repository.IngestionChannel, error) {
	for _, channel := range r.channels {
		if channel.MattermostChannelID == id {
			return channel, nil
		}
	}
	return repository.IngestionChannel{}, repository.ErrNotFound
}
func (r *ingestionRepoStub) SetIngestionChannelEnabled(_ context.Context, _ string, enabled bool) error {
	r.set = append(r.set, enabled)
	return nil
}
func (r *ingestionRepoStub) UpdateIngestionChannelMembership(_ context.Context, id, status string, _ *string, _ time.Time) error {
	r.updates = append(r.updates, id+":"+status)
	return nil
}
func (r *ingestionRepoStub) IngestionGlobalStatus(context.Context) (repository.IngestionGlobalStatus, error) {
	return r.global, nil
}
func (r *ingestionRepoStub) SetIngestionGlobalEnabled(_ context.Context, enabled bool) (repository.IngestionGlobalStatus, error) {
	r.global.Enabled = enabled
	return r.global, nil
}

type configStoreStub struct {
	config repository.MattermostRuntimeConfig
	err    error
}

func (s configStoreStub) ActiveMattermostConfig(context.Context) (repository.MattermostRuntimeConfig, error) {
	return s.config, s.err
}

type visibleDiscoveryStub struct {
	teams    []mattermost.Team
	channels map[string][]mattermost.Channel
	err      error
}

func (s visibleDiscoveryStub) ListMyTeams(context.Context, int, int) ([]mattermost.Team, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.teams, nil
}
func (s visibleDiscoveryStub) ListMyTeamChannels(_ context.Context, teamID string, _ int, _ int) ([]mattermost.Channel, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.channels[teamID], nil
}

func TestEnableIngestionChannelRequiresVisibleMembership(t *testing.T) {
	repo := &ingestionRepoStub{}
	svc := IngestionSelectionService{
		Channels:  repo,
		Discovery: visibleDiscoveryStub{teams: []mattermost.Team{{ID: "t1"}}, channels: map[string][]mattermost.Channel{"t1": {{ID: "c1", Type: "P"}}}},
		Now:       func() time.Time { return time.Unix(1, 0) },
	}
	if err := svc.Enable(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if got, want := repo.updates, []string{"c1:member"}; len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("membership updates = %v", got)
	}
	if got := repo.set; len(got) != 1 || !got[0] {
		t.Fatalf("enable updates = %v", got)
	}
}

func TestEnableIngestionChannelRefusesNotMember(t *testing.T) {
	repo := &ingestionRepoStub{}
	svc := IngestionSelectionService{Channels: repo, Discovery: visibleDiscoveryStub{teams: []mattermost.Team{{ID: "t1"}}, channels: map[string][]mattermost.Channel{"t1": {}}}}
	err := svc.Enable(context.Background(), "missing")
	if err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Fatalf("error = %v", err)
	}
	if got := repo.updates; len(got) != 1 || got[0] != "missing:not_member" {
		t.Fatalf("membership updates = %v", got)
	}
	if got := repo.set; len(got) != 1 || got[0] {
		t.Fatalf("enable updates = %v", got)
	}
}

func TestEnableIngestionChannelRecordsDiscoveryError(t *testing.T) {
	repo := &ingestionRepoStub{}
	svc := IngestionSelectionService{Channels: repo, Discovery: visibleDiscoveryStub{err: errors.New("offline")}}
	err := svc.Enable(context.Background(), "c1")
	if err == nil || !strings.Contains(err.Error(), "unable to verify Mattermost membership") {
		t.Fatalf("error = %v", err)
	}
	if got := repo.updates; len(got) != 1 || got[0] != "c1:error" {
		t.Fatalf("membership updates = %v", got)
	}
	if got := repo.set; len(got) != 1 || got[0] {
		t.Fatalf("enable updates = %v", got)
	}
}

func TestSetGlobalEnabledValidatesPrerequisites(t *testing.T) {
	t.Run("active config required", func(t *testing.T) {
		repo := &ingestionRepoStub{channels: []repository.IngestionChannel{{MattermostChannelID: "c1", Enabled: true}}}
		svc := IngestionSelectionService{Channels: repo, Configs: configStoreStub{err: repository.ErrNotFound}}
		err := func() error { _, err := svc.SetGlobalEnabled(context.Background(), true); return err }()
		var prerequisite ErrIngestionPrerequisite
		if !errors.As(err, &prerequisite) || !strings.Contains(err.Error(), "Mattermost connection") {
			t.Fatalf("error = %v", err)
		}
		if len(repo.set) != 0 {
			t.Fatalf("global updates = %v", repo.set)
		}
	})
	t.Run("enabled channel required", func(t *testing.T) {
		repo := &ingestionRepoStub{channels: []repository.IngestionChannel{{MattermostChannelID: "c1"}}}
		svc := IngestionSelectionService{Channels: repo, Configs: configStoreStub{config: repository.MattermostRuntimeConfig{ID: 1}}}
		_, err := svc.SetGlobalEnabled(context.Background(), true)
		var prerequisite ErrIngestionPrerequisite
		if !errors.As(err, &prerequisite) || !strings.Contains(err.Error(), "at least one") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("disable remains available", func(t *testing.T) {
		repo := &ingestionRepoStub{global: repository.IngestionGlobalStatus{Enabled: true}}
		svc := IngestionSelectionService{Channels: repo}
		status, err := svc.SetGlobalEnabled(context.Background(), false)
		if err != nil || status.Enabled {
			t.Fatalf("status=%+v error=%v", status, err)
		}
	})
}

func TestGlobalStatusDoesNotRunDiscovery(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	heartbeat := now.Add(-time.Second)
	repo := &ingestionRepoStub{global: repository.IngestionGlobalStatus{Enabled: true, ConnectionStatus: "connecting", LastReconciledAt: &heartbeat}}
	svc := IngestionSelectionService{Channels: repo, Discovery: visibleDiscoveryStub{err: errors.New("must not be called")}, Now: func() time.Time { return now }}
	status, err := svc.GlobalStatus(context.Background())
	if err != nil || !status.Enabled || status.ConnectionStatus != "connecting" || status.WorkerHealth != "running" {
		t.Fatalf("status=%+v error=%v", status, err)
	}
}

func TestWorkerHealthUsesHeartbeatFreshness(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	fresh := now.Add(-ingestionHeartbeatStaleAfter)
	stale := now.Add(-ingestionHeartbeatStaleAfter - time.Nanosecond)
	for name, test := range map[string]struct {
		heartbeat *time.Time
		want      string
	}{
		"not seen": {want: "not_seen"},
		"running":  {heartbeat: &fresh, want: "running"},
		"stale":    {heartbeat: &stale, want: "stale"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := workerHealth(test.heartbeat, now); got != test.want {
				t.Fatalf("workerHealth() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDisableIngestionChannelOnlyUpdatesSelection(t *testing.T) {
	repo := &ingestionRepoStub{}
	svc := IngestionSelectionService{Channels: repo}
	if err := svc.Disable(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if len(repo.updates) != 0 || len(repo.set) != 1 || repo.set[0] {
		t.Fatalf("membership=%v selection=%v", repo.updates, repo.set)
	}
}
