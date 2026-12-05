import type {
  BackendFreshness,
  BackendMetricValue,
  BackendOverview,
  BackendPerformance,
  BackendRanking,
  BackendStatus,
  BackendTimePoint,
  BackendUserInsight,
  Freshness,
  MetricValue,
  OverviewResponse,
  AttentionRow,
  BreakdownRow,
  CSATSummary,
  PerformanceResponse,
  RankingRow,
  Series,
  SeriesUnit,
  UserInsightsResponse,
} from "./types";

const metric = (
  value: number | null,
  unit = "count",
  available = true,
  reason = "",
): MetricValue => ({ value, unit, available, reason });
const backendMetric = (
  value: BackendMetricValue,
  unit: string,
): MetricValue => ({
  value: value.value,
  previous: value.previous,
  delta_percent: value.delta_percent,
  lower_is_better: value.lower_is_better,
  available: value.available,
  reason: value.reason,
  unit,
});
function validAnalyticsTimestamp(value: string | undefined) {
  if (!value) return undefined;
  const parsed = new Date(value);
  if (!Number.isFinite(parsed.getTime()) || parsed.getUTCFullYear() < 1970) {
    return undefined;
  }
  return value;
}

export const freshness = (
  value: BackendFreshness | undefined,
  timezone: string,
): Freshness => {
  const dataThrough = validAnalyticsTimestamp(value?.data_through);
  const generatedAt = validAnalyticsTimestamp(value?.generated_at);
  const hasGeneratedData = Boolean(dataThrough || generatedAt);
  return {
    data_through: dataThrough,
    generated_at: generatedAt,
    timezone,
    freshness_status: hasGeneratedData ? value?.status : undefined,
    freshness_reason: hasGeneratedData
      ? value?.reason
      : value?.reason || "Analytics data has not been generated yet.",
  };
};
export function formatAnalyticsBucketLabel(bucket: string, granularity = "day", timezone?: string) {
  const date = new Date(bucket);
  const options: Intl.DateTimeFormatOptions = { timeZone: timezone };
  if (granularity === "hour") Object.assign(options, { hour: "2-digit", minute: "2-digit" });
  else if (granularity === "month") Object.assign(options, { month: "short", year: "numeric" });
  else if (granularity === "week") Object.assign(options, { month: "short", day: "numeric" });
  else Object.assign(options, { month: "short", day: "numeric", weekday: "short" });
  return new Intl.DateTimeFormat(undefined, options).format(date);
}

const series = (
  points: BackendTimePoint[] | null | undefined,
  field: keyof BackendTimePoint,
  label: string,
  unit: SeriesUnit = "count",
  yAxisTitle = "Value",
  granularity = "day",
  timezone?: string,
): Series => {
  const rows = points ?? [];
  return {
    labels: rows.map((point) => formatAnalyticsBucketLabel(point.bucket, granularity, timezone)),
    unit,
    xAxisTitle: "Period",
    yAxisTitle,
    datasets: [
      {
        label,
        data: rows.map((point) => {
          const value = point[field];
          return value == null ? null : Number(value);
        }),
      },
    ],
  };
};
const ranks = (
  items: BackendRanking[] | null | undefined,
  field: keyof BackendRanking,
): RankingRow[] =>
  (items ?? [])
    .filter((item) => item[field] != null)
    .map((item) => ({
      id: item.dimension_id,
      name: item.name,
      value: Number(item[field]),
      sample_count: item.sample_count,
    }));
function extremes(
  items: BackendRanking[],
  field: keyof BackendRanking,
  minimumSamples = 5,
) {
  const rows = ranks(items, field).filter(
    (row) => (row.sample_count ?? 0) >= minimumSamples,
  );
  return {
    highest: [...rows]
      .sort((a, b) => (b.value ?? 0) - (a.value ?? 0))
      .slice(0, 10),
    lowest: [...rows]
      .sort((a, b) => (a.value ?? 0) - (b.value ?? 0))
      .slice(0, 10),
  };
}

function operationalMetric(
  value: BackendOverview,
  key: string,
  fallback: number | null,
  unit = "count",
): MetricValue {
  const source = value.metrics?.[key];
  if (!source) return metric(fallback, unit, fallback != null);
  return {
    value: source.value,
    previous: source.previous,
    delta_percent: source.delta_percent,
    available: source.available,
    reason: source.reason,
    unit,
  };
}

