package broadcast

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CreateIncidentPublication atomically creates the incident's immutable root thread set.
func (s Service) CreateIncidentPublication(ctx context.Context, agentID, incidentID int64, input IncidentPublicationInput) (*Broadcast, int, error) {
	if incidentID < 1 {
		return nil, 0, errors.New("incident ID must be positive")
	}
	input.ChannelName = strings.TrimSpace(input.ChannelName)
	input.Message = strings.TrimSpace(input.Message)
	productIDs := uniquePositive(input.ProductIDs)
	if input.ChannelName == "" || input.Message == "" || len(productIDs) == 0 {
		return nil, 0, errors.New("channel, message, and at least one product are required")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	if err = lockIncident(ctx, tx, incidentID); err != nil {
		return nil, 0, err
	}
	if existingID, found, findErr := existingIncidentBroadcast(ctx, tx, incidentID, 0); findErr != nil {
		return nil, 0, findErr
	} else if found {
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, existingID)
		return item, 0, readErr
	}

	targets, err := productTargetsWith(ctx, tx, productIDs, input.ChannelName)
	if err != nil {
		return nil, 0, err
	}
	if len(targets) == 0 {
		return nil, 0, errors.New("no active broadcast targets found")
	}
	if len(targets) > MaxTargets {
		return nil, 0, fmt.Errorf("broadcast target limit is %d", MaxTargets)
	}
	snapshot, err := json.Marshal(targets)
	if err != nil {
		return nil, 0, err
	}

	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO broadcasts(agent_id,channel_name,title,message,total_teams,status,target_mode,target_snapshot,kind,incident_id,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'queued','products',$6,'incident',$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (incident_id) WHERE kind='incident' AND incident_id IS NOT NULL DO NOTHING RETURNING id`, agentID, input.ChannelName, nullableTitle(input.Title), input.Message, len(targets), snapshot, incidentID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err = tx.QueryRowContext(ctx, `SELECT id FROM broadcasts WHERE kind='incident' AND incident_id=$1`, incidentID).Scan(&id); err != nil {
			return nil, 0, err
		}
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, id)
		return item, 0, readErr
	}
	if err != nil {
		return nil, 0, err
	}
	for _, item := range targets {
		if err = s.enqueueOneWith(ctx, tx, id, item, false); err != nil {
			return nil, 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	item, err := s.ByID(ctx, id)
	return item, len(targets), err
}

// PublishIncidentUpdate atomically creates an idempotent reply broadcast after every root target succeeds.
func (s Service) PublishIncidentUpdate(ctx context.Context, agentID, incidentID int64, input IncidentUpdateInput) (*Broadcast, int, error) {
	input.Message = strings.TrimSpace(input.Message)
	if incidentID < 1 || input.IncidentUpdateID < 1 || input.Message == "" {
		return nil, 0, errors.New("incident update and message are required")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	if err = lockIncident(ctx, tx, incidentID); err != nil {
		return nil, 0, err
	}
	var updateID int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM external_incident_updates WHERE id=$1 AND incident_id=$2`, input.IncidentUpdateID, incidentID).Scan(&updateID); errors.Is(err, sql.ErrNoRows) {
		return nil, 0, errors.New("incident update does not belong to incident")
	} else if err != nil {
		return nil, 0, err
	}
	if existingID, found, findErr := existingIncidentBroadcast(ctx, tx, incidentID, input.IncidentUpdateID); findErr != nil {
		return nil, 0, findErr
	} else if found {
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, existingID)
		return item, 0, readErr
	}

	var rootID int64
	var title, channel, rootStatus string
	var expectedTargets int
	if err = tx.QueryRowContext(ctx, `SELECT id,COALESCE(title,''),channel_name,status,total_teams FROM broadcasts WHERE kind='incident' AND incident_id=$1 FOR SHARE`, incidentID).Scan(&rootID, &title, &channel, &rootStatus, &expectedTargets); errors.Is(err, sql.ErrNoRows) {
		return nil, 0, errors.New("incident has no root publication")
	} else if err != nil {
		return nil, 0, err
	}
	if rootStatus != "completed" {
		return nil, 0, errors.New("incident root publication must complete successfully before publishing updates")
	}

	targets, err := successfulRootTargets(ctx, tx, rootID)
	if err != nil {
		return nil, 0, err
	}
	if len(targets) != expectedTargets || len(targets) == 0 {
		return nil, 0, errors.New("incident root publication does not have a complete successful target set")
	}
	snapshot, err := json.Marshal(targets)
	if err != nil {
		return nil, 0, err
	}

	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO broadcasts(agent_id,channel_name,title,message,total_teams,status,target_mode,target_snapshot,kind,incident_id,incident_update_id,parent_broadcast_id,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'queued','channels',$6,'incident_update',$7,$8,$9,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (incident_id,incident_update_id) WHERE kind='incident_update' AND incident_id IS NOT NULL AND incident_update_id IS NOT NULL DO NOTHING RETURNING id`, agentID, channel, nullableTitle(title), input.Message, len(targets), snapshot, incidentID, input.IncidentUpdateID, rootID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err = tx.QueryRowContext(ctx, `SELECT id FROM broadcasts WHERE kind='incident_update' AND incident_id=$1 AND incident_update_id=$2`, incidentID, input.IncidentUpdateID).Scan(&id); err != nil {
			return nil, 0, err
		}
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, id)
		return item, 0, readErr
	}
	if err != nil {
		return nil, 0, err
	}
	for _, item := range targets {
		if err = s.enqueueOneWith(ctx, tx, id, item, false); err != nil {
			return nil, 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	item, err := s.ByID(ctx, id)
	return item, len(targets), err
}

// PublishIncidentCustomUpdate atomically creates an idempotent operator-authored reply broadcast.
func (s Service) PublishIncidentCustomUpdate(ctx context.Context, agentID, incidentID int64, input IncidentCustomUpdateInput) (*Broadcast, int, error) {
	input.CommandKey = strings.TrimSpace(input.CommandKey)
	input.Message = strings.TrimSpace(input.Message)
	if incidentID < 1 || input.CommandKey == "" || input.Message == "" {
		return nil, 0, errors.New("command key and message are required")
	}
	if len(input.CommandKey) > 191 {
		return nil, 0, errors.New("command key is too long")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	if err = lockIncident(ctx, tx, incidentID); err != nil {
		return nil, 0, err
	}
	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM broadcasts WHERE kind='incident_custom_update' AND incident_id=$1 AND command_key=$2`, incidentID, input.CommandKey).Scan(&existingID)
	if err == nil {
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, existingID)
		return item, 0, readErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, err
	}

	var rootID int64
	var title, channel, rootStatus string
	var expectedTargets int
	if err = tx.QueryRowContext(ctx, `SELECT id,COALESCE(title,''),channel_name,status,total_teams FROM broadcasts WHERE kind='incident' AND incident_id=$1 FOR SHARE`, incidentID).Scan(&rootID, &title, &channel, &rootStatus, &expectedTargets); errors.Is(err, sql.ErrNoRows) {
		return nil, 0, errors.New("incident has no root publication")
	} else if err != nil {
		return nil, 0, err
	}
	if rootStatus != "completed" {
		return nil, 0, errors.New("incident root publication must complete successfully before publishing updates")
	}
	targets, err := successfulRootTargets(ctx, tx, rootID)
	if err != nil {
		return nil, 0, err
	}
	if len(targets) != expectedTargets || len(targets) == 0 {
		return nil, 0, errors.New("incident root publication does not have a complete successful target set")
	}
	snapshot, err := json.Marshal(targets)
	if err != nil {
		return nil, 0, err
	}

	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO broadcasts(agent_id,channel_name,title,message,total_teams,status,target_mode,target_snapshot,kind,incident_id,parent_broadcast_id,command_key,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'queued','channels',$6,'incident_custom_update',$7,$8,$9,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (incident_id,command_key) WHERE kind='incident_custom_update' AND incident_id IS NOT NULL AND command_key IS NOT NULL DO NOTHING RETURNING id`, agentID, channel, nullableTitle(title), input.Message, len(targets), snapshot, incidentID, rootID, input.CommandKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err = tx.QueryRowContext(ctx, `SELECT id FROM broadcasts WHERE kind='incident_custom_update' AND incident_id=$1 AND command_key=$2`, incidentID, input.CommandKey).Scan(&id); err != nil {
			return nil, 0, err
		}
		if err = tx.Commit(); err != nil {
			return nil, 0, err
		}
		item, readErr := s.ByID(ctx, id)
		return item, 0, readErr
	}
	if err != nil {
		return nil, 0, err
	}
	for _, item := range targets {
		if err = s.enqueueOneWith(ctx, tx, id, item, false); err != nil {
			return nil, 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	item, err := s.ByID(ctx, id)
	return item, len(targets), err
}

func lockIncident(ctx context.Context, tx *sql.Tx, incidentID int64) error {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM external_incidents WHERE id=$1 FOR UPDATE`, incidentID).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return errors.New("incident not found")
	} else {
		return err
	}
}

