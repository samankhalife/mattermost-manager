import { describe, expect, it } from "vitest";
import { freshness, mapPerformance } from "./mappers";

describe("analytics freshness mapping", () => {
  it("rejects zero-value timestamps and does not report fresh", () => {
    expect(
      freshness(
        {
          data_through: "0001-01-01T00:00:00Z",
          generated_at: "0001-01-01T00:00:00Z",
          status: "fresh",
        },
        "Asia/Tehran",
      ),
    ).toEqual({
      data_through: undefined,
      generated_at: undefined,
      timezone: "Asia/Tehran",
      freshness_status: undefined,
      freshness_reason: "Analytics data has not been generated yet.",
    });
  });

  it("preserves valid timestamps and backend status", () => {
    expect(
      freshness(
        {
          data_through: "2026-10-24T12:00:00Z",
          generated_at: "2026-10-24T12:01:00Z",
          status: "delayed",
          reason: "Refresh is running.",
        },
        "Asia/Tehran",
      ),
    ).toEqual({
      data_through: "2026-10-24T12:00:00Z",
      generated_at: "2026-10-24T12:01:00Z",
      timezone: "Asia/Tehran",
      freshness_status: "delayed",
      freshness_reason: "Refresh is running.",
    });
  });
});

describe("performance mapping", () => {
  it("describes time and count axes for chart consumers", () => {
    const metric = { value: 10, available: true };
    const result = mapPerformance(
      {
        filter: {
          Preset: "monthly",
          From: "2026-11-01T00:00:00Z",
          To: "2026-12-01T00:00:00Z",
          Timezone: "UTC",
          Scope: "total",
          ScopeID: "",
          Page: 1,
          PageSize: 50,
          Compare: false,
        },
        first_reply_average_seconds: metric,
        resolution_average_seconds: metric,
        resolved_threads: 1,
        first_reply_sla_errors: 0,
        resolution_sla_errors: 0,
        csat_score_average: metric,
        csat_satisfaction_percent: metric,
        csat_coverage_percent: metric,
        csat_score_errors: 0,
        csat_coverage_errors: 0,
        freshness: {},
      },
      [
        {
          bucket: "2026-11-01T00:00:00Z",
          conversations: 1,
          resolved: 1,
          first_reply_average_seconds: 30,
          resolution_average_seconds: 60,
          first_reply_sla_errors: 0,
          resolution_sla_errors: 0,
          csat_score_average: null,
          csat_coverage_percent: null,
        },
      ],
      [],
      [],
    );

    expect(result.trends?.first_reply).toMatchObject({
      unit: "seconds",
      xAxisTitle: "Period",
      yAxisTitle: "Average first reply time",
    });
    expect(result.trends?.sla_errors).toMatchObject({
      unit: "count",
      yAxisTitle: "SLA breaches in period",
    });
    expect(result.trends?.first_reply.datasets[0]).toMatchObject({
      label: "Average first reply",
      data: [30],
    });
  });

  it("preserves missing duration points instead of drawing zero values", () => {
    const metric = { value: null, available: false };
    const result = mapPerformance(
      {
        filter: {
          Preset: "monthly",
          From: "2026-11-01T00:00:00Z",
          To: "2026-12-01T00:00:00Z",
          Timezone: "UTC",
          Scope: "total",
          ScopeID: "",
          Page: 1,
          PageSize: 50,
          Compare: false,
        },
        first_reply_average_seconds: metric,
        resolution_average_seconds: metric,
        resolved_threads: 0,
        first_reply_sla_errors: 1,
        resolution_sla_errors: 0,
        csat_score_average: metric,
        csat_satisfaction_percent: metric,
        csat_coverage_percent: metric,
        csat_score_errors: 0,
        csat_coverage_errors: 0,
        freshness: {},
      },
      [
        {
          bucket: "2026-11-01T00:00:00Z",
          conversations: 1,
          resolved: 0,
          first_reply_average_seconds: null,
          resolution_average_seconds: null,
          first_reply_sla_errors: 1,
          resolution_sla_errors: 0,
          csat_score_average: null,
          csat_coverage_percent: null,
        },
      ],
      [],
      [],
    );
    expect(result.trends?.first_reply.datasets[0].data).toEqual([null]);
  });

  it("keeps duration averages and count totals scoped to each bucket", () => {
    const metric = { value: 10, available: true };
    const points = [
      {
        bucket: "2026-11-01T00:00:00Z",
        conversations: 1,
        resolved: 10,
        first_reply_average_seconds: 30,
        resolution_average_seconds: 60,
        first_reply_sla_errors: 1,
        resolution_sla_errors: 0,
        csat_score_average: null,
        csat_coverage_percent: null,
      },
      {
        bucket: "2026-11-02T00:00:00Z",
        conversations: 1,
        resolved: 2,
        first_reply_average_seconds: 45,
        resolution_average_seconds: 90,
        first_reply_sla_errors: 0,
        resolution_sla_errors: 1,
        csat_score_average: null,
        csat_coverage_percent: null,
      },
      {
        bucket: "2026-11-03T00:00:00Z",
        conversations: 1,
        resolved: 0,
        first_reply_average_seconds: null,
        resolution_average_seconds: null,
        first_reply_sla_errors: 2,
        resolution_sla_errors: 3,
        csat_score_average: null,
        csat_coverage_percent: null,
      },
    ];
    const result = mapPerformance(
      {
        filter: { Preset: "monthly", From: "2026-11-01T00:00:00Z", To: "2026-12-01T00:00:00Z", Timezone: "UTC", Scope: "total", ScopeID: "", Page: 1, PageSize: 50, Compare: false },
        first_reply_average_seconds: metric, resolution_average_seconds: metric,
        resolved_threads: 12, first_reply_sla_errors: 3, resolution_sla_errors: 4,
        csat_score_average: metric, csat_satisfaction_percent: metric,
        csat_coverage_percent: metric, csat_score_errors: 0, csat_coverage_errors: 0,
        freshness: {},
      },
      points,
      [],
      [],
    );
    expect(result.trends?.first_reply.datasets[0].data).toEqual([30, 45, null]);
    expect(result.trends?.resolution.datasets[0].data).toEqual([60, 90, null]);
    expect(result.trends?.resolved_threads.datasets[0]).toMatchObject({
      label: "Resolved in period",
      data: [10, 2, 0],
    });
    expect(result.trends?.sla_errors.datasets[0]).toMatchObject({
      label: "First reply SLA in period",
      data: [1, 0, 2],
    });
    expect(result.trends?.sla_errors.datasets[1]).toMatchObject({
      label: "Resolution SLA in period",
      data: [0, 1, 3],
    });
  });

  it("keeps agent and team datasets distinct and joins ranking averages", () => {
    const metric = { value: 10, available: true };
    const summary = {
      filter: { Preset: "monthly", From: "2026-11-01T00:00:00Z", To: "2026-12-01T00:00:00Z", Timezone: "UTC", Scope: "total", ScopeID: "", Page: 1, PageSize: 50, Compare: false },
      first_reply_average_seconds: metric, resolution_average_seconds: metric,
      resolved_threads: 1, first_reply_sla_errors: 0, resolution_sla_errors: 0,
      csat_score_average: metric, csat_satisfaction_percent: metric,
      csat_coverage_percent: metric, csat_score_errors: 0, csat_coverage_errors: 0,
      freshness: {},
    };
    const result = mapPerformance(
      summary,
      [],
      [],
      [{ dimension_id: "a1", name: "Agent One", conversations: 8, resolved: 2, waiting: 1, incident: 0, archived: 2, unanswered: 1, sla_errors: 1 }],
      "day",
      "UTC",
      [{ dimension_id: "a1", name: "Agent One", sample_count: 6, resolved_threads: 2, first_reply_average_seconds: 90, resolution_average_seconds: 600, csat_score_average: null, csat_coverage_percent: null }],
      [{ dimension_id: "t1", name: "Team One", conversations: 12, resolved: 3, waiting: 2, incident: 1, archived: 3, unanswered: 2, sla_errors: 2 }],
      [{ dimension_id: "t1", name: "Team One", sample_count: 8, resolved_threads: 3, first_reply_average_seconds: 120, resolution_average_seconds: 900, csat_score_average: null, csat_coverage_percent: null }],
    );
    expect(result.owned_threads?.[0]).toMatchObject({ name: "Agent One", active_owned: 6, first_reply_average: 90, resolution_average: 600 });
    expect(result.dimensions?.[0]).toMatchObject({ name: "Team One", active_owned: 9, first_reply_average: 120, resolution_average: 900 });
  });

  it("labels empty agent dimensions as not assigned", () => {
    const metric = { value: null, available: false };
    const result = mapPerformance(
      {
        filter: { Preset: "monthly", From: "2026-11-01T00:00:00Z", To: "2026-12-01T00:00:00Z", Timezone: "UTC", Scope: "total", ScopeID: "", Page: 1, PageSize: 50, Compare: false },
        first_reply_average_seconds: metric, resolution_average_seconds: metric,
        resolved_threads: 0, first_reply_sla_errors: 0, resolution_sla_errors: 0,
        csat_score_average: metric, csat_satisfaction_percent: metric,
        csat_coverage_percent: metric, csat_score_errors: 0, csat_coverage_errors: 0,
        freshness: {},
      },
      [],
      [],
      [{ dimension_id: "", name: "", conversations: 3, resolved: 0, waiting: 1, incident: 0, archived: 0, unanswered: 2, sla_errors: 0 }],
    );
    expect(result.owned_threads?.[0].name).toBe("Not assigned");
  });

  it("keeps one-sample archived thread rankings while filtering reply averages", () => {
    const metric = { value: 10, available: true };
    const result = mapPerformance(
      { filter: { Preset: "daily", From: "2026-11-01T00:00:00Z", To: "2026-11-02T00:00:00Z", Timezone: "UTC", Scope: "total", ScopeID: "", Page: 1, PageSize: 50, Compare: false }, first_reply_average_seconds: metric, resolution_average_seconds: metric, resolved_threads: 0, first_reply_sla_errors: 0, resolution_sla_errors: 0, csat_score_average: metric, csat_satisfaction_percent: metric, csat_coverage_percent: metric, csat_score_errors: 0, csat_coverage_errors: 0, freshness: {} },
      [],
      [{ dimension_id: "1", name: "Low sample", sample_count: 1, resolved_threads: 1, first_reply_average_seconds: 5, resolution_average_seconds: 10, csat_score_average: null, csat_coverage_percent: null }],
      [],
    );
    expect(result.rankings?.first_reply.highest).toEqual([]);
    expect(result.rankings?.resolved_threads.highest).toMatchObject([
      { name: "Low sample · Agent", value: 1 },
    ]);
  });
});