function numberValue(value: unknown, fallback = 0) {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : fallback;
}

function mapAttention(value: unknown): AttentionRow[] {
  if (!Array.isArray(value)) return [];
  return value.slice(0, 10).flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const row = item as Record<string, unknown>;
    const id = numberValue(row.id, -1);
    if (id < 0) return [];
    return [
      {
        id,
        reason: String(row.reason || "Needs attention"),
        age_seconds: numberValue(row.age_seconds),
        sender: String(
          row.sender || row.sender_name || row.sender_username || "Unknown",
        ),
        team: String(row.team || row.team_name || ""),
        channel: String(row.channel || row.channel_name || ""),
        assignee: String(row.assignee || row.assigned_to || "Unassigned"),
        thread_url:
          typeof row.thread_url === "string" ? row.thread_url : undefined,
        severity:
          row.severity === "critical" || row.severity === "warning"
            ? row.severity
            : "info",
      },
    ];
  });
}

function mapBreakdown(
  value: unknown,
  fallback: BackendStatus[],
): BreakdownRow[] {
  const rows = Array.isArray(value) ? value : fallback;
  return rows.flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const row = item as Record<string, unknown>;
    const name = String(
      row.name || row.dimension_name || row.dimension_id || "Unknown",
    );
    return [
      {
        id: String(row.id || row.dimension_id || name),
        name,
        scope: (row.scope === "team" || row.scope === "channel"
          ? row.scope
          : "agent") as BreakdownRow["scope"],
        open: numberValue(
          row.open,
          numberValue(row.conversations) - numberValue(row.resolved),
        ),
        waiting: numberValue(row.waiting),
        unanswered: numberValue(row.unanswered),
        incident: numberValue(row.incident),
        unassigned: numberValue(row.unassigned),
        resolved: numberValue(row.resolved),
        first_reply_average_seconds:
          row.first_reply_average_seconds == null
            ? null
            : numberValue(row.first_reply_average_seconds),
        sla_breaches: numberValue(
          row.sla_breaches,
          numberValue(row.sla_errors),
        ),
        sla_compliance_percent:
          row.sla_compliance_percent == null
            ? null
            : numberValue(row.sla_compliance_percent),
        sample_count: numberValue(
          row.sample_count,
          numberValue(row.conversations),
        ),
      },
    ];
  });
}

function mapCSAT(value: unknown): CSATSummary | undefined {
  if (!value || typeof value !== "object") return undefined;
  const source = value as Record<string, unknown>;
  const configured = source.configured === true;
  return {
    configured,
    average: source.average == null ? null : numberValue(source.average),
    coverage_percent:
      source.coverage_percent == null
        ? null
        : numberValue(source.coverage_percent),
    response_count: numberValue(source.response_count),
    eligible_count: numberValue(source.eligible_count),
    low_score_count: numberValue(source.low_score_count),
    distribution: Array.isArray(source.distribution)
      ? source.distribution.map((item) => numberValue(item)).slice(0, 5)
      : undefined,
    reason:
      typeof source.reason === "string"
        ? source.reason
        : configured
          ? undefined
          : "CSAT is not configured.",
  };
}

