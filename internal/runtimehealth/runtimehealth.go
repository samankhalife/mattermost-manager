// Package runtimehealth persists process heartbeats independently from application workload.
package runtimehealth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const maxErrorLength = 2000

// ProcessType identifies one independently running backend role.
type ProcessType string

const (
	API       ProcessType = "api"
	Worker    ProcessType = "worker"
	Ingester  ProcessType = "ingester"
	Processor ProcessType = "processor"
)

// Instance is the persisted operational state of one process replica.
type Instance struct {
	ProcessType   ProcessType
	InstanceID    string
	StartedAt     time.Time
	HeartbeatAt   time.Time
	Status        string
	LastSuccessAt sql.NullTime
	LastErrorAt   sql.NullTime
	LastError     string
	Metadata      json.RawMessage
	StoppedAt     sql.NullTime
}

// Reporter owns heartbeat and lifecycle updates for one process instance.
type Reporter struct {
	db         *sql.DB
	process    ProcessType
	instanceID string
	interval   time.Duration
}

// NewReporter validates the stable identity used for heartbeat upserts.
func NewReporter(db *sql.DB, process ProcessType, instanceID string, interval time.Duration) (*Reporter, error) {
	if db == nil {
		return nil, errors.New("runtime health reporter requires a database")
	}
	if strings.TrimSpace(string(process)) == "" || strings.TrimSpace(instanceID) == "" {
		return nil, errors.New("runtime health reporter requires process type and instance ID")
	}
	if interval <= 0 {
		return nil, errors.New("runtime health heartbeat interval must be positive")
	}
	return &Reporter{db: db, process: process, instanceID: instanceID, interval: interval}, nil
}

// Register creates or resets the replica lifecycle without preserving stale terminal state.
func (r *Reporter) Register(ctx context.Context, metadata any) error {
	body, err := marshalMetadata(metadata)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO runtime_process_instances(process_type,instance_id,started_at,heartbeat_at,status,metadata,stopped_at,last_error_at,last_error) VALUES($1,$2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'starting',$3::jsonb,NULL,NULL,NULL) ON CONFLICT(process_type,instance_id) DO UPDATE SET started_at=CURRENT_TIMESTAMP,heartbeat_at=CURRENT_TIMESTAMP,status='starting',metadata=EXCLUDED.metadata,stopped_at=NULL,last_success_at=NULL,last_error_at=NULL,last_error=NULL`, r.process, r.instanceID, body)
	return wrap("register runtime process", err)
}

// Run marks the process running, refreshes its heartbeat, and records graceful shutdown.
func (r *Reporter) Run(ctx context.Context) error {
	if err := r.setStatus(ctx, "running"); err != nil {
		return err
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			stopCtx, cancel := context.WithTimeout(context.Background(), r.interval)
			err := r.Stop(stopCtx)
			cancel()
			return err
		case <-ticker.C:
			if err := r.Heartbeat(ctx); err != nil {
				return err
			}
		}
	}
}

// Heartbeat proves liveness even while the process has no work to claim.
func (r *Reporter) Heartbeat(ctx context.Context) error {
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID)
	return requireRow("heartbeat runtime process", result, err)
}

// RecordSuccess records operational progress without changing process liveness semantics.
func (r *Reporter) RecordSuccess(ctx context.Context, metadata any) error {
	body, err := marshalMetadata(metadata)
	if err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,last_success_at=CURRENT_TIMESTAMP,last_error_at=NULL,last_error=NULL,metadata=metadata || $3::jsonb WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID, body)
	return requireRow("record runtime process success", result, err)
}

// RecordError stores a bounded diagnostic while leaving the replica available for retries.
func (r *Reporter) RecordError(ctx context.Context, cause error, metadata any) error {
	body, err := marshalMetadata(metadata)
	if err != nil {
		return err
	}
	message := ""
	if cause != nil {
		message = cause.Error()
		if len(message) > maxErrorLength {
			message = message[:maxErrorLength]
		}
	}
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,last_error_at=CURRENT_TIMESTAMP,last_error=NULLIF($3,''),metadata=metadata || $4::jsonb WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID, message, body)
	return requireRow("record runtime process error", result, err)
}

// SetDisabled distinguishes intentional shutdown from a failed or missing process.
func (r *Reporter) SetDisabled(ctx context.Context, metadata any) error {
	body, err := marshalMetadata(metadata)
	if err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,status='disabled',metadata=metadata || $3::jsonb WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID, body)
	return requireRow("disable runtime process", result, err)
}

// Stop leaves an explicit terminal marker so stale heartbeat classification is unambiguous.
func (r *Reporter) Stop(ctx context.Context) error {
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,status='stopped',stopped_at=CURRENT_TIMESTAMP WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID)
	return requireRow("stop runtime process", result, err)
}

func (r *Reporter) setStatus(ctx context.Context, status string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE runtime_process_instances SET heartbeat_at=CURRENT_TIMESTAMP,status=$3 WHERE process_type=$1 AND instance_id=$2 AND stopped_at IS NULL`, r.process, r.instanceID, status)
	return requireRow("update runtime process status", result, err)
}

// ListInstances returns all known replicas, including stopped entries for diagnostics.
func ListInstances(ctx context.Context, db *sql.DB) ([]Instance, error) {
	rows, err := db.QueryContext(ctx, `SELECT process_type,instance_id,started_at,heartbeat_at,status,last_success_at,last_error_at,COALESCE(last_error,''),metadata,stopped_at FROM runtime_process_instances ORDER BY process_type,heartbeat_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list runtime process instances: %w", err)
	}
	defer rows.Close()
	var instances []Instance
	for rows.Next() {
		var item Instance
		if err := rows.Scan(&item.ProcessType, &item.InstanceID, &item.StartedAt, &item.HeartbeatAt, &item.Status, &item.LastSuccessAt, &item.LastErrorAt, &item.LastError, &item.Metadata, &item.StoppedAt); err != nil {
			return nil, fmt.Errorf("scan runtime process instance: %w", err)
		}
		instances = append(instances, item)
	}
	return instances, rows.Err()
}

func marshalMetadata(metadata any) ([]byte, error) {
	if metadata == nil {
		return []byte(`{}`), nil
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("marshal runtime process metadata: %w", err)
	}
	if len(body) == 0 || string(body) == "null" {
		return []byte(`{}`), nil
	}
	return body, nil
}

func requireRow(operation string, result sql.Result, err error) error {
	if err != nil {
		return wrap(operation, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return wrap(operation, err)
	}
	if rows != 1 {
		return fmt.Errorf("%s: runtime process instance is not registered", operation)
	}
	return nil
}

func wrap(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
