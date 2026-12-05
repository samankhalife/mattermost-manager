// Package analytics maintains durable reporting facts and bounded report queries.
package analytics

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultFirstReplyTarget = 15 * time.Minute
	DefaultResolutionTarget = 24 * time.Hour
	DefaultCSATWindow       = 72 * time.Hour
	DefaultMinimumSamples   = 5
	DefaultCoverageSamples  = 10
	MaxPageSize             = 200
	MaxDataPoints           = 400
)

type Scope string

type Lifecycle string

const (
	LifecycleCurrent  Lifecycle = "current"
	LifecycleArchived Lifecycle = "archived"
	LifecycleAll      Lifecycle = "all"
)

const (
	ScopeTotal   Scope = "total"
	ScopeAgent   Scope = "agent"
	ScopeTeam    Scope = "team"
	ScopeChannel Scope = "channel"
	ScopeUser    Scope = "user"
)

type Preset string

const (
	PresetDaily     Preset = "daily"
	PresetWeekly    Preset = "weekly"
	PresetMonthly   Preset = "monthly"
	PresetQuarterly Preset = "quarterly"
	PresetYearly    Preset = "yearly"
	PresetCustom    Preset = "custom"
)

// Filter is shared by all report queries. Ranges are half-open [From, To).
type Filter struct {
	Preset    Preset
	From      time.Time
	To        time.Time
	Timezone  string
	Scope     Scope
	ScopeID   string
	Page      int
	PageSize  int
	Compare   bool
	Lifecycle Lifecycle
}

type ResolvedFilter struct {
	Filter
	Location     *time.Location
	PreviousFrom time.Time
	PreviousTo   time.Time
}

func (f Filter) Resolve(now time.Time) (ResolvedFilter, error) {
	zone := strings.TrimSpace(f.Timezone)
	location := time.Local
	var err error
	if zone == "" {
		zone = location.String()
	} else {
		location, err = time.LoadLocation(zone)
		if err != nil {
			return ResolvedFilter{}, fmt.Errorf("invalid analytics timezone: %w", err)
		}
	}
	f.Timezone = zone
	if f.Scope == "" {
		f.Scope = ScopeTotal
	}
	if f.Lifecycle == "" {
		f.Lifecycle = LifecycleCurrent
	}
	if f.Lifecycle != LifecycleCurrent && f.Lifecycle != LifecycleArchived && f.Lifecycle != LifecycleAll {
		return ResolvedFilter{}, errors.New("invalid analytics lifecycle")
	}
	switch f.Scope {
	case ScopeTotal:
		f.ScopeID = ""
	case ScopeAgent, ScopeTeam, ScopeChannel, ScopeUser:
		if strings.TrimSpace(f.ScopeID) == "" {
			return ResolvedFilter{}, errors.New("scope_id is required for non-total analytics scope")
		}
	default:
		return ResolvedFilter{}, errors.New("invalid analytics scope")
	}
	if f.Preset == "" {
		f.Preset = PresetMonthly
	}
	localNow := now.In(location)
	switch f.Preset {
	case PresetDaily:
		f.From = dayStart(localNow)
		f.To = f.From.AddDate(0, 0, 1)
	case PresetWeekly:
		weekday := (int(localNow.Weekday()) + 6) % 7
		f.From = dayStart(localNow).AddDate(0, 0, -weekday)
		f.To = f.From.AddDate(0, 0, 7)
	case PresetMonthly:
		f.From = time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, location)
		f.To = f.From.AddDate(0, 1, 0)
	case PresetQuarterly:
		month := time.Month((int(localNow.Month())-1)/3*3 + 1)
		f.From = time.Date(localNow.Year(), month, 1, 0, 0, 0, 0, location)
		f.To = f.From.AddDate(0, 3, 0)
	case PresetYearly:
		f.From = time.Date(localNow.Year(), 1, 1, 0, 0, 0, 0, location)
		f.To = f.From.AddDate(1, 0, 0)
	case PresetCustom:
		if f.From.IsZero() || f.To.IsZero() {
			return ResolvedFilter{}, errors.New("from and to are required for a custom analytics range")
		}
	default:
		return ResolvedFilter{}, errors.New("invalid analytics preset")
	}
	f.From, f.To = f.From.UTC(), f.To.UTC()
	if !f.To.After(f.From) {
		return ResolvedFilter{}, errors.New("analytics to must be after from")
	}
	if f.To.Sub(f.From) > 5*366*24*time.Hour {
		return ResolvedFilter{}, errors.New("analytics range cannot exceed five years")
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = 50
	}
	if f.PageSize > MaxPageSize {
		f.PageSize = MaxPageSize
	}
	duration := f.To.Sub(f.From)
	resolved := ResolvedFilter{Filter: f, Location: location}
	resolved.PreviousTo = f.From
	resolved.PreviousFrom = f.From.Add(-duration)
	return resolved, nil
}

