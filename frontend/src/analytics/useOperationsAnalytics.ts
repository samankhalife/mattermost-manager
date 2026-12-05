import { computed, onMounted, reactive, ref } from "vue";
import { apiFetch, HttpError } from "../api/client";
import { analyticsQuery, useAnalyticsFilters } from "./useAnalyticsFilters";
import {
  AnalyticsRequestEpoch,
  comparisonMetric,
  mapOperationsFlow,
  validateOperationsFilters,
  type BackendAttentionItem,
  type BackendOperationsBreakdown,
  type BackendOperationsList,
  type BackendOperationsSummary,
  type BackendOperationsTimePoint,
  type OperationsBreakdownRow,
} from "./operations";
import type {
  AnalyticsOptions,
  AnalyticsScope,
  ExportJob,
  ExportState,
  Freshness,
  MetricValue,
  Series,
} from "./types";

export type OperationsAnalyticsState = {
  metrics: Record<string, MetricValue>;
  flow?: Series;
  backlog?: Series;
  attention: BackendAttentionItem[];
  breakdown: OperationsBreakdownRow[];
  freshness?: Freshness;
  health: "healthy" | "attention" | "critical" | "unknown";
  health_reason: string;
};

function message(cause: unknown) {
  return cause instanceof HttpError && cause.status === 403
    ? "You do not have permission to view this analytics section."
    : cause instanceof Error
      ? cause.message
      : "Analytics unavailable";
}
function freshness(value?: {
  data_through?: string;
  generated_at?: string;
  timezone?: string;
  status?: "fresh" | "delayed" | "stale";
}): Freshness | undefined {
  return value
    ? {
        data_through: value.data_through,
        generated_at: value.generated_at,
        timezone: value.timezone,
        freshness_status: value.status,
      }
    : undefined;
}

