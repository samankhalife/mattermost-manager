package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

const reconciliationPageSize = 200

// MattermostCatalogClient exposes the paginated reads needed to mirror the remote catalog.
type MattermostCatalogClient interface {
	ListTeams(context.Context, int, int) ([]mattermost.Team, error)
	ListTeamChannels(context.Context, string, int, int) ([]mattermost.Channel, error)
	ListTeamMembers(context.Context, string, int, int) ([]mattermost.TeamMember, error)
}

// MattermostReconciler atomically mirrors the visible remote catalog into local routing metadata.
type MattermostReconciler struct {
	DB *sql.DB
	MM MattermostCatalogClient
}

// ReconciliationCounts reports how one catalog class changed during a reconciliation.
type ReconciliationCounts struct {
	Discovered  int `json:"discovered"`
	Created     int `json:"created"`
	Updated     int `json:"updated"`
	Archived    int `json:"archived"`
	Stale       int `json:"stale"`
	Reactivated int `json:"reactivated"`
}

// IngestionReconciliationCounts reports visibility changes that affect realtime ingestion.
type IngestionReconciliationCounts struct {
	Visible  int `json:"visible"`
	Updated  int `json:"updated"`
	Stale    int `json:"stale"`
	Disabled int `json:"disabled"`
}

// MattermostReconciliationResult summarizes one committed catalog snapshot.
type MattermostReconciliationResult struct {
	Teams     ReconciliationCounts          `json:"teams"`
	Channels  ReconciliationCounts          `json:"channels"`
	Ingestion IngestionReconciliationCounts `json:"ingestion"`
	SyncedAt  time.Time                     `json:"synced_at"`
}

type remoteCatalog struct {
	teams        []mattermost.Team
	channels     []mattermost.Channel
	memberCounts map[string]int
}

type localCatalogRow struct{ syncStatus string }