func dayStart(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, value.Location())
}

type Freshness struct {
	DataThrough time.Time `json:"data_through"`
	GeneratedAt time.Time `json:"generated_at"`
	Timezone    string    `json:"timezone,omitempty"`
	Granularity string    `json:"granularity,omitempty"`
	Status      string    `json:"status,omitempty"`
}

// Comparison carries the same metric for an equal-length previous period.
type Comparison struct {
	Current       float64  `json:"current"`
	Previous      *float64 `json:"previous,omitempty"`
	DeltaPercent  *float64 `json:"delta_percent,omitempty"`
	LowerIsBetter bool     `json:"lower_is_better,omitempty"`
	Available     bool     `json:"available"`
	Reason        string   `json:"reason,omitempty"`
	SampleCount   int64    `json:"sample_count,omitempty"`
}

type OperationsSummary struct {
	Filter                   Filter     `json:"filter"`
	Open                     Comparison `json:"open"`
	Waiting                  Comparison `json:"waiting"`
	Unread                   Comparison `json:"unread"`
	Incident                 Comparison `json:"incident"`
	Unassigned               Comparison `json:"unassigned"`
	Created                  Comparison `json:"created"`
	Resolved                 Comparison `json:"resolved"`
	ResolvedRatePercent      Comparison `json:"resolved_rate_percent"`
	FirstReplyAverageSeconds Comparison `json:"first_reply_average_seconds"`
	FirstReplySLARisk        Comparison `json:"first_reply_sla_risk"`
	FirstReplySLABreaches    Comparison `json:"first_reply_sla_breaches"`
	FirstReplySLACompliance  Comparison `json:"first_reply_sla_compliance_percent"`
	Freshness                Freshness  `json:"freshness"`
}

type OperationsTimePoint struct {
	Bucket      time.Time `json:"bucket"`
	Created     int64     `json:"created"`
	Resolved    int64     `json:"resolved"`
	Active      int64     `json:"active"`
	Waiting     int64     `json:"waiting"`
	Incident    int64     `json:"incident"`
	OpenBacklog int64     `json:"open_backlog"`
}

type AttentionItem struct {
	NotificationID int64     `json:"notification_id"`
	Reason         string    `json:"reason"`
	Priority       int       `json:"priority"`
	OpenedAt       time.Time `json:"opened_at"`
	AgeSeconds     int64     `json:"age_seconds"`
	Sender         string    `json:"sender"`
	Team           string    `json:"team"`
	Channel        string    `json:"channel"`
	Assignee       string    `json:"assignee,omitempty"`
	ThreadURL      string    `json:"thread_url,omitempty"`
}

