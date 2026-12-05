package domain

import "time"

type Agent struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Email            string    `json:"email"`
	Password         string    `json:"-"`
	IsSuperAdmin     bool      `json:"is_super_admin"`
	MattermostUserID *string   `json:"mattermost_user_id"`
	MattermostToken  *string   `json:"-"`
	Status           string    `json:"status"`
	Tags             []Tag     `json:"tags,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
type Tag struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	Color       *string   `json:"color"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type Permission struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description *string   `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type Customer struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     *string   `json:"email"`
	Phone     *string   `json:"phone"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type Product struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	IsActive    bool      `json:"is_active"`
	Tags        []Tag     `json:"tags,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type MattermostConfig struct {
	ID              int64          `json:"id"`
	ServerURL       string         `json:"server_url"`
	PublicURL       *string        `json:"public_url"`
	APIToken        string         `json:"-"`
	DefaultSettings map[string]any `json:"default_settings"`
	IsActive        bool           `json:"is_active"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}
type MattermostTeam struct {
	ID               int64               `json:"id"`
	Name             string              `json:"name"`
	MattermostName   *string             `json:"mattermost_name"`
	DisplayName      string              `json:"display_name"`
	MattermostTeamID string              `json:"mattermost_team_id"`
	Description      *string             `json:"description"`
	AgentID          *int64              `json:"agent_id"`
	Type             string              `json:"type"`
	IsActive         bool                `json:"is_active"`
	InviteLink       *string             `json:"invite_link"`
	InviteToken      *string             `json:"invite_token"`
	Tags             []Tag               `json:"tags,omitempty"`
	PanelEmail       *string             `json:"panel_email,omitempty"`
	AccountID        *string             `json:"account_id,omitempty"`
	DefaultLocale    string              `json:"default_locale"`
	Products         []Product           `json:"products,omitempty"`
	Channels         []MattermostChannel `json:"channels,omitempty"`
	Agent            *Agent              `json:"agent,omitempty"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}
type MattermostChannel struct {
	ID                  int64     `json:"id"`
	Name                string    `json:"name"`
	DisplayName         string    `json:"display_name"`
	MattermostChannelID string    `json:"mattermost_channel_id"`
	MattermostTeamID    int64     `json:"mattermost_team_id"`
	AgentID             *int64    `json:"agent_id"`
	Purpose             *string   `json:"purpose"`
	Visibility          string    `json:"visibility"`
	IsActive            bool      `json:"is_active"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}