// Reconcile discovers remotely first, then serializes and commits the complete local snapshot in one transaction.
func (r *MattermostReconciler) Reconcile(ctx context.Context) (MattermostReconciliationResult, error) {
	var result MattermostReconciliationResult
	if r == nil || r.DB == nil || r.MM == nil {
		return result, fmt.Errorf("Mattermost reconciliation is unavailable")
	}
	catalog, err := r.discover(ctx)
	if err != nil {
		return result, err
	}
	now := time.Now().UTC()
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("begin Mattermost reconciliation: %w", err)
	}
	defer tx.Rollback()
	// A transaction-scoped advisory lock prevents overlapping runs from marking each other's discoveries stale.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(0x4d4d434154)); err != nil {
		return result, fmt.Errorf("lock Mattermost reconciliation: %w", err)
	}
	teams, err := loadLocalCatalogRows(ctx, tx, `SELECT mattermost_team_id,sync_status FROM mattermost_teams`)
	if err != nil {
		return result, fmt.Errorf("load local Mattermost teams: %w", err)
	}
	channels, err := loadLocalCatalogRows(ctx, tx, `SELECT mattermost_channel_id,sync_status FROM mattermost_channels WHERE mattermost_channel_id NOT LIKE 'temp-%' AND sync_status<>'create_failed'`)
	if err != nil {
		return result, fmt.Errorf("load local Mattermost channels: %w", err)
	}

	seenTeams := map[string]struct{}{}
	teamIDs := map[string]int64{}
	result.Teams.Discovered = len(catalog.teams)
	for _, team := range catalog.teams {
		seenTeams[team.ID] = struct{}{}
		status := "active"
		active := true
		if team.DeleteAt != 0 {
			status = "archived"
			active = false
			result.Teams.Archived++
		}
		previous, exists := teams[team.ID]
		if !exists {
			result.Teams.Created++
		} else {
			result.Teams.Updated++
			if previous.syncStatus == "stale" && status == "active" {
				result.Teams.Reactivated++
			}
		}
		var localID int64
		err = tx.QueryRowContext(ctx, `INSERT INTO mattermost_teams(name,mattermost_name,display_name,mattermost_team_id,type,is_active,members_count,sync_status,last_seen_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_team_id) DO UPDATE SET name=EXCLUDED.name,mattermost_name=EXCLUDED.mattermost_name,display_name=EXCLUDED.display_name,type=EXCLUDED.type,is_active=EXCLUDED.is_active,members_count=EXCLUDED.members_count,sync_status=EXCLUDED.sync_status,last_seen_at=EXCLUDED.last_seen_at,updated_at=CURRENT_TIMESTAMP RETURNING id`, team.Name, team.Name, team.DisplayName, team.ID, team.Type, active, catalog.memberCounts[team.ID], status, now).Scan(&localID)
		if err != nil {
			return result, fmt.Errorf("upsert Mattermost team %q: %w", team.ID, err)
		}
		teamIDs[team.ID] = localID
	}
	for remoteID, row := range teams {
		if _, seen := seenTeams[remoteID]; !seen {
			if _, err = tx.ExecContext(ctx, `UPDATE mattermost_teams SET sync_status='stale',is_active=FALSE,updated_at=CURRENT_TIMESTAMP WHERE mattermost_team_id=$1 AND sync_status<>'stale'`, remoteID); err != nil {
				return result, fmt.Errorf("mark Mattermost team %q stale: %w", remoteID, err)
			}
			if row.syncStatus != "stale" {
				result.Teams.Stale++
			}
		}
	}

	seenChannels := map[string]struct{}{}
	result.Channels.Discovered = len(catalog.channels)
	for _, channel := range catalog.channels {
		seenChannels[channel.ID] = struct{}{}
		teamID, ok := teamIDs[channel.TeamID]
		if !ok {
			return result, fmt.Errorf("Mattermost channel %q references undiscovered team %q", channel.ID, channel.TeamID)
		}
		previous, exists := channels[channel.ID]
		if !exists {
			result.Channels.Created++
		} else {
			result.Channels.Updated++
			if previous.syncStatus == "stale" {
				result.Channels.Reactivated++
			}
		}
		visibility, visibilityErr := mattermost.ChannelVisibilityFromType(channel.Type)
		if visibilityErr != nil {
			return result, visibilityErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO mattermost_channels(name,display_name,mattermost_channel_id,mattermost_team_id,visibility,is_active,sync_status,last_seen_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,TRUE,'active',$6,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_channel_id) DO UPDATE SET name=EXCLUDED.name,display_name=EXCLUDED.display_name,mattermost_team_id=EXCLUDED.mattermost_team_id,visibility=EXCLUDED.visibility,is_active=TRUE,sync_status='active',last_seen_at=EXCLUDED.last_seen_at,updated_at=CURRENT_TIMESTAMP`, channel.Name, channel.DisplayName, channel.ID, teamID, visibility, now); err != nil {
			return result, fmt.Errorf("upsert Mattermost channel %q: %w", channel.ID, err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO mattermost_realtime_included_channels(mattermost_channel_id,enabled,membership_status,sync_status,last_seen_at,created_at,updated_at) VALUES($1,TRUE,'unknown','active',$2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (mattermost_channel_id) DO UPDATE SET sync_status='active',last_seen_at=EXCLUDED.last_seen_at,updated_at=CURRENT_TIMESTAMP`, channel.ID, now); err != nil {
			return result, fmt.Errorf("upsert ingestion selection %q: %w", channel.ID, err)
		}
	}
	for remoteID, row := range channels {
		if _, seen := seenChannels[remoteID]; !seen {
			if _, err = tx.ExecContext(ctx, `UPDATE mattermost_channels SET sync_status='stale',is_active=FALSE,updated_at=CURRENT_TIMESTAMP WHERE mattermost_channel_id=$1 AND sync_status<>'stale'`, remoteID); err != nil {
				return result, fmt.Errorf("mark Mattermost channel %q stale: %w", remoteID, err)
			}
			if row.syncStatus != "stale" {
				result.Channels.Stale++
			}
		}
	}

	result.Ingestion.Visible = len(seenChannels)
	rows, err := tx.QueryContext(ctx, `SELECT mattermost_channel_id,enabled,sync_status FROM mattermost_realtime_included_channels`)
	if err != nil {
		return result, fmt.Errorf("load ingestion selections: %w", err)
	}
	type selection struct {
		id      string
		enabled bool
		status  string
	}
	var selections []selection
	for rows.Next() {
		var item selection
		if err = rows.Scan(&item.id, &item.enabled, &item.status); err != nil {
			rows.Close()
			return result, fmt.Errorf("scan ingestion selection: %w", err)
		}
		selections = append(selections, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return result, fmt.Errorf("iterate ingestion selections: %w", err)
	}
	rows.Close()
	for _, item := range selections {
		if _, visible := seenChannels[item.id]; visible {
			if _, err = tx.ExecContext(ctx, `UPDATE mattermost_realtime_included_channels SET sync_status='active',last_seen_at=$2,updated_at=CURRENT_TIMESTAMP WHERE mattermost_channel_id=$1`, item.id, now); err != nil {
				return result, fmt.Errorf("refresh ingestion selection %q: %w", item.id, err)
			}
			result.Ingestion.Updated++
			continue
		}
		if _, err = tx.ExecContext(ctx, `UPDATE mattermost_realtime_included_channels SET sync_status='stale',enabled=FALSE,membership_status='not_member',membership_checked_at=$2,membership_error=NULL,updated_at=CURRENT_TIMESTAMP WHERE mattermost_channel_id=$1`, item.id, now); err != nil {
			return result, fmt.Errorf("mark ingestion selection %q stale: %w", item.id, err)
		}
		if item.status != "stale" {
			result.Ingestion.Stale++
		}
		if item.enabled {
			result.Ingestion.Disabled++
		}
	}
	if err = tx.Commit(); err != nil {
		return result, fmt.Errorf("commit Mattermost reconciliation: %w", err)
	}
	result.SyncedAt = now
	return result, nil
}

