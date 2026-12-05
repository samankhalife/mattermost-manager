import { describe, expect, it } from "vitest";
import {
  AnalyticsRequestEpoch,
  comparisonMetric,
  mapCSATDistribution,
  mapOperationsFlow,
  validateOperationsFilters,
  type BackendOperationsSummary,
} from "./operations";
import type { AnalyticsFilters } from "./types";

const summary: BackendOperationsSummary = {
  filter: {
    Preset: "monthly",
    From: "",
    To: "",
    Timezone: "UTC",
    Scope: "total",
    ScopeID: "",
    Page: 1,
    PageSize: 20,
    Compare: true,
  },
  open: {
    current: 7,
    previous: 5,
    delta_percent: 40,
    lower_is_better: true,
    available: true,
  },
  waiting: {
    current: 2,
    previous: 3,
    delta_percent: -33.3,
    lower_is_better: true,
    available: true,
  },
  unread: { current: 4, lower_is_better: true, available: true },
  unanswered: { current: 3, lower_is_better: true, available: true },
  incident: { current: 1, lower_is_better: true, available: true },
  unassigned: { current: 2, lower_is_better: true, available: true },
  created: { current: 12, available: true },
  resolved: { current: 5, available: true },
  resolved_rate_percent: { current: 41.7, available: true },
  first_reply_average_seconds: {
    current: 90,
    previous: 120,
    delta_percent: -25,
    lower_is_better: true,
    available: true,
    sample_count: 4,
  },
  first_reply_sla_breaches: {
    current: 2,
    lower_is_better: true,
    available: true,
  },
  first_reply_sla_risk: {
    current: 1,
    lower_is_better: true,
    available: true,
  },
  first_reply_sla_compliance_percent: { current: 80, available: true },
  freshness: {
    data_through: "2026-01-02T00:00:00Z",
    generated_at: "2026-01-02T00:10:00Z",
    timezone: "UTC",
    status: "fresh",
  },
};

describe("operations analytics exact backend contract", () => {
  it("maps Comparison with semantic direction and deltas", () => {
    expect(comparisonMetric(summary.open)).toMatchObject({
      value: 7,
      previous: 5,
      delta_percent: 40,
      lower_is_better: true,
    });
    expect(
      comparisonMetric(summary.first_reply_average_seconds, "seconds"),
    ).toMatchObject({
      value: 90,
      lower_is_better: true,
      unit: "seconds",
      sample_count: 4,
    });
  });
  it("maps no-sample metrics as unavailable instead of zero", () => {
    expect(
      comparisonMetric(
        {
          current: 0,
          available: false,
          lower_is_better: true,
          reason: "No answered conversations",
        },
        "seconds",
      ),
    ).toMatchObject({
      value: null,
      available: false,
      reason: "No answered conversations",
    });
  });
  it("maps event and stored operational snapshots into conversation flow", () => {
    const result = mapOperationsFlow([
      {
        bucket: "2026-01-01",
        created: 4,
        resolved: 2,
        active: 6,
        waiting: 3,
        incident: 1,
        open_backlog: 10,
      },
    ]);
    expect(result.flow.datasets.map((item) => item.label)).toEqual([
      "Created",
      "Resolved",
      "Active",
      "Waiting",
      "Incident",
    ]);
    expect(result.flow.datasets.map((item) => item.data)).toEqual([
      [4],
      [2],
      [6],
      [3],
      [1],
    ]);
    expect(result.backlog.datasets[0].data).toEqual([10]);
  });
  it("maps CSAT map distribution to fixed 1..5 buckets", () => {
    expect(mapCSATDistribution({ "5": 3, "2": 1 })).toEqual([0, 1, 0, 0, 3]);
  });
  it("invalidates stale request epochs", () => {
    const epoch = new AnalyticsRequestEpoch();
    const first = epoch.begin();
    const second = epoch.begin();
    expect(epoch.isCurrent(first)).toBe(false);
    expect(epoch.isCurrent(second)).toBe(true);
  });
});

describe("analytics filter validation", () => {
  const filters: AnalyticsFilters = {
    preset: "monthly",
    from: "2026-01-01",
    to: "2026-01-31",
    timezone: "UTC",
    scope: "total",
    scope_id: "",
    compare: false,
    lifecycle: "current",
  };
  it("requires an entity for scoped reports", () =>
    expect(validateOperationsFilters({ ...filters, scope: "agent" })).toContain(
      "entity",
    ));
  it("rejects reversed and overlong custom ranges", () => {
    expect(
      validateOperationsFilters({
        ...filters,
        preset: "custom",
        from: "2026-02-01",
        to: "2026-01-01",
      }),
    ).toContain("before");
    expect(
      validateOperationsFilters({
        ...filters,
        preset: "custom",
        from: "2010-01-01",
        to: "2026-01-01",
      }),
    ).toContain("five years");
  });
  it("accepts a valid scoped filter", () =>
    expect(
      validateOperationsFilters({
        ...filters,
        scope: "team",
        scope_id: "team-1",
      }),
    ).toBe(""));
});
