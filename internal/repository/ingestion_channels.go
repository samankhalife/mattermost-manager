package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	IngestionMembershipUnknown   = "unknown"
	IngestionMembershipMember    = "member"
	IngestionMembershipNotMember = "not_member"
	IngestionMembershipError     = "error"
)

type IngestionChannel struct {
	MattermostChannelID string
	Enabled             bool
	MembershipStatus    string
	MembershipCheckedAt *time.Time
	MembershipError     *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type IngestionGlobalStatus struct {
	Enabled              bool       `json:"enabled"`
	ConnectionStatus     string     `json:"connection_status"`
	ActivationAt         *time.Time `json:"activation_at,omitempty"`
	ConnectedAt          *time.Time `json:"connected_at,omitempty"`
	DisconnectedAt       *time.Time `json:"disconnected_at,omitempty"`
	LastEventAt          *time.Time `json:"last_event_at,omitempty"`
	LastReconciledAt     *time.Time `json:"last_reconciled_at,omitempty"`
	LastErrorAt          *time.Time `json:"last_error_at,omitempty"`
	LastError            *string    `json:"last_error,omitempty"`
	ReconnectCount       int64      `json:"reconnect_count"`
	SelectedChannelCount int        `json:"selected_channel_count"`
	WorkerHealth         string     `json:"worker_health"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// IngestionChannelRepository persists only the application's selection and
// observed membership state. It never changes Mattermost membership.
type IngestionChannelRepository interface {
	ListIngestionChannels(context.Context) ([]IngestionChannel, error)
	IngestionChannel(context.Context, string) (IngestionChannel, error)
	SetIngestionChannelEnabled(context.Context, string, bool) error
	UpdateIngestionChannelMembership(context.Context, string, string, *string, time.Time) error
	IngestionGlobalStatus(context.Context) (IngestionGlobalStatus, error)
	SetIngestionGlobalEnabled(context.Context, bool) (IngestionGlobalStatus, error)
}

func scanIngestionChannel(row interface{ Scan(...any) error }) (IngestionChannel, error) {
	var channel IngestionChannel
	var checkedAt sql.NullTime
	var membershipError sql.NullString
	err := row.Scan(&channel.MattermostChannelID, &channel.Enabled, &channel.MembershipStatus, &checkedAt, &membershipError, &channel.CreatedAt, &channel.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return channel, ErrNotFound
	}
	if err != nil {
		return channel, err
	}
	if checkedAt.Valid {
		channel.MembershipCheckedAt = &checkedAt.Time
	}
	if membershipError.Valid {
		channel.MembershipError = &membershipError.String
	}
	return channel, nil
}

const ingestionChannelColumns = `mattermost_channel_id,enabled,membership_status,membership_checked_at,membership_error,created_at,updated_at`

func (s *SQL) ListIngestionChannels(ctx context.Context) ([]IngestionChannel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+ingestionChannelColumns+` FROM mattermost_realtime_included_channels ORDER BY mattermost_channel_id`)
	if err != nil {
		return nil, fmt.Errorf("list ingestion channels: %w", err)
	}
	defer rows.Close()
	channels := []IngestionChannel{}
	for rows.Next() {
		channel, err := scanIngestionChannel(rows)
		if err != nil {
			return nil, fmt.Errorf("scan ingestion channel: %w", err)
		}
		channels = append(channels, channel)
	}
	return channels, rows.Err()
}

func (s *SQL) IngestionChannel(ctx context.Context, channelID string) (IngestionChannel, error) {
	return scanIngestionChannel(s.db.QueryRowContext(ctx, `SELECT `+ingestionChannelColumns+` FROM mattermost_realtime_included_channels WHERE mattermost_channel_id=$1`, channelID))
}

func (s *SQL) SetIngestionChannelEnabled(ctx context.Context, channelID string, enabled bool) error {
	if strings.TrimSpace(channelID) == "" {
		return fmt.Errorf("mattermost channel ID is required")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO mattermost_realtime_included_channels (mattermost_channel_id,enabled,membership_status,membership_checked_at,created_at,updated_at)
		VALUES ($1,$2,'unknown',NULL,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
		ON CONFLICT (mattermost_channel_id) DO UPDATE
		SET enabled=EXCLUDED.enabled, updated_at=CURRENT_TIMESTAMP`, channelID, enabled)
	if err != nil {
		return fmt.Errorf("set ingestion channel enabled: %w", err)
	}
	return nil
}