export function mapOverview(
  value: BackendOverview,
  status: BackendStatus[] = [],
): OverviewResponse {
  const points = value.timeseries ?? [];
  const metrics = {
    open: operationalMetric(value, "open", value.conversations.open),
    waiting: operationalMetric(value, "waiting", value.conversations.waiting),
    unanswered: operationalMetric(
      value,
      "unanswered",
      value.conversations.unanswered,
    ),
    incident: operationalMetric(
      value,
      "incident",
      value.conversations.incident,
    ),
    first_reply_average: operationalMetric(
      value,
      "first_reply_average",
      null,
      "seconds",
    ),
    sla_breaches: operationalMetric(value, "sla_breaches", null),
  };
  const breaches = metrics.sla_breaches.value ?? 0;
  const health =
    breaches > 10 || (metrics.incident.value ?? 0) > 5
      ? "critical"
      : breaches > 0 || (metrics.unanswered.value ?? 0) > 0
        ? "attention"
        : "healthy";
  return {
    ...freshness(value.freshness, value.filter.Timezone),
    metrics,
    health,
    health_reason:
      health === "healthy"
        ? "No active SLA or unanswered risk detected."
        : health === "critical"
          ? "SLA breaches or incidents require immediate action."
          : "There are conversations requiring operational attention.",
    flow: points.length
      ? {
          unit: "count",
          xAxisTitle: "Period",
          yAxisTitle: "Conversations",
          labels: points.map((point) =>
            new Date(point.bucket).toLocaleDateString(),
          ),
          datasets: [
            {
              label: "Created",
              data: points.map((point) =>
                numberValue(point.created, point.conversations),
              ),
              color: "#60a5fa",
            },
            {
              label: "Resolved",
              data: points.map((point) => numberValue(point.resolved)),
              color: "#34d399",
            },
            {
              label: "SLA breaches",
              data: points.map((point) =>
                numberValue(point.sla_breaches, point.first_reply_sla_errors),
              ),
              color: "#f87171",
            },
          ],
        }
      : undefined,
    backlog: points.length
      ? {
          unit: "count",
          xAxisTitle: "Period",
          yAxisTitle: "Open conversations",
          labels: points.map((point) =>
            new Date(point.bucket).toLocaleDateString(),
          ),
          datasets: [
            {
              label: "Open backlog",
              data: points.map((point) =>
                numberValue(point.backlog, point.open),
              ),
              color: "#f59e0b",
            },
          ],
        }
      : undefined,
    attention: mapAttention(value.attention),
    breakdown: mapBreakdown(value.breakdown, status),
    csat: mapCSAT(value.csat),
  };
}

function performanceRows(
  status: BackendStatus[] | null | undefined,
  rankings: BackendRanking[] | null | undefined,
) {
  const rankingByID = new Map(
    (rankings ?? []).map((row) => [String(row.dimension_id), row]),
  );
  return (status ?? []).map((item) => {
    const ranking = rankingByID.get(String(item.dimension_id));
    return {
      id: item.dimension_id,
      name: ranking?.name || item.name || "Not assigned",
      conversations: item.conversations,
      active_owned: Math.max(0, item.conversations - item.resolved),
      waiting: item.waiting,
      incident: item.incident,
      resolved: item.resolved,
      unanswered: item.unanswered,
      first_reply_average: ranking?.first_reply_average_seconds ?? null,
      resolution_average: ranking?.resolution_average_seconds ?? null,
      sla_errors: item.sla_errors,
    };
  });
}

export function mapPerformance(
  summary: BackendPerformance,
  points: BackendTimePoint[] | null | undefined,
  rankings: BackendRanking[] | null | undefined,
  agentStatus: BackendStatus[] | null | undefined,
  granularity = "day",
  timezone?: string,
  agentRankings: BackendRanking[] | null | undefined = rankings,
  teamStatus: BackendStatus[] | null | undefined = [],
  teamRankings: BackendRanking[] | null | undefined = [],
): PerformanceResponse {
  const timePoints = points ?? [];
  const rankingRows = [
    ...(agentRankings ?? rankings ?? []).map((item) => ({
      ...item,
      name: `${item.name} · Agent`,
    })),
    ...(teamRankings ?? []).map((item) => ({
      ...item,
      name: `${item.name} · Team`,
    })),
  ];
  const metrics = {
    first_reply_average: backendMetric(
      summary.first_reply_average_seconds,
      "seconds",
    ),
    resolution_average: backendMetric(
      summary.resolution_average_seconds,
      "seconds",
    ),
    resolved_threads: summary.resolved_threads_comparison
      ? backendMetric(summary.resolved_threads_comparison, "count")
      : metric(summary.resolved_threads),
    csat_average: backendMetric(summary.csat_score_average, "score"),
    csat_coverage: backendMetric(summary.csat_coverage_percent, "percent"),
    first_reply_sla_errors: summary.first_reply_sla_errors_comparison
      ? backendMetric(summary.first_reply_sla_errors_comparison, "count")
      : metric(summary.first_reply_sla_errors),
    resolution_sla_errors: summary.resolution_sla_errors_comparison
      ? backendMetric(summary.resolution_sla_errors_comparison, "count")
      : metric(summary.resolution_sla_errors),
    csat_score_errors: metric(summary.csat_score_errors),
    csat_coverage_errors: metric(summary.csat_coverage_errors),
  };
  return {
    ...freshness(summary.freshness, summary.filter.Timezone),
    metrics,
    csat_configured:
      summary.csat_score_average.available ||
      summary.csat_coverage_percent.available,
    trends: {
      first_reply: series(
        timePoints,
        "first_reply_average_seconds",
        "Average first reply",
        "seconds",
        "Average first reply time",
        granularity,
        timezone,
      ),
      resolution: series(
        timePoints,
        "resolution_average_seconds",
        "Average resolution",
        "seconds",
        "Average resolution time",
        granularity,
        timezone,
      ),
      resolved_threads: series(
        timePoints,
        "resolved",
        "Resolved in period",
        "count",
        "Resolved threads in period",
        granularity,
        timezone,
      ),
      sla_errors: {
        unit: "count",
        xAxisTitle: "Period",
        yAxisTitle: "SLA breaches in period",
        labels: timePoints.map((p) => formatAnalyticsBucketLabel(p.bucket, granularity, timezone)),
        datasets: [
          {
            label: "First reply SLA in period",
            data: timePoints.map((point) => point.first_reply_sla_errors),
          },
          {
            label: "Resolution SLA in period",
            data: timePoints.map((point) => point.resolution_sla_errors),
          },
        ],
      },
      first_reply_sla_errors: series(
        timePoints,
        "first_reply_sla_errors",
        "First reply SLA",
        "count",
        "SLA breaches",
        granularity,
        timezone,
      ),
      resolution_sla_errors: series(
        timePoints,
        "resolution_sla_errors",
        "Resolution SLA",
        "count",
        "SLA breaches",
        granularity,
        timezone,
      ),
    },
    rankings: {
      first_reply: extremes(rankingRows, "first_reply_average_seconds"),
      resolution: extremes(rankingRows, "resolution_average_seconds"),
      csat_score: extremes(rankingRows, "csat_score_average"),
      csat_coverage: extremes(rankingRows, "csat_coverage_percent"),
      resolved_threads: extremes(rankingRows, "resolved_threads", 1),
    },
    owned_threads: performanceRows(agentStatus, agentRankings),
    dimensions: performanceRows(teamStatus, teamRankings),
  };
}

