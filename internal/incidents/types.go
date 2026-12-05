// Package incidents synchronizes external status-page incidents into the manager.
package incidents

import "time"

type Source struct {
	ID                    int64      `json:"id"`
	Name                  string     `json:"name"`
	BaseURL               string     `json:"base_url"`
	SourceType            string     `json:"source_type"`
	Enabled               bool       `json:"enabled"`
	SyncIntervalSeconds   int        `json:"sync_interval_seconds"`
	RequestTimeoutSeconds int        `json:"request_timeout_seconds"`
	IncludeResolved       bool       `json:"include_resolved"`
	LastSyncAt            *time.Time `json:"last_sync_at,omitempty"`
	LastSuccessAt         *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt           *time.Time `json:"last_error_at,omitempty"`
	LastError             string     `json:"last_error,omitempty"`
}

type SourceInput struct {
	Name                  string `json:"name"`
	BaseURL               string `json:"base_url"`
	SourceType            string `json:"source_type"`
	Enabled               bool   `json:"enabled"`
	SyncIntervalSeconds   int    `json:"sync_interval_seconds"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	IncludeResolved       bool   `json:"include_resolved"`
}

type Update struct {
	ID          int64     `json:"id"`
	IncidentID  int64     `json:"incident_id"`
	ExternalID  string    `json:"external_id"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
	PublishedAt time.Time `json:"published_at"`
}

type Incident struct {
	ID              int64      `json:"id"`
	SourceID        int64      `json:"source_id"`
	ExternalID      string     `json:"external_id"`
	Title           string     `json:"title"`
	Status          string     `json:"status"`
	Severity        string     `json:"severity"`
	SourceURL       string     `json:"source_url"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	SourceUpdatedAt *time.Time `json:"source_updated_at,omitempty"`
	FirstSeenAt     time.Time  `json:"first_seen_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	UpdatesCount    int        `json:"updates_count"`
	LatestUpdate    *Update    `json:"latest_update,omitempty"`
}

type ExternalUpdate struct {
	ExternalID  string
	Status      string
	Message     string
	PublishedAt time.Time
	RawHash     string
}

type ExternalIncident struct {
	ExternalID string
	Title      string
	Status     string
	Severity   string
	SourceURL  string
	StartedAt  *time.Time
	ResolvedAt *time.Time
	UpdatedAt  *time.Time
	RawHash    string
	Updates    []ExternalUpdate
}

type SyncResult struct {
	IncidentsCreated int `json:"incidents_created"`
	IncidentsUpdated int `json:"incidents_updated"`
	UpdatesCreated   int `json:"updates_created"`
}
