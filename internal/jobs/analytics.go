package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/queue"
)

const (
	defaultAnalyticsFactBatch    = 200
	maxAnalyticsFactBatch        = 2000
	analyticsRefreshInterval     = time.Minute
	analyticsRebuildInterval     = time.Hour
	analyticsInitialBackfillDays = 30
)

type analyticsRefreshFactsPayload struct {
	AfterID   int64 `json:"after_id"`
	BatchSize int   `json:"batch_size"`
}

type analyticsRebuildDailyPayload struct {
	Date string `json:"date"`
}

type analyticsRebuildRangePayload struct {
	Date string `json:"date"`
	To   string `json:"to"`
}

type analyticsOperationsSnapshotPayload struct {
	Date     string `json:"date"`
	Timezone string `json:"timezone"`
}

// SeedAnalyticsMaintenance idempotently starts refresh polling and an initial daily backfill.
func (h Handlers) SeedAnalyticsMaintenance(ctx context.Context, now time.Time) error {
	if h.Analytics == nil || h.Queue == nil || h.Queue.DB == nil {
		return errors.New("analytics maintenance is unavailable")
	}
	now = now.UTC()
	refreshKey := analyticsRefreshKey(now)
	if err := h.enqueueAnalyticsAt(ctx, "analytics_refresh_facts", refreshKey, analyticsRefreshFactsPayload{BatchSize: defaultAnalyticsFactBatch}, 8, now); err != nil {
		return err
	}
	if err := h.enqueueAnalyticsAt(ctx, "analytics_rebuild_daily", analyticsDailyKey(now), analyticsRebuildDailyPayload{Date: now.Format("2006-01-02")}, 8, now); err != nil {
		return err
	}
	from := now.AddDate(0, 0, -analyticsInitialBackfillDays+1)
	if err := h.enqueueAnalyticsAt(ctx, "analytics_rebuild_range", "analytics:rebuild:initial:"+now.Format("2006-01-02"), analyticsRebuildRangePayload{Date: from.Format("2006-01-02"), To: now.Format("2006-01-02")}, 8, now); err != nil {
		return err
	}
	return h.scheduleNextOperationsSnapshot(ctx, now)
}

// RefreshAnalyticsFacts refreshes one bounded fact batch and durably schedules its continuation.
func (h Handlers) RefreshAnalyticsFacts(ctx context.Context, job queue.Job) error {
	if h.Analytics == nil || h.Queue == nil {
		return errors.New("analytics fact refresh is unavailable")
	}
	var payload analyticsRefreshFactsPayload
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return fmt.Errorf("decode analytics fact refresh payload: %w", err)
		}
	}
	if payload.AfterID < 0 {
		return errors.New("analytics fact refresh after_id must not be negative")
	}
	if payload.BatchSize < 1 {
		payload.BatchSize = defaultAnalyticsFactBatch
	}
	if payload.BatchSize > maxAnalyticsFactBatch {
		payload.BatchSize = maxAnalyticsFactBatch
	}
	next, processed, err := h.Analytics.RefreshFacts(ctx, payload.AfterID, payload.BatchSize)
	if err != nil {
		return err
	}
	if processed >= payload.BatchSize {
		key := fmt.Sprintf("%s:after:%d", job.IdempotencyKey, next)
		return h.Queue.Enqueue(ctx, "analytics_refresh_facts", key, analyticsRefreshFactsPayload{AfterID: next, BatchSize: payload.BatchSize}, 8)
	}
	available := h.analyticsNow().Add(analyticsRefreshInterval)
	return h.enqueueAnalyticsAt(ctx, "analytics_refresh_facts", analyticsRefreshKey(available), analyticsRefreshFactsPayload{AfterID: next, BatchSize: payload.BatchSize}, 8, available)
}

// RebuildAnalyticsDaily recomputes one UTC daily partition and schedules the next refresh.
func (h Handlers) RebuildAnalyticsDaily(ctx context.Context, job queue.Job) error {
	if h.Analytics == nil || h.Queue == nil {
		return errors.New("analytics daily rebuild is unavailable")
	}
	var payload analyticsRebuildDailyPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode analytics daily rebuild payload: %w", err)
	}
	date, err := analyticsDate(payload.Date)
	if err != nil {
		return err
	}
	if err := h.Analytics.RebuildDaily(ctx, date); err != nil {
		return err
	}
	available := h.analyticsNow().Add(analyticsRebuildInterval)
	return h.enqueueAnalyticsAt(ctx, "analytics_rebuild_daily", analyticsDailyKey(available), analyticsRebuildDailyPayload{Date: available.Format("2006-01-02")}, 8, available)
}