export function mapUserInsights(
  items: BackendUserInsight[] | null | undefined,
  points: BackendTimePoint[] | null | undefined,
  timezone: string,
  scope: string,
): UserInsightsResponse {
  const insightRows = items ?? [];
  const timePoints = points ?? [];
  const rated = insightRows.reduce((sum, item) => sum + item.rated, 0),
    eligible = insightRows.reduce((sum, item) => sum + item.eligible, 0),
    scoreWeight = insightRows.reduce(
      (sum, item) => sum + (item.csat_average ?? 0) * item.rated,
      0,
    );
  const configured = eligible > 0 || rated > 0;
  const rows = insightRows.map((item) => ({
    name: item.name,
    conversations: item.conversations,
    rated_conversations: item.rated,
    csat_average: item.csat_average,
    csat_coverage: item.coverage_percent,
    highest_score: item.highest_score,
    lowest_score: item.lowest_score,
    csat_errors: item.score_errors + item.coverage_errors,
    last_rating: item.last_rating_at,
  }));
  return {
    timezone,
    configured,
    reason: configured
      ? undefined
      : "No CSAT surveys or responses are available yet.",
    metrics: {
      rated_conversations: metric(rated),
      csat_average: metric(
        rated ? scoreWeight / rated : null,
        "score",
        configured,
        "CSAT is not configured",
      ),
      csat_coverage: metric(
        eligible ? (rated / eligible) * 100 : null,
        "percent",
        configured,
        "No eligible surveys",
      ),
      csat_score_errors: metric(
        insightRows.reduce((s, i) => s + i.score_errors, 0),
      ),
      csat_coverage_errors: metric(
        insightRows.reduce((s, i) => s + i.coverage_errors, 0),
      ),
      users_with_ratings: metric(
        scope === "user" ? insightRows.filter((i) => i.rated > 0).length : 0,
      ),
      channels_with_ratings: metric(
        scope === "channel" ? insightRows.filter((i) => i.rated > 0).length : 0,
      ),
      teams_with_ratings: metric(
        scope === "team" ? insightRows.filter((i) => i.rated > 0).length : 0,
      ),
    },
    distribution: { labels: ["1", "2", "3", "4", "5"], datasets: [] },
    trends: {
      score: series(timePoints, "csat_score_average", "CSAT score"),
      coverage: series(timePoints, "csat_coverage_percent", "Coverage"),
    },
    users: scope === "user" ? rows : [],
    channels: scope === "channel" ? rows : [],
    teams: scope === "team" ? rows : [],
  };
}