func (s *SQL) UpdateIngestionChannelMembership(ctx context.Context, channelID, status string, membershipError *string, checkedAt time.Time) error {
	if strings.TrimSpace(channelID) == "" {
		return fmt.Errorf("mattermost channel ID is required")
	}
	if !validIngestionMembershipStatus(status) {
		return fmt.Errorf("invalid ingestion membership status %q", status)
	}
	if status == IngestionMembershipError && (membershipError == nil || strings.TrimSpace(*membershipError) == "") {
		return fmt.Errorf("membership error is required when status is error")
	}
	if status != IngestionMembershipError {
		membershipError = nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO mattermost_realtime_included_channels (mattermost_channel_id,enabled,membership_status,membership_checked_at,membership_error,created_at,updated_at)
		VALUES ($1,FALSE,$2,$3,$4,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
		ON CONFLICT (mattermost_channel_id) DO UPDATE
		SET membership_status=EXCLUDED.membership_status,
			membership_checked_at=EXCLUDED.membership_checked_at,
			membership_error=EXCLUDED.membership_error,
			updated_at=CURRENT_TIMESTAMP`, channelID, status, checkedAt.UTC(), membershipError)
	if err != nil {
		return fmt.Errorf("update ingestion channel membership: %w", err)
	}
	return nil
}

func (s *SQL) IngestionGlobalStatus(ctx context.Context) (IngestionGlobalStatus, error) {
	return scanIngestionGlobalStatus(s.db.QueryRowContext(ctx, `
		SELECT settings.enabled,settings.connection_status,settings.activation_at,settings.connected_at,
			settings.disconnected_at,settings.last_event_at,settings.last_reconciled_at,settings.last_error_at,
			settings.last_error,settings.reconnect_count,settings.updated_at,
			(SELECT COUNT(*) FROM mattermost_realtime_included_channels WHERE enabled=TRUE)
		FROM mattermost_realtime_ingestion_settings AS settings
		WHERE settings.singleton=TRUE`))
}

// SetIngestionGlobalEnabled changes the operator-controlled state without claiming a live connection.
func (s *SQL) SetIngestionGlobalEnabled(ctx context.Context, enabled bool) (IngestionGlobalStatus, error) {
	return scanIngestionGlobalStatus(s.db.QueryRowContext(ctx, `
		WITH updated AS (
			UPDATE mattermost_realtime_ingestion_settings
			SET enabled=$1,
				activation_at=CASE WHEN $1 THEN COALESCE(activation_at,CURRENT_TIMESTAMP) ELSE NULL END,
				connection_status=CASE WHEN $1 THEN 'disconnected' ELSE 'disabled' END,
				connected_at=CASE WHEN $1 THEN connected_at ELSE NULL END,
				disconnected_at=CASE WHEN $1 THEN NULL ELSE CURRENT_TIMESTAMP END,
				last_error_at=NULL,
				last_error=NULL,
				updated_at=CURRENT_TIMESTAMP
			WHERE singleton=TRUE
			RETURNING enabled,connection_status,activation_at,connected_at,disconnected_at,last_event_at,
				last_reconciled_at,last_error_at,last_error,reconnect_count,updated_at
		)
		SELECT updated.*,(SELECT COUNT(*) FROM mattermost_realtime_included_channels WHERE enabled=TRUE)
		FROM updated`, enabled))
}

func scanIngestionGlobalStatus(row interface{ Scan(...any) error }) (IngestionGlobalStatus, error) {
	var status IngestionGlobalStatus
	var activationAt, connectedAt, disconnectedAt, lastEventAt, lastReconciledAt, lastErrorAt sql.NullTime
	var lastError sql.NullString
	err := row.Scan(&status.Enabled, &status.ConnectionStatus, &activationAt, &connectedAt, &disconnectedAt, &lastEventAt, &lastReconciledAt, &lastErrorAt, &lastError, &status.ReconnectCount, &status.UpdatedAt, &status.SelectedChannelCount)
	if errors.Is(err, sql.ErrNoRows) {
		return status, ErrNotFound
	}
	if err != nil {
		return status, fmt.Errorf("scan ingestion global status: %w", err)
	}
	if activationAt.Valid {
		status.ActivationAt = &activationAt.Time
	}
	if connectedAt.Valid {
		status.ConnectedAt = &connectedAt.Time
	}
	if disconnectedAt.Valid {
		status.DisconnectedAt = &disconnectedAt.Time
	}
	if lastEventAt.Valid {
		status.LastEventAt = &lastEventAt.Time
	}
	if lastReconciledAt.Valid {
		status.LastReconciledAt = &lastReconciledAt.Time
	}
	if lastErrorAt.Valid {
		status.LastErrorAt = &lastErrorAt.Time
	}
	if lastError.Valid {
		status.LastError = &lastError.String
	}
	return status, nil
}

func validIngestionMembershipStatus(status string) bool {
	switch status {
	case IngestionMembershipUnknown, IngestionMembershipMember, IngestionMembershipNotMember, IngestionMembershipError:
		return true
	default:
		return false
	}
}

var _ IngestionChannelRepository = (*SQL)(nil)