export function useOperationsAnalytics() {
  const data = ref<OperationsAnalyticsState>();
  const options = ref<AnalyticsOptions>({
    agents: [],
    teams: [],
    channels: [],
    users: [],
  });
  const loading = ref(true);
  const errors = reactive<Record<string, string>>({});
  const exporting = ref(false);
  const exportState = ref<ExportState>({ status: "idle" });
  const epoch = new AnalyticsRequestEpoch();
  const { filters, apply: applyFilterState, reset: resetFilterState } =
    useAnalyticsFilters(load);
  filters.lifecycle = "current";

  async function loadOptions() {
    if (filters.scope === "total") return;
    try {
      const result = await apiFetch<{
        data: Array<{ id: string; name: string }>;
      }>(`/api/v1/analytics/options?scope=${filters.scope}&limit=100`);
      options.value = {
        ...options.value,
        [`${filters.scope}s`]: (result.data ?? []).map((item) => ({
          label: item.name,
          value: item.id,
        })),
      };
    } catch {
      /* Options do not block aggregate data. */
    }
  }
  async function safe<T>(
    key: string,
    request: () => Promise<T>,
    requestID: number,
  ) {
    try {
      const result = await request();
      if (epoch.isCurrent(requestID)) errors[key] = "";
      return result;
    } catch (cause) {
      if (epoch.isCurrent(requestID)) errors[key] = message(cause);
      return undefined;
    }
  }
  async function load() {
    const validation = validateOperationsFilters(filters);
    if (validation) {
      errors.filters = validation;
      return;
    }
    errors.filters = "";
    const requestID = epoch.begin();
    loading.value = true;
    await loadOptions();
    const query = analyticsQuery(filters).toString();
    const [summary, timeseries, attention, agents, teams, channels] =
      await Promise.all([
        safe(
          "summary",
          () =>
            apiFetch<BackendOperationsSummary>(
              `/api/v1/analytics/operations/summary?${query}`,
            ),
          requestID,
        ),
        safe(
          "timeseries",
          () =>
            apiFetch<BackendOperationsList<BackendOperationsTimePoint>>(
              `/api/v1/analytics/operations/timeseries?${query}`,
            ),
          requestID,
        ),
        safe(
          "attention",
          () =>
            apiFetch<BackendOperationsList<BackendAttentionItem>>(
              `/api/v1/analytics/operations/attention?${query}&limit=10`,
            ),
          requestID,
        ),
        safe(
          "breakdown_agent",
          () =>
            apiFetch<BackendOperationsList<BackendOperationsBreakdown>>(
              `/api/v1/analytics/operations/breakdown?${query}&dimension=agent&minimum_samples=5&limit=50`,
            ),
          requestID,
        ),
        safe(
          "breakdown_team",
          () =>
            apiFetch<BackendOperationsList<BackendOperationsBreakdown>>(
              `/api/v1/analytics/operations/breakdown?${query}&dimension=team&minimum_samples=5&limit=50`,
            ),
          requestID,
        ),
        safe(
          "breakdown_channel",
          () =>
            apiFetch<BackendOperationsList<BackendOperationsBreakdown>>(
              `/api/v1/analytics/operations/breakdown?${query}&dimension=channel&minimum_samples=5&limit=50`,
            ),
          requestID,
        ),
      ]);
    if (!epoch.isCurrent(requestID)) return;
    const metrics: Record<string, MetricValue> = summary
      ? {
          open: comparisonMetric(summary.open),
          waiting: comparisonMetric(summary.waiting),
          unread: comparisonMetric(summary.unread ?? summary.unanswered),
          incident: comparisonMetric(summary.incident),
          first_reply_average: comparisonMetric(
            summary.first_reply_average_seconds,
            "seconds",
          ),
          sla_risk: comparisonMetric(
            summary.first_reply_sla_risk ?? summary.first_reply_sla_breaches,
          ),
        }
      : {};
    const flow = timeseries ? mapOperationsFlow(timeseries.data) : undefined;
    const breakdown: OperationsBreakdownRow[] = [
      ...(agents?.data ?? []).map((row) => ({
        ...row,
        scope: "agent" as const,
      })),
      ...(teams?.data ?? []).map((row) => ({ ...row, scope: "team" as const })),
      ...(channels?.data ?? []).map((row) => ({
        ...row,
        scope: "channel" as const,
      })),
    ];
    const breaches =
      summary?.first_reply_sla_risk?.current ??
      summary?.first_reply_sla_breaches.current ??
      0;
    const incidents = summary?.incident.current ?? 0;
    const unread = summary?.unread?.current ?? summary?.unanswered?.current ?? 0;
    const health = !summary
      ? "unknown"
      : breaches > 10 || incidents > 5
        ? "critical"
        : breaches > 0 || unread > 0
          ? "attention"
          : "healthy";
    data.value = {
      metrics,
      flow: flow?.flow,
      backlog: flow?.backlog,
      attention: attention?.data ?? [],
      breakdown,
      freshness: freshness(
        summary?.freshness ?? timeseries?.freshness ?? attention?.freshness,
      ),
      health,
      health_reason:
        health === "unknown"
          ? "Operations health is unavailable because the summary could not be loaded."
          : health === "healthy"
            ? "No active SLA or unread risk detected."
            : health === "critical"
              ? "SLA breaches or incidents require immediate action."
              : "There are unread conversations or SLA risks requiring attention.",
    };
    loading.value = false;
  }
  async function refreshAttention() {
    const validation = validateOperationsFilters(filters);
    if (validation) {
      errors.filters = validation;
      return;
    }
    const query = analyticsQuery(filters).toString();
    const attention = await apiFetch<BackendOperationsList<BackendAttentionItem>>(
      `/api/v1/analytics/operations/attention?${query}&limit=10`,
    );
    errors.attention = "";
    if (!data.value) return;
    data.value = {
      ...data.value,
      attention: attention.data ?? [],
      freshness: freshness(attention.freshness) ?? data.value.freshness,
    };
  }
  async function apply() {
    filters.lifecycle = "current";
    const validation = validateOperationsFilters(filters);
    if (validation) {
      errors.filters = validation;
      return;
    }
    await applyFilterState();
  }
  async function reset() {
    await resetFilterState();
    filters.lifecycle = "current";
  }
  async function createExport(format: "csv" | "xlsx") {
    exporting.value = true;
    exportState.value = { status: "queued", message: "Export queued" };
    try {
      const job = await apiFetch<ExportJob>("/api/v1/analytics/exports", {
        method: "POST",
        body: JSON.stringify({
          report_type: "overview",
          format,
          preset: filters.preset,
          from:
            filters.preset === "custom"
              ? new Date(filters.from).toISOString()
              : undefined,
          to:
            filters.preset === "custom"
              ? new Date(new Date(filters.to).getTime() + 86400000).toISOString()
              : undefined,
          timezone: filters.timezone,
          scope: filters.scope,
          scope_id: filters.scope_id,
          compare: filters.compare,
        }),
      });
      for (let attempt = 0; attempt < 20; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 1000));
        const current = await apiFetch<ExportJob>(
          `/api/v1/analytics/exports/${job.id}`,
        );
        exportState.value = {
          status: current.status,
          message:
            current.status === "running"
              ? "Generating export"
              : current.status === "completed"
                ? "Export completed"
                : "Export queued",
          download_url: current.download_url,
        };
        if (current.status === "completed") break;
        if (current.status === "failed")
          throw new Error(current.last_error || "Export failed");
      }
    } catch (cause) {
      exportState.value = { status: "failed", message: message(cause) };
    } finally {
      exporting.value = false;
    }
  }
  const error = computed(() => errors.filters || errors.summary || "");
  onMounted(() => {
    void load();
  });
  return {
    data,
    options,
    filters,
    loading,
    errors,
    error,
    exporting,
    exportState,
    apply,
    reset,
    load,
    refreshAttention,
    createExport,
  };
}
