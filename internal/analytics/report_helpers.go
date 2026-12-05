package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func resolveGroupedFilter(filter Filter, now time.Time) (ResolvedFilter, error) {
	groupedScope := filter.Scope
	if groupedScope != ScopeTotal && strings.TrimSpace(filter.ScopeID) == "" {
		filter.Scope = ScopeTotal
		resolved, err := filter.Resolve(now)
		if err != nil {
			return ResolvedFilter{}, err
		}
		resolved.Scope = groupedScope
		resolved.ScopeID = ""
		return resolved, nil
	}
	return filter.Resolve(now)
}

func dailyWhere(filter ResolvedFilter) (string, []any) {
	where := ` WHERE metric_date>=$1::date AND metric_date<$2::date AND dimension_type=$3`
	args := []any{filter.From, filter.To, filter.Scope}
	if filter.Scope != ScopeTotal && strings.TrimSpace(filter.ScopeID) != "" {
		where += fmt.Sprintf(` AND dimension_id=$%d`, len(args)+1)
		args = append(args, filter.ScopeID)
	}
	if filter.Lifecycle != LifecycleAll {
		where += fmt.Sprintf(` AND lifecycle=$%d`, len(args)+1)
		args = append(args, filter.Lifecycle)
	}
	return where, args
}

func (s *Service) namedCounts(ctx context.Context, query string) ([]NamedCount, error) {
	return s.namedCountsArgs(ctx, query)
}
func (s *Service) namedCountsArgs(ctx context.Context, query string, args ...any) ([]NamedCount, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NamedCount
	for rows.Next() {
		var item NamedCount
		if err := rows.Scan(&item.ID, &item.Name, &item.Count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func freshness(through, generated sql.NullTime) Freshness {
	var f Freshness
	if through.Valid {
		f.DataThrough = through.Time
	}
	if generated.Valid {
		f.GeneratedAt = generated.Time
	}
	return f
}
func ratio(sum, count int64) *float64 {
	if count == 0 {
		return nil
	}
	v := float64(sum) / float64(count)
	return &v
}
func percent(part, total int64) *float64 {
	if total == 0 {
		return nil
	}
	v := float64(part) * 100 / float64(total)
	return &v
}
func ratioMetric(sum, count int64, reason string) MetricValue {
	v := ratio(sum, count)
	if v == nil {
		return MetricValue{Available: false, Reason: reason}
	}
	return MetricValue{Value: v, Available: true}
}
func percentMetric(part, total int64, reason string) MetricValue {
	v := percent(part, total)
	if v == nil {
		return MetricValue{Available: false, Reason: reason}
	}
	return MetricValue{Value: v, Available: true}
}
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
