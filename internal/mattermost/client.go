// Package mattermost provides a small, typed client for the Mattermost v4 API.
package mattermost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("mattermost integration is unavailable")

type APIError struct {
	StatusCode                 int
	ID, Message, DetailedError string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("mattermost API request failed (%d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("mattermost API request failed (%d)", e.StatusCode)
}
func (e *APIError) Redacted() string { return e.Error() }

type Config struct {
	URL, Token string
	Timeout    time.Duration
	RetryCount int
	RetryDelay time.Duration
}
type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	InviteID    string `json:"invite_id"`
	Type        string `json:"type"`
	DeleteAt    int64  `json:"delete_at"`
}

type TeamMember struct {
	UserID string `json:"user_id"`
}

type ChannelMember struct {
	UserID    string `json:"user_id"`
	ChannelID string `json:"channel_id"`
	Roles     string `json:"roles"`
}
type Invite struct {
	Link  string
	Token string
}
type User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	IsBot     bool   `json:"is_bot"`
}

type CreateUserInput struct {
	Username  string
	Email     string
	Password  string
	FirstName string
	LastName  string
}
type Channel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	TeamID      string `json:"team_id"`
	Purpose     string `json:"purpose"`
	Header      string `json:"header"`
	Type        string `json:"type"`
}

type CreateChannelInput struct {
	TeamID      string
	Name        string
	DisplayName string
	Header      string
	Visibility  string
}
type Thread struct {
	Order []string        `json:"order"`
	Posts map[string]Post `json:"posts"`
}
type Post struct {
	ID        string         `json:"id"`
	ChannelID string         `json:"channel_id"`
	RootID    string         `json:"root_id"`
	UserID    string         `json:"user_id"`
	Message   string         `json:"message"`
	Type      string         `json:"type"`
	CreateAt  int64          `json:"create_at"`
	Props     map[string]any `json:"props,omitempty"`
}

// Client contains Mattermost operations used by synchronous application flows.
type Client interface {
	CreateUser(context.Context, string, string, string, string, bool) (string, error)
	CreateDirectoryUser(context.Context, CreateUserInput) (User, error)
	SetUserPassword(context.Context, string, string) error
	SetUserEmail(context.Context, string, string) (User, error)
	GetUser(context.Context, string) (User, error)
	GetUserByUsername(context.Context, string) (User, error)
	ListUsers(context.Context, int, int) ([]User, error)
	ListTeams(context.Context, int, int) ([]Team, error)
	ListTeamChannels(context.Context, string, int, int) ([]Channel, error)
	ListTeamMembers(context.Context, string, int, int) ([]TeamMember, error)
	ListMyTeams(context.Context, int, int) ([]Team, error)
	ListMyTeamChannels(context.Context, string, int, int) ([]Channel, error)
	TeamExists(context.Context, string) (bool, error)
	GetTeam(context.Context, string) (Team, error)
	GetTeamByID(context.Context, string) (Team, error)
	CreateTeam(context.Context, string, string, string, string) (Team, error)
	CreateChannel(context.Context, CreateChannelInput) (Channel, error)
	RenameChannel(context.Context, string, string, string) (Channel, error)
	UpdateChannelHeader(context.Context, string, string, string) (Channel, error)
	AddTeamMember(context.Context, string, string) error
	RemoveTeamMember(context.Context, string, string) error
	ArchiveTeam(context.Context, string) error
	RestoreTeam(context.Context, string) error
	GenerateInvite(context.Context, string) (Invite, error)
	GetChannel(context.Context, string) (Channel, error)
	GetChannelByName(context.Context, string, string) (Channel, error)
	ArchiveChannel(context.Context, string) error
	RestoreChannel(context.Context, string) error
}

// API extends Client with operations performed by durable workers.
type API interface {
	Client
	GetUser(context.Context, string) (User, error)
	GetTeam(context.Context, string) (Team, error)
	CreatePost(context.Context, Post) (Post, error)
	UpdatePost(context.Context, Post) (Post, error)
	ListChannelMembers(context.Context, string, int, int) ([]ChannelMember, error)
	GetPostThread(context.Context, string) (Thread, error)
	PostsSince(context.Context, string, int64) ([]Post, error)
}
type HTTPClient struct {
	base       *url.URL
	token      string
	client     *http.Client
	retries    int
	retryDelay time.Duration
}