func (r *MattermostReconciler) discover(ctx context.Context) (remoteCatalog, error) {
	catalog := remoteCatalog{memberCounts: map[string]int{}}
	for page := 0; ; page++ {
		teams, err := r.MM.ListTeams(ctx, page, reconciliationPageSize)
		if err != nil {
			return catalog, fmt.Errorf("discover Mattermost teams page %d: %w", page, err)
		}
		catalog.teams = append(catalog.teams, teams...)
		if len(teams) < reconciliationPageSize {
			break
		}
	}
	for _, team := range catalog.teams {
		if team.DeleteAt != 0 {
			continue
		}
		memberIDs := map[string]struct{}{}
		for page := 0; ; page++ {
			members, err := r.MM.ListTeamMembers(ctx, team.ID, page, reconciliationPageSize)
			if err != nil {
				return catalog, fmt.Errorf("discover Mattermost members for team %q page %d: %w", team.ID, page, err)
			}
			for _, member := range members {
				if member.UserID != "" {
					memberIDs[member.UserID] = struct{}{}
				}
			}
			if len(members) < reconciliationPageSize {
				break
			}
		}
		catalog.memberCounts[team.ID] = len(memberIDs)
		for page := 0; ; page++ {
			channels, err := r.MM.ListTeamChannels(ctx, team.ID, page, reconciliationPageSize)
			if err != nil {
				var apiErr *mattermost.APIError
				// Archived or inaccessible teams may disappear between pages; treat that as an empty remaining catalog.
				if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
					break
				}
				return catalog, fmt.Errorf("discover Mattermost channels for team %q page %d: %w", team.ID, page, err)
			}
			catalog.channels = append(catalog.channels, channels...)
			if len(channels) < reconciliationPageSize {
				break
			}
		}
	}
	return catalog, nil
}
func loadLocalCatalogRows(ctx context.Context, tx *sql.Tx, query string) (map[string]localCatalogRow, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]localCatalogRow{}
	for rows.Next() {
		var id string
		var row localCatalogRow
		if err := rows.Scan(&id, &row.syncStatus); err != nil {
			return nil, err
		}
		result[id] = row
	}
	return result, rows.Err()
}
