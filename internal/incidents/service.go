package incidents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	DB      *sql.DB
	Adapter CachetAdapter
}

func New(db *sql.DB) *Service { return &Service{DB: db} }

const sourceSelect = `SELECT id,name,base_url,source_type,enabled,sync_interval_seconds,request_timeout_seconds,include_resolved,last_sync_at,last_success_at,last_error_at,COALESCE(last_error,'') FROM incident_sources`

func scanSource(row interface{ Scan(...any) error }) (Source, error) {
	var v Source
	err := row.Scan(&v.ID, &v.Name, &v.BaseURL, &v.SourceType, &v.Enabled, &v.SyncIntervalSeconds, &v.RequestTimeoutSeconds, &v.IncludeResolved, &v.LastSyncAt, &v.LastSuccessAt, &v.LastErrorAt, &v.LastError)
	return v, err
}
func (s *Service) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.DB.QueryContext(ctx, sourceSelect+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		v, e := scanSource(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Service) Source(ctx context.Context, id int64) (Source, error) {
	return scanSource(s.DB.QueryRowContext(ctx, sourceSelect+` WHERE id=$1`, id))
}
func validateInput(in SourceInput) error {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.BaseURL) == "" {
		return errors.New("source name and base URL are required")
	}
	if in.SourceType == "" {
		return errors.New("source type is required")
	}
	if in.SyncIntervalSeconds < 60 || in.SyncIntervalSeconds > 86400 {
		return errors.New("sync interval must be between 60 and 86400 seconds")
	}
	if in.RequestTimeoutSeconds < 1 || in.RequestTimeoutSeconds > 60 {
		return errors.New("request timeout must be between 1 and 60 seconds")
	}
	return nil
}
func (s *Service) CreateSource(ctx context.Context, in SourceInput, actor int64) (Source, error) {
	if err := validateInput(in); err != nil {
		return Source{}, err
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `INSERT INTO incident_sources(name,base_url,source_type,enabled,sync_interval_seconds,request_timeout_seconds,include_resolved,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8) RETURNING id`, in.Name, in.BaseURL, in.SourceType, in.Enabled, in.SyncIntervalSeconds, in.RequestTimeoutSeconds, in.IncludeResolved, actor).Scan(&id)
	if err != nil {
		return Source{}, err
	}
	return s.Source(ctx, id)
}
func (s *Service) UpdateSource(ctx context.Context, id int64, in SourceInput, actor int64) (Source, error) {
	if err := validateInput(in); err != nil {
		return Source{}, err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE incident_sources SET name=$2,base_url=$3,source_type=$4,enabled=$5,sync_interval_seconds=$6,request_timeout_seconds=$7,include_resolved=$8,updated_by=$9,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, in.Name, in.BaseURL, in.SourceType, in.Enabled, in.SyncIntervalSeconds, in.RequestTimeoutSeconds, in.IncludeResolved, actor)
	if err != nil {
		return Source{}, err
	}
	return s.Source(ctx, id)
}
func (s *Service) Sync(ctx context.Context, id int64) (SyncResult, error) {
	source, err := s.Source(ctx, id)
	if err != nil {
		return SyncResult{}, err
	}
	now := time.Now().UTC()
	items, err := s.Adapter.ListIncidents(ctx, source)
	if err != nil {
		_, _ = s.DB.ExecContext(ctx, `UPDATE incident_sources SET last_sync_at=$2,last_error_at=$2,last_error=$3 WHERE id=$1`, id, now, err.Error())
		return SyncResult{}, err
	}
	result := SyncResult{}
	for _, item := range items {
		var incidentID int64
		err = s.DB.QueryRowContext(ctx, `INSERT INTO external_incidents(source_id,external_id,title,status,severity,source_url,started_at,resolved_at,source_updated_at,raw_hash,last_seen_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11) ON CONFLICT(source_id,external_id) DO UPDATE SET title=EXCLUDED.title,status=EXCLUDED.status,severity=EXCLUDED.severity,source_url=EXCLUDED.source_url,started_at=EXCLUDED.started_at,resolved_at=EXCLUDED.resolved_at,source_updated_at=EXCLUDED.source_updated_at,raw_hash=EXCLUDED.raw_hash,last_seen_at=EXCLUDED.last_seen_at,updated_at=EXCLUDED.updated_at RETURNING id`, id, item.ExternalID, item.Title, item.Status, item.Severity, item.SourceURL, item.StartedAt, item.ResolvedAt, item.UpdatedAt, item.RawHash, now).Scan(&incidentID)
		if err != nil {
			return result, err
		}
		result.IncidentsUpdated++
		for _, up := range item.Updates {
			var created int
			err = s.DB.QueryRowContext(ctx, `INSERT INTO external_incident_updates(incident_id,external_id,status,message,published_at,raw_hash) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(incident_id,external_id) DO NOTHING RETURNING id`, incidentID, up.ExternalID, up.Status, up.Message, up.PublishedAt, up.RawHash).Scan(&created)
			if err == nil && created > 0 {
				result.UpdatesCreated++
			}
		}
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE incident_sources SET last_sync_at=$2,last_success_at=$2,last_error_at=NULL,last_error=NULL WHERE id=$1`, id, now)
	return result, err
}
func (s *Service) Incidents(ctx context.Context) ([]Incident, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT i.id,i.source_id,i.external_id,i.title,i.status,i.severity,COALESCE(i.source_url,''),i.started_at,i.resolved_at,i.source_updated_at,i.first_seen_at,i.last_seen_at,COUNT(u.id),MAX(u.id) FROM external_incidents i LEFT JOIN external_incident_updates u ON u.incident_id=i.id GROUP BY i.id ORDER BY COALESCE(i.source_updated_at,i.updated_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		var v Incident
		var latest sql.NullInt64
		if err = rows.Scan(&v.ID, &v.SourceID, &v.ExternalID, &v.Title, &v.Status, &v.Severity, &v.SourceURL, &v.StartedAt, &v.ResolvedAt, &v.SourceUpdatedAt, &v.FirstSeenAt, &v.LastSeenAt, &v.UpdatesCount, &latest); err != nil {
			return nil, err
		}
		if latest.Valid {
			var u Update
			err = s.DB.QueryRowContext(ctx, `SELECT id,incident_id,external_id,status,message,published_at FROM external_incident_updates WHERE id=$1`, latest.Int64).Scan(&u.ID, &u.IncidentID, &u.ExternalID, &u.Status, &u.Message, &u.PublishedAt)
			if err != nil {
				return nil, err
			}
			v.LatestUpdate = &u
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Service) Updates(ctx context.Context, id int64) ([]Update, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,incident_id,external_id,status,message,published_at FROM external_incident_updates WHERE incident_id=$1 ORDER BY published_at DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Update
	for rows.Next() {
		var v Update
		if err = rows.Scan(&v.ID, &v.IncidentID, &v.ExternalID, &v.Status, &v.Message, &v.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Service) Incident(ctx context.Context, id int64) (Incident, error) {
	items, err := s.Incidents(ctx)
	if err != nil {
		return Incident{}, err
	}
	for _, v := range items {
		if v.ID == id {
			return v, nil
		}
	}
	return Incident{}, fmt.Errorf("incident not found")
}