func New(cfg Config) (*HTTPClient, error) {
	u, e := url.Parse(strings.TrimRight(cfg.URL, "/"))
	if e != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Mattermost URL")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.RetryCount < 0 {
		cfg.RetryCount = 0
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 100 * time.Millisecond
	}
	return &HTTPClient{u, cfg.Token, &http.Client{Timeout: cfg.Timeout}, cfg.RetryCount, cfg.RetryDelay}, nil
}
func (c *HTTPClient) request(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		b, e := json.Marshal(in)
		if e != nil {
			return e
		}
		body = b
	}
	reference, err := url.Parse("/api/v4/" + strings.TrimLeft(path, "/"))
	if err != nil {
		return fmt.Errorf("invalid mattermost request path: %w", err)
	}
	retryable := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
	for attempt := 0; ; attempt++ {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, e := http.NewRequestWithContext(ctx, method, c.base.ResolveReference(reference).String(), reader)
		if e != nil {
			return e
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, e := c.client.Do(req)
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if retryable && attempt < c.retries {
				time.Sleep(c.retryDelay * time.Duration(attempt+1))
				continue
			}
			return fmt.Errorf("mattermost request: %w", e)
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out != nil && len(data) > 0 {
				if e := json.Unmarshal(data, out); e != nil {
					return fmt.Errorf("decode mattermost response: %w", e)
				}
			}
			return nil
		}
		api := &APIError{StatusCode: resp.StatusCode}
		_ = json.Unmarshal(data, api)
		if api.Message == "" {
			api.Message = http.StatusText(resp.StatusCode)
		}
		if retryable && (resp.StatusCode == 429 || resp.StatusCode >= 500) && attempt < c.retries {
			time.Sleep(c.retryDelay * time.Duration(attempt+1))
			continue
		}
		return api
	}
}
func (c *HTTPClient) CreateUser(ctx context.Context, a, b, d, e string, f bool) (string, error) {
	var o User
	err := c.request(ctx, "POST", "users", map[string]any{"username": a, "email": b, "password": d, "first_name": e, "is_bot": f}, &o)
	return o.ID, err
}
func (c *HTTPClient) CreateDirectoryUser(ctx context.Context, input CreateUserInput) (User, error) {
	var user User
	err := c.request(ctx, "POST", "users", map[string]any{
		"username": input.Username, "email": input.Email, "password": input.Password,
		"first_name": input.FirstName, "last_name": input.LastName, "is_bot": false,
	}, &user)
	return user, err
}
func (c *HTTPClient) SetUserPassword(ctx context.Context, userID, password string) error {
	return c.request(ctx, "PUT", "users/"+url.PathEscape(userID)+"/password", map[string]string{"new_password": password}, nil)
}
func (c *HTTPClient) SetUserEmail(ctx context.Context, userID, email string) (User, error) {
	var user User
	err := c.request(ctx, "PUT", "users/"+url.PathEscape(userID)+"/patch", map[string]string{"email": email}, &user)
	return user, err
}
func (c *HTTPClient) ListTeams(ctx context.Context, page, perPage int) ([]Team, error) {
	if page < 0 {
		page = 0
	}
	if perPage < 1 {
		perPage = 100
	}
	if perPage > 200 {
		perPage = 200
	}
	var teams []Team
	err := c.request(ctx, "GET", fmt.Sprintf("teams?page=%d&per_page=%d", page, perPage), nil, &teams)
	return teams, err
}
func (c *HTTPClient) ListTeamChannels(ctx context.Context, teamID string, page, perPage int) ([]Channel, error) {
	page, perPage = listPage(page, perPage)
	var channels []Channel
	err := c.request(ctx, "GET", fmt.Sprintf("teams/%s/channels?page=%d&per_page=%d", url.PathEscape(teamID), page, perPage), nil, &channels)
	return channels, err
}

func (c *HTTPClient) ListTeamMembers(ctx context.Context, teamID string, page, perPage int) ([]TeamMember, error) {
	page, perPage = listPage(page, perPage)
	var members []TeamMember
	err := c.request(ctx, "GET", fmt.Sprintf("teams/%s/members?page=%d&per_page=%d", url.PathEscape(teamID), page, perPage), nil, &members)
	return members, err
}

