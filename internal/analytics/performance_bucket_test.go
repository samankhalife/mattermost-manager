package analytics

import (
	"testing"
	"time"
)

func TestPerformanceBucketPresets(t *testing.T) {
	base := ResolvedFilter{Filter: Filter{From: time.Now().Add(-24 * time.Hour), To: time.Now()}}
	cases := []struct {
		preset Preset
		want   string
	}{
		{PresetDaily, "hour"}, {PresetWeekly, "day"}, {PresetMonthly, "day"}, {PresetQuarterly, "week"}, {PresetYearly, "month"},
	}
	for _, tc := range cases {
		base.Preset = tc.preset
		if got := performanceBucket(base).Granularity; got != tc.want {
			t.Errorf("performanceBucket(%s)=%s want %s", tc.preset, got, tc.want)
		}
	}
}

func TestPerformanceBucketCustomThresholds(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		duration time.Duration
		want     string
	}{{24 * time.Hour, "hour"}, {7 * 24 * time.Hour, "day"}, {90 * 24 * time.Hour, "week"}, {365 * 24 * time.Hour, "month"}} {
		resolved := ResolvedFilter{Filter: Filter{Preset: PresetCustom, From: now.Add(-tc.duration), To: now}}
		if got := performanceBucket(resolved).Granularity; got != tc.want {
			t.Errorf("duration %s got %s want %s", tc.duration, got, tc.want)
		}
	}
}

func TestFactScopeTotalBindsTypedParameter(t *testing.T) {
	query, args := factScope(ResolvedFilter{Filter: Filter{Scope: ScopeTotal}}, "f", 4)
	if query != " AND $4::text=''" {
		t.Fatalf("factScope total query = %q", query)
	}
	if len(args) != 1 || args[0] != "" {
		t.Fatalf("factScope total args = %#v", args)
	}
}