type OperationsBreakdown struct {
	DimensionID              string   `json:"dimension_id"`
	Name                     string   `json:"name"`
	Open                     int64    `json:"open"`
	Waiting                  int64    `json:"waiting"`
	Unanswered               int64    `json:"unanswered"`
	Incident                 int64    `json:"incident"`
	Unassigned               int64    `json:"unassigned"`
	Resolved                 int64    `json:"resolved"`
	FirstReplyAverageSeconds *float64 `json:"first_reply_average_seconds"`
	FirstReplySLABreaches    int64    `json:"first_reply_sla_breaches"`
	FirstReplySLACompliance  *float64 `json:"first_reply_sla_compliance_percent"`
	SampleCount              int64    `json:"sample_count"`
}

type CSATSummary struct {
	Configured      bool             `json:"configured"`
	Average         *float64         `json:"average,omitempty"`
	Eligible        int64            `json:"eligible"`
	Responses       int64            `json:"responses"`
	CoveragePercent *float64         `json:"coverage_percent,omitempty"`
	LowScoreCount   int64            `json:"low_score_count"`
	Distribution    map[int]int64    `json:"distribution"`
	Trend           []CSATTrendPoint `json:"trend"`
	Freshness       Freshness        `json:"freshness"`
}

type CSATTrendPoint struct {
	Bucket    time.Time `json:"bucket"`
	Average   *float64  `json:"average,omitempty"`
	Responses int64     `json:"responses"`
}

type CatalogCounts struct {
	Active   int64 `json:"active"`
	Inactive int64 `json:"inactive"`
	Archived int64 `json:"archived,omitempty"`
	Stale    int64 `json:"stale,omitempty"`
}

type ConversationCounts struct {
	Created    int64 `json:"created"`
	Open       int64 `json:"open"`
	Resolved   int64 `json:"resolved"`
	Archived   int64 `json:"archived"`
	Waiting    int64 `json:"waiting"`
	Incident   int64 `json:"incident"`
	Unanswered int64 `json:"unanswered"`
}

type Overview struct {
	Filter        Filter             `json:"filter"`
	Conversations ConversationCounts `json:"conversations"`
	Agents        CatalogCounts      `json:"agents"`
	Teams         CatalogCounts      `json:"teams"`
	Channels      CatalogCounts      `json:"channels"`
	AgentsByTag   []NamedCount       `json:"agents_by_tag"`
	AccessLevels  []NamedCount       `json:"agents_by_access_level"`
	Freshness     Freshness          `json:"freshness"`
}

type NamedCount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// MetricValue represents a current metric and its optional equal-period comparison.
type MetricValue struct {
	Value        *float64 `json:"value"`
	Previous     *float64 `json:"previous,omitempty"`
	DeltaPercent *float64 `json:"delta_percent,omitempty"`
	Available    bool     `json:"available"`
	Reason       string   `json:"reason,omitempty"`
}

// OverviewMetrics contains event KPIs that support previous-period comparison.
type OverviewMetrics struct {
	Created  MetricValue `json:"created"`
	Resolved MetricValue `json:"resolved"`
}

// OverviewTimePoint combines bucket event counts with end-of-bucket state snapshots.
type OverviewTimePoint struct {
	Bucket     time.Time `json:"bucket"`
	Created    int64     `json:"created"`
	Resolved   int64     `json:"resolved"`
	Open       int64     `json:"open"`
	Archived   int64     `json:"archived"`
	Waiting    int64     `json:"waiting"`
	Incident   int64     `json:"incident"`
	Unanswered int64     `json:"unanswered"`
}

// Page describes stable pagination metadata for dimension reports.
type Page struct {
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
	Total   int64 `json:"total"`
}

// StatusPage is the shared paginated envelope for status report rows.
type StatusPage struct {
	Data []StatusRow `json:"data"`
	Page
}