// ListMyTeams lists teams visible to the token's current user. Mattermost
// applies membership and permission filtering, so this never discovers teams
// the bot cannot consume.
func (c *HTTPClient) ListMyTeams(ctx context.Context, page, perPage int) ([]Team, error) {
	page, perPage = listPage(page, perPage)
	var teams []Team
	err := c.request(ctx, "GET", fmt.Sprintf("users/me/teams?page=%d&per_page=%d", page, perPage), nil, &teams)
	return teams, err
}

// ListMyTeamChannels lists channels in teamID that are visible to the token's
// current user, including private channels only when that user is a member.
func (c *HTTPClient) ListMyTeamChannels(ctx context.Context, teamID string, page, perPage int) ([]Channel, error) {
	page, perPage = listPage(page, perPage)
	var channels []Channel
	err := c.request(ctx, "GET", fmt.Sprintf("users/me/teams/%s/channels?page=%d&per_page=%d", url.PathEscape(teamID), page, perPage), nil, &channels)
	return channels, err
}

func listPage(page, perPage int) (int, int) {
	if page < 0 {
		page = 0
	}
	if perPage < 1 {
		perPage = 100
	}
	if perPage > 200 {
		perPage = 200
	}
	return page, perPage
}
func (c *HTTPClient) TeamExists(ctx context.Context, n string) (bool, error) {
	_, e := c.GetTeam(ctx, n)
	if e != nil {
		var a *APIError
		if errors.As(e, &a) && a.StatusCode == 404 {
			return false, nil
		}
	}
	return e == nil, e
}
func (c *HTTPClient) GetTeam(ctx context.Context, n string) (Team, error) {
	var o Team
	e := c.request(ctx, "GET", "teams/name/"+url.PathEscape(n), nil, &o)
	return o, e
}
func (c *HTTPClient) GetTeamByID(ctx context.Context, id string) (Team, error) {
	var o Team
	e := c.request(ctx, "GET", "teams/"+url.PathEscape(id), nil, &o)
	return o, e
}
func (c *HTTPClient) CreateTeam(ctx context.Context, n, d, x, t string) (Team, error) {
	var o Team
	if t != "I" {
		t = "O"
	}
	e := c.request(ctx, "POST", "teams", map[string]any{"name": SanitizeName(n), "display_name": d, "description": x, "type": t, "allow_open_invite": t == "O"}, &o)
	return o, e
}
func (c *HTTPClient) CreateChannel(ctx context.Context, input CreateChannelInput) (Channel, error) {
	var channel Channel
	channelType, err := ChannelTypeFromVisibility(input.Visibility)
	if err != nil {
		return channel, err
	}
	err = c.request(ctx, "POST", "channels", map[string]any{
		"team_id": input.TeamID, "name": SanitizeName(input.Name),
		"display_name": input.DisplayName, "header": input.Header, "type": channelType,
	}, &channel)
	return channel, err
}
func (c *HTTPClient) RenameChannel(ctx context.Context, teamID, name, displayName string) (Channel, error) {
	channel, err := c.GetChannelByName(ctx, teamID, name)
	if err != nil {
		return Channel{}, err
	}
	var updated Channel
	err = c.request(ctx, "PUT", "channels/"+url.PathEscape(channel.ID), map[string]any{"id": channel.ID, "display_name": displayName}, &updated)
	return updated, err
}
func (c *HTTPClient) UpdateChannelHeader(ctx context.Context, id, displayName, header string) (Channel, error) {
	channel, err := c.GetChannel(ctx, id)
	if err != nil {
		return Channel{}, err
	}
	channel.DisplayName = displayName
	channel.Header = header
	var updated Channel
	err = c.request(ctx, "PUT", "channels/"+url.PathEscape(id), channel, &updated)
	return updated, err
}
func (c *HTTPClient) AddTeamMember(ctx context.Context, t, u string) error {
	return c.request(ctx, "POST", "teams/"+url.PathEscape(t)+"/members", map[string]string{"team_id": t, "user_id": u}, nil)
}
func (c *HTTPClient) RemoveTeamMember(ctx context.Context, teamID, userID string) error {
	return c.request(ctx, "DELETE", "teams/"+url.PathEscape(teamID)+"/members/"+url.PathEscape(userID), nil, nil)
}
func (c *HTTPClient) ArchiveTeam(ctx context.Context, id string) error {
	return c.request(ctx, "DELETE", "teams/"+url.PathEscape(id), nil, nil)
}
func (c *HTTPClient) RestoreTeam(ctx context.Context, id string) error {
	return c.request(ctx, "POST", "teams/"+url.PathEscape(id)+"/restore", nil, nil)
}
func (c *HTTPClient) GenerateInvite(ctx context.Context, teamID string) (Invite, error) {
	var team Team
	if err := c.request(ctx, "GET", "teams/"+url.PathEscape(teamID), nil, &team); err != nil {
		return Invite{}, err
	}
	if team.InviteID == "" {
		return Invite{}, fmt.Errorf("Mattermost team does not expose an invite id")
	}
	return Invite{Token: team.InviteID, Link: strings.TrimRight(c.base.String(), "/") + "/signup_user_complete/?id=" + url.QueryEscape(team.InviteID)}, nil
}
func (c *HTTPClient) GetUser(ctx context.Context, id string) (User, error) {
	var o User
	e := c.request(ctx, "GET", "users/"+url.PathEscape(id), nil, &o)
	return o, e
}
func (c *HTTPClient) GetUserByUsername(ctx context.Context, username string) (User, error) {
	var o User
	e := c.request(ctx, "GET", "users/username/"+url.PathEscape(username), nil, &o)
	return o, e
}
func (c *HTTPClient) ListUsers(ctx context.Context, page, perPage int) ([]User, error) {
	if page < 0 {
		page = 0
	}
	if perPage < 1 {
		perPage = 50
	}
	if perPage > 200 {
		perPage = 200
	}
	var users []User
	path := fmt.Sprintf("users?page=%d&per_page=%d", page, perPage)
	if err := c.request(ctx, "GET", path, nil, &users); err != nil {
		return nil, err
	}
	return users, nil
}

