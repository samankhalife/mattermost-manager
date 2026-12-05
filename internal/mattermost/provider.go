package mattermost

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/repository"
)

// Provider resolves Mattermost connectivity exclusively from active database settings.
type Provider struct {
	store repository.MattermostConfigStore
	ttl   time.Duration

	mu      sync.Mutex
	client  API
	key     providerKey
	expires time.Time
}

type providerKey struct {
	id        int64
	url       string
	token     string
	timeout   time.Duration
	retries   int
	updatedAt time.Time
}

func NewProvider(store repository.MattermostConfigStore) *Provider {
	return &Provider{store: store, ttl: 5 * time.Second}
}

func (p *Provider) Invalidate() {
	p.mu.Lock()
	p.client = nil
	p.expires = time.Time{}
	p.mu.Unlock()
}

func (p *Provider) resolve(ctx context.Context) (API, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil && time.Now().Before(p.expires) {
		return p.client, nil
	}

	if p.store == nil {
		return nil, ErrUnavailable
	}
	stored, err := p.store.ActiveMattermostConfig(ctx)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	config := Config{URL: stored.ServerURL, Token: stored.APIToken, Timeout: stored.Timeout, RetryCount: stored.RetryCount}
	key := providerKey{id: stored.ID, url: config.URL, token: config.Token, timeout: config.Timeout, retries: config.RetryCount, updatedAt: stored.UpdatedAt}
	if p.client != nil && p.key == key {
		p.expires = time.Now().Add(p.ttl)
		return p.client, nil
	}
	client, err := New(config)
	if err != nil {
		return nil, err
	}
	p.client = client
	p.key = key
	p.expires = time.Now().Add(p.ttl)
	return client, nil
}

func (p *Provider) CreateUser(ctx context.Context, a, b, c, d string, e bool) (string, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return "", err
	}
	return client.CreateUser(ctx, a, b, c, d, e)
}
func (p *Provider) CreateDirectoryUser(ctx context.Context, input CreateUserInput) (User, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return User{}, err
	}
	return client.CreateDirectoryUser(ctx, input)
}
func (p *Provider) SetUserPassword(ctx context.Context, userID, password string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.SetUserPassword(ctx, userID, password)
}
func (p *Provider) SetUserEmail(ctx context.Context, userID, email string) (User, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return User{}, err
	}
	return client.SetUserEmail(ctx, userID, email)
}
func (p *Provider) GetUser(ctx context.Context, id string) (User, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return User{}, err
	}
	return client.GetUser(ctx, id)
}
func (p *Provider) GetUserByUsername(ctx context.Context, username string) (User, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return User{}, err
	}
	return client.GetUserByUsername(ctx, username)
}
func (p *Provider) ListUsers(ctx context.Context, page, perPage int) ([]User, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListUsers(ctx, page, perPage)
}
func (p *Provider) ListTeams(ctx context.Context, page, perPage int) ([]Team, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListTeams(ctx, page, perPage)
}
func (p *Provider) ListTeamChannels(ctx context.Context, teamID string, page, perPage int) ([]Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListTeamChannels(ctx, teamID, page, perPage)
}
func (p *Provider) ListTeamMembers(ctx context.Context, teamID string, page, perPage int) ([]TeamMember, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListTeamMembers(ctx, teamID, page, perPage)
}
func (p *Provider) ListMyTeams(ctx context.Context, page, perPage int) ([]Team, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListMyTeams(ctx, page, perPage)
}
func (p *Provider) ListMyTeamChannels(ctx context.Context, teamID string, page, perPage int) ([]Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListMyTeamChannels(ctx, teamID, page, perPage)
}
func (p *Provider) TeamExists(ctx context.Context, name string) (bool, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return false, err
	}
	return client.TeamExists(ctx, name)
}
func (p *Provider) CreateTeam(ctx context.Context, a, b, c, d string) (Team, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Team{}, err
	}
	return client.CreateTeam(ctx, a, b, c, d)
}
func (p *Provider) CreateChannel(ctx context.Context, input CreateChannelInput) (Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Channel{}, err
	}
	return client.CreateChannel(ctx, input)
}
func (p *Provider) RenameChannel(ctx context.Context, teamID, name, displayName string) (Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Channel{}, err
	}
	return client.RenameChannel(ctx, teamID, name, displayName)
}
func (p *Provider) UpdateChannelHeader(ctx context.Context, id, displayName, header string) (Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Channel{}, err
	}
	return client.UpdateChannelHeader(ctx, id, displayName, header)
}
func (p *Provider) AddTeamMember(ctx context.Context, a, b string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.AddTeamMember(ctx, a, b)
}
func (p *Provider) RemoveTeamMember(ctx context.Context, teamID, userID string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.RemoveTeamMember(ctx, teamID, userID)
}
func (p *Provider) ArchiveTeam(ctx context.Context, id string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.ArchiveTeam(ctx, id)
}
func (p *Provider) RestoreTeam(ctx context.Context, id string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.RestoreTeam(ctx, id)
}
func (p *Provider) GenerateInvite(ctx context.Context, id string) (Invite, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Invite{}, err
	}
	return client.GenerateInvite(ctx, id)
}
func (p *Provider) GetTeam(ctx context.Context, name string) (Team, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Team{}, err
	}
	return client.GetTeam(ctx, name)
}
func (p *Provider) GetTeamByID(ctx context.Context, id string) (Team, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Team{}, err
	}
	return client.GetTeamByID(ctx, id)
}
func (p *Provider) GetChannel(ctx context.Context, id string) (Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Channel{}, err
	}
	return client.GetChannel(ctx, id)
}
func (p *Provider) GetChannelByName(ctx context.Context, a, b string) (Channel, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Channel{}, err
	}
	return client.GetChannelByName(ctx, a, b)
}
func (p *Provider) ArchiveChannel(ctx context.Context, id string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.ArchiveChannel(ctx, id)
}
func (p *Provider) RestoreChannel(ctx context.Context, id string) error {
	client, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	return client.RestoreChannel(ctx, id)
}
func (p *Provider) CreatePost(ctx context.Context, post Post) (Post, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Post{}, err
	}
	return client.CreatePost(ctx, post)
}
func (p *Provider) UpdatePost(ctx context.Context, post Post) (Post, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Post{}, err
	}
	return client.UpdatePost(ctx, post)
}
func (p *Provider) ListChannelMembers(ctx context.Context, channelID string, page, perPage int) ([]ChannelMember, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListChannelMembers(ctx, channelID, page, perPage)
}
func (p *Provider) GetPostThread(ctx context.Context, postID string) (Thread, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return Thread{}, err
	}
	return client.GetPostThread(ctx, postID)
}
func (p *Provider) PostsSince(ctx context.Context, channel string, since int64) ([]Post, error) {
	client, err := p.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return client.PostsSince(ctx, channel, since)
}

var _ API = (*Provider)(nil)
