import type {
  AnalyticsFilters,
  BackendFilter,
  BackendFreshness,
  MetricValue,
  Series,
} from "./types";

export type BackendComparison = {
  current: number;
  previous?: number;
  delta_percent?: number;
  lower_is_better?: boolean;
  available: boolean;
  reason?: string;
  sample_count?: number;
};
export type BackendOperationsSummary = {
  filter: BackendFilter;
  open: BackendComparison;
  waiting: BackendComparison;
  unread: BackendComparison;
  unanswered?: BackendComparison;
  incident: BackendComparison;
  unassigned: BackendComparison;
  created: BackendComparison;
  resolved: BackendComparison;
  resolved_rate_percent: BackendComparison;
  first_reply_average_seconds: BackendComparison;
  first_reply_sla_breaches: BackendComparison;
  first_reply_sla_risk?: BackendComparison;
  first_reply_sla_compliance_percent: BackendComparison;
  freshness: BackendFreshness;
};
export type BackendOperationsTimePoint = {
  bucket: string;
  created: number;
  resolved: number;
  active: number;
  waiting: number;
  incident: number;
  open_backlog: number;
};
export type BackendAttentionItem = {
  notification_id: number;
  reason: string;
  priority: number;
  opened_at: string;
  age_seconds: number;
  sender: string;
  team: string;
  channel: string;
  assignee?: string;
  thread_url?: string;
};
export type BackendOperationsBreakdown = {
  dimension_id: string;
  name: string;
  open: number;
  waiting: number;
  unanswered: number;
  incident: number;
  unassigned: number;
  resolved: number;
  first_reply_average_seconds?: number | null;
  first_reply_sla_breaches: number;
  first_reply_sla_compliance_percent?: number | null;
  sample_count: number;
};
export type BackendCSATTrend = {
  bucket: string;
  average?: number | null;
  responses: number;
};
export type BackendOperationsCSAT = {
  configured: boolean;
  average?: number | null;
  eligible: number;
  responses: number;
  coverage_percent?: number | null;
  low_score_count: number;
  distribution: Record<string, number>;
  trend: BackendCSATTrend[];
  freshness: BackendFreshness;
};
export type BackendOperationsList<T> = {
  filter: BackendFilter;
  data: T[];
  freshness: BackendFreshness;
};
export type OperationsBreakdownRow = BackendOperationsBreakdown & {
  scope: "agent" | "team" | "channel";
};

export function comparisonMetric(
  value: BackendComparison,
  unit = "count",
): MetricValue {
  return {
    value: value.available ? value.current : null,
    previous: value.previous,
    delta_percent: value.delta_percent,
    lower_is_better: value.lower_is_better,
    sample_count: value.sample_count,
    reason: value.reason,
    unit,
    available: value.available,
  };
}

export function mapOperationsFlow(points: BackendOperationsTimePoint[]): {
  flow: Series;
  backlog: Series;
} {
  const labels = points.map((point) =>
    new Date(point.bucket).toLocaleDateString(),
  );
  return {
    flow: {
      labels,
      datasets: [
        {
          label: "Created",
          data: points.map((point) => point.created),
          color: "#60a5fa",
        },
        {
          label: "Resolved",
          data: points.map((point) => point.resolved),
          color: "#34d399",
        },
        {
          label: "Active",
          data: points.map((point) => point.active),
          color: "#a78bfa",
        },
        {
          label: "Waiting",
          data: points.map((point) => point.waiting),
          color: "#fbbf24",
        },
        {
          label: "Incident",
          data: points.map((point) => point.incident),
          color: "#f87171",
        },
      ],
    },
    backlog: {
      labels,
      datasets: [
        {
          label: "Open backlog",
          data: points.map((point) => point.open_backlog),
          color: "#f59e0b",
        },
      ],
    },
  };
}

export function mapCSATDistribution(
  distribution: Record<string, number> | undefined,
) {
  return [1, 2, 3, 4, 5].map((score) =>
    Number(distribution?.[String(score)] ?? 0),
  );
}

export function validateOperationsFilters(filters: AnalyticsFilters) {
  if (filters.scope !== "total" && !filters.scope_id)
    return "Select an entity for the chosen scope.";
  if (filters.preset === "custom") {
    const from = new Date(`${filters.from}T00:00:00Z`);
    const to = new Date(`${filters.to}T00:00:00Z`);
    if (!Number.isFinite(from.getTime()) || !Number.isFinite(to.getTime()))
      return "Choose a valid custom date range.";
    if (from > to) return "The From date must be before the To date.";
    if ((to.getTime() - from.getTime()) / 86400000 > 366 * 5)
      return "Custom ranges cannot exceed five years.";
  }
  return "";
}

export class AnalyticsRequestEpoch {
  private value = 0;
  begin() {
    return ++this.value;
  }
  isCurrent(id: number) {
    return id === this.value;
  }
  reset() {
    this.value++;
  }
}