// GetChannel retrieves a channel by its immutable Mattermost ID.
func (c *HTTPClient) GetChannel(ctx context.Context, id string) (Channel, error) {
	var o Channel
	e := c.request(ctx, "GET", "channels/"+url.PathEscape(id), nil, &o)
	return o, e
}

// GetChannelByName resolves a channel from its Mattermost team ID and canonical name.
func (c *HTTPClient) GetChannelByName(ctx context.Context, teamID, name string) (Channel, error) {
	var o Channel
	e := c.request(ctx, "GET", "teams/"+url.PathEscape(teamID)+"/channels/name/"+url.PathEscape(name), nil, &o)
	return o, e
}
func (c *HTTPClient) ArchiveChannel(ctx context.Context, id string) error {
	return c.request(ctx, "DELETE", "channels/"+url.PathEscape(id), nil, nil)
}
func (c *HTTPClient) RestoreChannel(ctx context.Context, id string) error {
	return c.request(ctx, "POST", "channels/"+url.PathEscape(id)+"/restore", nil, nil)
}
func (c *HTTPClient) CreatePost(ctx context.Context, p Post) (Post, error) {
	var o Post
	e := c.request(ctx, "POST", "posts", map[string]any{"channel_id": p.ChannelID, "root_id": p.RootID, "message": p.Message, "props": p.Props}, &o)
	return o, e
}
func (c *HTTPClient) UpdatePost(ctx context.Context, p Post) (Post, error) {
	if strings.TrimSpace(p.ID) == "" {
		return Post{}, errors.New("Mattermost post ID is required")
	}
	var o Post
	e := c.request(ctx, "PUT", "posts/"+url.PathEscape(p.ID), map[string]any{"id": p.ID, "message": p.Message, "props": p.Props}, &o)
	return o, e
}
func (c *HTTPClient) ListChannelMembers(ctx context.Context, channelID string, page, perPage int) ([]ChannelMember, error) {
	if page < 0 {
		page = 0
	}
	if perPage < 1 {
		perPage = 50
	}
	if perPage > 200 {
		perPage = 200
	}
	var members []ChannelMember
	path := fmt.Sprintf("channels/%s/members?page=%d&per_page=%d", url.PathEscape(channelID), page, perPage)
	if err := c.request(ctx, "GET", path, nil, &members); err != nil {
		return nil, err
	}
	return members, nil
}
func (c *HTTPClient) GetPostThread(ctx context.Context, postID string) (Thread, error) {
	var thread Thread
	err := c.request(ctx, "GET", "posts/"+url.PathEscape(postID)+"/thread", nil, &thread)
	return thread, err
}
func (c *HTTPClient) PostsSince(ctx context.Context, channel string, since int64) ([]Post, error) {
	var r struct {
		Order []string        `json:"order"`
		Posts map[string]Post `json:"posts"`
	}
	e := c.request(ctx, "GET", fmt.Sprintf("channels/%s/posts?per_page=200", url.PathEscape(channel)), nil, &r)
	if e != nil {
		return nil, e
	}
	out := make([]Post, 0, len(r.Order))
	for _, id := range r.Order {
		p := r.Posts[id]
		if p.CreateAt >= since {
			out = append(out, p)
		}
	}
	return out, nil
}

