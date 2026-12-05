package domain

import "time"

type ChannelNotification struct {
	ID                       int64      `json:"id"`
	MattermostPostID         string     `json:"mattermost_post_id"`
	MattermostChannelID      string     `json:"mattermost_channel_id"`
	MattermostTeamID         *string    `json:"mattermost_team_id"`
	MattermostUserID         *string    `json:"mattermost_user_id"`
	SenderUsername           *string    `json:"sender_username"`
	SenderName               *string    `json:"sender_name"`
	Message                  string     `json:"message"`
	ChannelName              *string    `json:"channel_name"`
	TeamName                 *string    `json:"team_name"`
	IsRead                   bool       `json:"is_read"`
	AcknowledgedBy           *int64     `json:"acknowledged_by"`
	AcknowledgedAt           *time.Time `json:"acknowledged_at"`
	IsArchived               bool       `json:"is_archived"`
	NewMessagesCount         int        `json:"new_messages_count"`
	ClosedAt                 *time.Time `json:"closed_at"`
	ClosedByAgentID          *int64     `json:"closed_by_agent_id"`
	ClosedByMattermostUserID *string    `json:"closed_by_mattermost_user_id"`
	PostedAt                 time.Time  `json:"posted_at"`
}