func existingIncidentBroadcast(ctx context.Context, tx *sql.Tx, incidentID, updateID int64) (int64, bool, error) {
	query := `SELECT id FROM broadcasts WHERE kind='incident' AND incident_id=$1`
	args := []any{incidentID}
	if updateID > 0 {
		query = `SELECT id FROM broadcasts WHERE kind='incident_update' AND incident_id=$1 AND incident_update_id=$2`
		args = append(args, updateID)
	}
	var id int64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func productTargetsWith(ctx context.Context, tx *sql.Tx, productIDs []int64, channelName string) ([]target, error) {
	query := `SELECT DISTINCT c.id,c.mattermost_team_id,c.name,c.mattermost_channel_id FROM mattermost_channels c JOIN mattermost_teams t ON t.id=c.mattermost_team_id JOIN mattermost_team_product tp ON tp.mattermost_team_id=t.id JOIN products p ON p.id=tp.product_id WHERE c.is_active=TRUE AND c.sync_status='active' AND t.is_active=TRUE AND t.sync_status='active' AND p.is_active=TRUE AND c.mattermost_channel_id IS NOT NULL AND c.mattermost_channel_id<>'' AND c.mattermost_channel_id NOT LIKE 'temp_%' AND c.name=$1 AND tp.product_id IN (` + placeholders(2, len(productIDs)) + `) ORDER BY c.mattermost_team_id,c.id LIMIT 1001`
	args := []any{channelName}
	for _, id := range productIDs {
		args = append(args, id)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := []target{}
	for rows.Next() {
		var item target
		if err = rows.Scan(&item.ChannelID, &item.TeamID, &item.ChannelName, &item.MattermostChannelID); err != nil {
			return nil, err
		}
		targets = append(targets, item)
	}
	return targets, rows.Err()
}

func successfulRootTargets(ctx context.Context, tx *sql.Tx, rootID int64) ([]target, error) {
	rows, err := tx.QueryContext(ctx, `SELECT team_id,channel_id,COALESCE(mattermost_channel_id,''),channel_name,COALESCE(remote_post_id,'') FROM go_broadcast_deliveries WHERE broadcast_id=$1 AND status='sent' ORDER BY team_id,channel_id NULLS FIRST`, rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := []target{}
	for rows.Next() {
		var item target
		var channelID sql.NullInt64
		if err = rows.Scan(&item.TeamID, &channelID, &item.MattermostChannelID, &item.ChannelName, &item.RootPostID); err != nil {
			return nil, err
		}
		if channelID.Valid {
			item.ChannelID = channelID.Int64
		}
		if item.RootPostID == "" {
			return nil, errors.New("incident root target is missing its post ID")
		}
		targets = append(targets, item)
	}
	return targets, rows.Err()
}