type UnavailableClient struct{}

func (UnavailableClient) CreateUser(context.Context, string, string, string, string, bool) (string, error) {
	return "", ErrUnavailable
}
func (UnavailableClient) CreateDirectoryUser(context.Context, CreateUserInput) (User, error) {
	return User{}, ErrUnavailable
}
func (UnavailableClient) SetUserPassword(context.Context, string, string) error {
	return ErrUnavailable
}
func (UnavailableClient) SetUserEmail(context.Context, string, string) (User, error) {
	return User{}, ErrUnavailable
}
func (UnavailableClient) TeamExists(context.Context, string) (bool, error) {
	return false, ErrUnavailable
}
func (UnavailableClient) CreateTeam(context.Context, string, string, string, string) (Team, error) {
	return Team{}, ErrUnavailable
}
func (UnavailableClient) CreateChannel(context.Context, CreateChannelInput) (Channel, error) {
	return Channel{}, ErrUnavailable
}
func (UnavailableClient) RenameChannel(context.Context, string, string, string) (Channel, error) {
	return Channel{}, ErrUnavailable
}
func (UnavailableClient) UpdateChannelHeader(context.Context, string, string, string) (Channel, error) {
	return Channel{}, ErrUnavailable
}
func (UnavailableClient) AddTeamMember(context.Context, string, string) error { return ErrUnavailable }
func (UnavailableClient) RemoveTeamMember(context.Context, string, string) error {
	return ErrUnavailable
}
func (UnavailableClient) ArchiveTeam(context.Context, string) error { return ErrUnavailable }
func (UnavailableClient) RestoreTeam(context.Context, string) error { return ErrUnavailable }
func (UnavailableClient) GenerateInvite(context.Context, string) (Invite, error) {
	return Invite{}, ErrUnavailable
}
func (UnavailableClient) GetUser(context.Context, string) (User, error) {
	return User{}, ErrUnavailable
}
func (UnavailableClient) GetUserByUsername(context.Context, string) (User, error) {
	return User{}, ErrUnavailable
}
func (UnavailableClient) ListUsers(context.Context, int, int) ([]User, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) ListTeams(context.Context, int, int) ([]Team, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) ListTeamChannels(context.Context, string, int, int) ([]Channel, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) ListTeamMembers(context.Context, string, int, int) ([]TeamMember, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) ListMyTeams(context.Context, int, int) ([]Team, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) ListMyTeamChannels(context.Context, string, int, int) ([]Channel, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) GetTeam(context.Context, string) (Team, error) {
	return Team{}, ErrUnavailable
}
func (UnavailableClient) GetTeamByID(context.Context, string) (Team, error) {
	return Team{}, ErrUnavailable
}
func (UnavailableClient) GetChannel(context.Context, string) (Channel, error) {
	return Channel{}, ErrUnavailable
}
func (UnavailableClient) GetChannelByName(context.Context, string, string) (Channel, error) {
	return Channel{}, ErrUnavailable
}
func (UnavailableClient) ArchiveChannel(context.Context, string) error { return ErrUnavailable }
func (UnavailableClient) RestoreChannel(context.Context, string) error { return ErrUnavailable }
func (UnavailableClient) CreatePost(context.Context, Post) (Post, error) {
	return Post{}, ErrUnavailable
}
func (UnavailableClient) UpdatePost(context.Context, Post) (Post, error) {
	return Post{}, ErrUnavailable
}
func (UnavailableClient) ListChannelMembers(context.Context, string, int, int) ([]ChannelMember, error) {
	return nil, ErrUnavailable
}
func (UnavailableClient) GetPostThread(context.Context, string) (Thread, error) {
	return Thread{}, ErrUnavailable
}
func (UnavailableClient) PostsSince(context.Context, string, int64) ([]Post, error) {
	return nil, ErrUnavailable
}