// RebuildAnalyticsRange rebuilds one day and durably advances through a bounded date range.
func (h Handlers) RebuildAnalyticsRange(ctx context.Context, job queue.Job) error {
	if h.Analytics == nil || h.Queue == nil {
		return errors.New("analytics range rebuild is unavailable")
	}
	var payload analyticsRebuildRangePayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode analytics range rebuild payload: %w", err)
	}
	date, err := analyticsDate(payload.Date)
	if err != nil {
		return err
	}
	to, err := analyticsDate(payload.To)
	if err != nil {
		return errors.New("analytics range rebuild to must be YYYY-MM-DD")
	}
	if date.After(to) {
		return errors.New("analytics range rebuild date must not exceed to")
	}
	if err := h.Analytics.RebuildDaily(ctx, date); err != nil {
		return err
	}
	next := date.AddDate(0, 0, 1)
	if next.After(to) {
		return nil
	}
	key := fmt.Sprintf("analytics:range:%s:date:%s", to.Format("2006-01-02"), next.Format("2006-01-02"))
	return h.Queue.Enqueue(ctx, "analytics_rebuild_range", key, analyticsRebuildRangePayload{Date: next.Format("2006-01-02"), To: to.Format("2006-01-02")}, 8)
}

// CaptureOperationsSnapshot finalizes yesterday in the dashboard timezone and schedules the next capture.
func (h Handlers) CaptureOperationsSnapshot(ctx context.Context, job queue.Job) error {
	if h.Analytics == nil || h.Queue == nil {
		return errors.New("operations snapshot maintenance is unavailable")
	}
	var payload analyticsOperationsSnapshotPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode operations snapshot payload: %w", err)
	}
	date, err := analyticsDate(payload.Date)
	if err != nil {
		return err
	}
	if payload.Timezone == "" {
		payload.Timezone = "Asia/Tehran"
	}
	if err := h.Analytics.CaptureOperationsSnapshot(ctx, date, payload.Timezone); err != nil {
		return err
	}
	return h.scheduleNextOperationsSnapshot(ctx, h.analyticsNow())
}

func (h Handlers) scheduleNextOperationsSnapshot(ctx context.Context, now time.Time) error {
	const timezone = "Asia/Tehran"
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	localNow := now.In(location)
	nextCapture := time.Date(localNow.Year(), localNow.Month(), localNow.Day()+1, 0, 5, 0, 0, location)
	completedDate := nextCapture.AddDate(0, 0, -1)
	key := "analytics:operations:snapshot:" + completedDate.Format("2006-01-02")
	payload := analyticsOperationsSnapshotPayload{Date: completedDate.Format("2006-01-02"), Timezone: timezone}
	return h.enqueueAnalyticsAt(ctx, "analytics_capture_operations_snapshot", key, payload, 8, nextCapture.UTC())
}

func (h Handlers) enqueueAnalyticsAt(ctx context.Context, typ, key string, payload any, maxAttempts int, available time.Time) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal analytics job payload: %w", err)
	}
	_, err = h.Queue.DB.ExecContext(ctx, `INSERT INTO go_outbox_jobs (job_type,idempotency_key,payload,max_attempts,available_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (idempotency_key) DO NOTHING`, typ, key, body, maxAttempts, available.UTC())
	return err
}

func (h Handlers) analyticsNow() time.Time {
	if h.Queue != nil && h.Queue.Now != nil {
		return h.Queue.Now().UTC()
	}
	return time.Now().UTC()
}

func analyticsRefreshKey(at time.Time) string {
	return "analytics:facts:poll:" + at.UTC().Truncate(analyticsRefreshInterval).Format("20060102T1504")
}

func analyticsDailyKey(at time.Time) string {
	return "analytics:daily:poll:" + at.UTC().Truncate(analyticsRebuildInterval).Format("20060102T15")
}

func analyticsDate(value string) (time.Time, error) {
	date, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, errors.New("analytics daily rebuild date must be YYYY-MM-DD")
	}
	return date.UTC(), nil
}
