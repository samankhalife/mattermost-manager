package analytics

import (
	"testing"
	"time"
)

func TestFilterResolvePresetsAndPreviousPeriod(t *testing.T) {
	now := time.Date(2026, 10, 21, 10, 30, 0, 0, time.UTC)
	value, err := (Filter{Preset: PresetWeekly, Timezone: "UTC", Scope: ScopeTotal, Compare: true}).Resolve(now)
	if err != nil {
		t.Fatal(err)
	}
	if value.From != time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC) || value.To != time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("unexpected week: %s - %s", value.From, value.To)
	}
	if value.PreviousFrom != time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC) || value.PreviousTo != value.From {
		t.Fatalf("unexpected previous range: %s - %s", value.PreviousFrom, value.PreviousTo)
	}
}

func TestFilterResolveCustomAndBounds(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	value, err := (Filter{Preset: PresetCustom, From: from, To: to, Scope: ScopeAgent, ScopeID: "7", PageSize: 500, Timezone: "Asia/Tehran"}).Resolve(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if value.PageSize != MaxPageSize || value.Page != 1 || value.ScopeID != "7" {
		t.Fatalf("unexpected resolved filter: %+v", value)
	}
	if _, err := (Filter{Preset: PresetCustom, From: from, To: to, Scope: ScopeAgent}).Resolve(time.Now()); err == nil {
		t.Fatal("expected missing scope ID error")
	}
	if _, err := (Filter{Preset: PresetCustom, From: from, To: from.AddDate(6, 0, 0)}).Resolve(time.Now()); err == nil {
		t.Fatal("expected range bound error")
	}
}

func TestFilterDefaultsToSystemTimezone(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("System", 3*60*60)
	defer func() { time.Local = old }()
	resolved, err := (Filter{Preset: PresetDaily, Scope: ScopeTotal}).Resolve(time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Timezone != "System" || resolved.Location != time.Local {
		t.Fatalf("resolved timezone=%q location=%v", resolved.Timezone, resolved.Location)
	}
}

func TestResolveGroupedFilterAllowsDimensionWithoutEntityID(t *testing.T) {
	resolved, err := resolveGroupedFilter(Filter{Preset: PresetMonthly, Timezone: "UTC", Scope: ScopeAgent}, time.Date(2026, 10, 21, 10, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Scope != ScopeAgent || resolved.ScopeID != "" {
		t.Fatalf("unexpected grouped filter: %+v", resolved)
	}
}

func TestMetricHelpersDoNotFabricateUnavailableValues(t *testing.T) {
	metric := ratioMetric(0, 0, "unavailable")
	if metric.Available || metric.Value != nil || metric.Previous != nil || metric.DeltaPercent != nil || metric.Reason != "unavailable" {
		t.Fatalf("unexpected unavailable metric: %+v", metric)
	}
	value := percentMetric(4, 5, "")
	if !value.Available || value.Value == nil || *value.Value != 80 {
		t.Fatalf("unexpected percentage: %+v", value)
	}
}