type PerformanceSummary struct {
	Filter                   Filter      `json:"filter"`
	FirstReplyAverageSeconds MetricValue `json:"first_reply_average_seconds"`
	ResolutionAverageSeconds MetricValue `json:"resolution_average_seconds"`
	ResolvedThreads          int64       `json:"resolved_threads"`
	FirstReplySLAErrors      int64       `json:"first_reply_sla_errors"`
	ResolutionSLAErrors      int64       `json:"resolution_sla_errors"`
	CSATScoreAverage         MetricValue `json:"csat_score_average"`
	CSATSatisfactionPercent  MetricValue `json:"csat_satisfaction_percent"`
	CSATCoveragePercent      MetricValue `json:"csat_coverage_percent"`
	CSATScoreErrors          int64       `json:"csat_score_errors"`
	CSATCoverageErrors       int64       `json:"csat_coverage_errors"`
	Freshness                Freshness   `json:"freshness"`
}

type TimePoint struct {
	Bucket                   time.Time `json:"bucket"`
	Conversations            int64     `json:"conversations"`
	Resolved                 int64     `json:"resolved"`
	FirstReplyAverageSeconds *float64  `json:"first_reply_average_seconds"`
	ResolutionAverageSeconds *float64  `json:"resolution_average_seconds"`
	FirstReplySLAErrors      int64     `json:"first_reply_sla_errors"`
	ResolutionSLAErrors      int64     `json:"resolution_sla_errors"`
	CSATScoreAverage         *float64  `json:"csat_score_average"`
	CSATCoveragePercent      *float64  `json:"csat_coverage_percent"`
}

type Ranking struct {
	DimensionID              string   `json:"dimension_id"`
	Name                     string   `json:"name"`
	SampleCount              int64    `json:"sample_count"`
	ResolvedThreads          int64    `json:"resolved_threads"`
	FirstReplyAverageSeconds *float64 `json:"first_reply_average_seconds"`
	ResolutionAverageSeconds *float64 `json:"resolution_average_seconds"`
	CSATScoreAverage         *float64 `json:"csat_score_average"`
	CSATCoveragePercent      *float64 `json:"csat_coverage_percent"`
}

type StatusRow struct {
	DimensionID   string `json:"dimension_id"`
	Name          string `json:"name"`
	Conversations int64  `json:"conversations"`
	Resolved      int64  `json:"resolved"`
	Waiting       int64  `json:"waiting"`
	Incident      int64  `json:"incident"`
	Archived      int64  `json:"archived"`
	Unanswered    int64  `json:"unanswered"`
	SLAErrors     int64  `json:"sla_errors"`
}

type UserInsight struct {
	DimensionID     string     `json:"dimension_id"`
	Name            string     `json:"name"`
	Conversations   int64      `json:"conversations"`
	Eligible        int64      `json:"eligible"`
	Rated           int64      `json:"rated"`
	CSATAverage     *float64   `json:"csat_average"`
	CoveragePercent *float64   `json:"coverage_percent"`
	HighestScore    *int16     `json:"highest_score"`
	LowestScore     *int16     `json:"lowest_score"`
	ScoreErrors     int64      `json:"score_errors"`
	CoverageErrors  int64      `json:"coverage_errors"`
	LastRatingAt    *time.Time `json:"last_rating_at"`
}

type SLASettings struct {
	ID                      int64     `json:"id"`
	Version                 int       `json:"version"`
	Name                    string    `json:"name"`
	FirstReplyTargetSeconds int64     `json:"first_reply_target_seconds"`
	ResolutionTargetSeconds int64     `json:"resolution_target_seconds"`
	EffectiveFrom           time.Time `json:"effective_from"`
}

type ExportJob struct {
	ID            int64      `json:"id"`
	RequestedBy   int64      `json:"requested_by"`
	ReportType    string     `json:"report_type"`
	Format        string     `json:"format"`
	Status        string     `json:"status"`
	RowCount      *int64     `json:"row_count,omitempty"`
	FilePath      string     `json:"-"`
	FileSizeBytes *int64     `json:"file_size_bytes,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	ExpiresAt     time.Time  `json:"expires_at"`
	CreatedAt     time.Time  `json:"created_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
	DownloadURL   string     `json:"download_url,omitempty"`
}
