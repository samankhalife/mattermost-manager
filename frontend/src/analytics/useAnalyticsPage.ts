import { onMounted, ref, watch } from "vue";
import { apiBlob, apiFetch, HttpError } from "../api/client";
import { analyticsQuery, useAnalyticsFilters } from "./useAnalyticsFilters";
import { mapOverview, mapPerformance, mapUserInsights } from "./mappers";
import type {
  AnalyticsOptions,
  AnalyticsScope,
  BackendList,
  BackendOverview,
  BackendPerformance,
  BackendRanking,
  BackendStatus,
  BackendTimeseries,
  BackendUserInsight,
  ExportJob,
  ExportState,
  OverviewResponse,
  PerformanceResponse,
  UserInsightsResponse,
} from "./types";

async function optionsFor(scope: AnalyticsScope) {
  if (scope === "total") return [];
  const response = await apiFetch<{
    data: Array<{ id: string; name: string }>;
  }>(`/api/v1/analytics/options?scope=${scope}&limit=100`);
  return (response.data ?? []).map((item) => ({
    label: item.name,
    value: item.id,
  }));
}
export function useAnalyticsPage<T>(endpoint: string, report: string) {
  const data = ref<T>();
  const options = ref<AnalyticsOptions>({
    agents: [],
    teams: [],
    channels: [],
    users: [],
  });
  const loading = ref(true);
  const error = ref("");
  const exporting = ref(false);
  const exportState = ref<ExportState>({ status: "idle" });
  let loadEpoch = 0;
  const { filters, apply: applyFilters, reset } = useAnalyticsFilters(load);
  async function apply() {
    error.value = "";
    try {
      if (filters.scope !== "total" && !filters.scope_id) {
        throw new Error("Select an entity for the chosen scope before applying filters.");
      }
      await applyFilters();
    } catch (cause) {
      error.value =
        cause instanceof Error ? cause.message : "Invalid analytics filters";
    }
  }
  async function loadOptions() {
    try {
      const items = await optionsFor(filters.scope);
      options.value = { ...options.value, [`${filters.scope}s`]: items };
    } catch {
      /* Preserve previously loaded options. */
    }
  }
  async function refresh() {
    loading.value = true;
    error.value = "";
    try {
      const job = await apiFetch<{ id: number; status: string }>(
        "/api/v1/analytics/refresh",
        { method: "POST" },
      );
      for (let attempt = 0; attempt < 30; attempt++) {
        const status = await apiFetch<{
          status: string;
          last_error?: string;
        }>(`/api/v1/analytics/refresh/${job.id}`);
        if (status.status === "succeeded") {
          await load();
          return;
        }
        if (status.status === "failed")
          throw new Error(status.last_error || "Analytics refresh failed");
        await new Promise((resolve) => setTimeout(resolve, 1000));
      }
      throw new Error("Analytics refresh is still queued");
    } catch (cause) {
      error.value =
        cause instanceof Error ? cause.message : "Unable to refresh analytics";
    } finally {
      loading.value = false;
    }
  }
  async function load() {
    const epoch = ++loadEpoch;
    loading.value = true;
    error.value = "";
    try {
      await loadOptions();
      if (epoch !== loadEpoch) return;
      const query = analyticsQuery(filters);
      if (report === "overview") {
        const [overview, status] = await Promise.all([
          apiFetch<BackendOverview>(`${endpoint}?${query}`),
          apiFetch<BackendList<BackendStatus>>(
            `/api/v1/analytics/performance/status?${query}`,
          ),
        ]);
        if (epoch === loadEpoch)
          data.value = mapOverview(overview, status.data) as T;
      } else if (report === "performance") {
        const rankingQuery = new URLSearchParams(query);
        if (filters.scope === "total") {
          rankingQuery.set("scope", "agent");
          rankingQuery.delete("scope_id");
        }
        rankingQuery.set("minimum_samples", "1");
        const agentQuery = new URLSearchParams(query);
        agentQuery.set("scope", "agent");
        agentQuery.delete("scope_id");
        agentQuery.set("minimum_samples", "1");
        const teamQuery = new URLSearchParams(query);
        teamQuery.set("scope", "team");
        teamQuery.delete("scope_id");
        teamQuery.set("minimum_samples", "1");
        const [summary, time, rank, agentRank, agentStatus, teamRank, teamStatus] =
          await Promise.all([
            apiFetch<BackendPerformance>(`${endpoint}?${query}`),
            apiFetch<BackendTimeseries>(
              `/api/v1/analytics/performance/timeseries?${query}`,
            ),
            apiFetch<BackendList<BackendRanking>>(
              `/api/v1/analytics/performance/rankings?${rankingQuery}`,
            ),
            apiFetch<BackendList<BackendRanking>>(
              `/api/v1/analytics/performance/rankings?${agentQuery}`,
            ),
            apiFetch<BackendList<BackendStatus>>(
              `/api/v1/analytics/performance/status?${agentQuery}`,
            ),
            apiFetch<BackendList<BackendRanking>>(
              `/api/v1/analytics/performance/rankings?${teamQuery}`,
            ),
            apiFetch<BackendList<BackendStatus>>(
              `/api/v1/analytics/performance/status?${teamQuery}`,
            ),
          ]);
        if (epoch === loadEpoch)
          data.value = mapPerformance(
            summary,
            time.data,
            rank.data,
            agentStatus.data,
            time.granularity || time.freshness?.granularity || "day",
            time.timezone || time.freshness?.timezone || summary.filter.Timezone,
            agentRank.data,
            teamStatus.data,
            teamRank.data,
          ) as T;
      } else {
        const scope =
          filters.scope === "total" || filters.scope === "agent"
            ? "user"
            : filters.scope;
        const scoped = new URLSearchParams(query);
        scoped.set("scope", scope);
        if (scope !== filters.scope) scoped.delete("scope_id");
        const trendQuery = new URLSearchParams(query);
        if (filters.scope === "agent") {
          trendQuery.set("scope", "total");
          trendQuery.delete("scope_id");
        }
        const [insights, time] = await Promise.all([
          apiFetch<BackendList<BackendUserInsight>>(
            `/api/v1/analytics/user-insights/breakdown?${scoped}`,
          ),
          apiFetch<BackendTimeseries>(
            `/api/v1/analytics/user-insights/timeseries?${trendQuery}`,
          ),
        ]);
        if (epoch === loadEpoch)
          data.value = mapUserInsights(
            insights.data,
            time.data,
            filters.timezone,
            scope,
          ) as T;
      }
    } catch (cause) {
      if (epoch !== loadEpoch) return;
      error.value =
        cause instanceof HttpError && cause.status === 404
          ? "Analytics backend is not available yet."
          : cause instanceof HttpError && cause.status === 403
            ? "You do not have permission to view this analytics scope."
            : cause instanceof Error
              ? cause.message
              : "Analytics unavailable";
    } finally {
      if (epoch === loadEpoch) loading.value = false;
    }
  }
  async function createExport(format: "csv" | "xlsx") {
    exporting.value = true;
    exportState.value = { status: "queued", message: "Export queued" };
    try {
      const body = {
        report_type: report,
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
        lifecycle: filters.lifecycle,
      };
      const job = await apiFetch<ExportJob>("/api/v1/analytics/exports", {
        method: "POST",
        body: JSON.stringify(body),
      });
      if (job.id) {
        const completed = await pollExport(job.id);
        if (completed.download_url) await downloadExport(completed.download_url);
      }
    } catch (cause) {
      const message =
        cause instanceof Error ? cause.message : "Unable to create export";
      error.value = message;
      exportState.value = { status: "failed", message };
    } finally {
      exporting.value = false;
    }
  }
  async function downloadExport(path: string) {
    const { blob, filename } = await apiBlob(path);
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = filename || `analytics-${report}`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(url);
  }
  async function pollExport(id: number): Promise<ExportJob> {
    for (let attempt = 0; attempt < 20; attempt++) {
      await new Promise((resolve) => setTimeout(resolve, 1000));
      const job = await apiFetch<ExportJob>(`/api/v1/analytics/exports/${id}`);
      exportState.value = {
        status: job.status,
        message:
          job.status === "running" ? "Generating export" : "Export queued",
        download_url: job.download_url,
      };
      if (job.status === "completed") {
        exportState.value = {
          status: "completed",
          message: job.download_url
            ? "Export ready to download"
            : "Export completed",
          download_url: job.download_url,
        };
        return job;
      }
      if (job.status === "failed")
        throw new Error(job.last_error || "Export failed");
    }
    throw new Error("Export is queued; file generation is not available yet.");
  }
  watch(
    () => filters.scope,
    () => {
      void loadOptions();
    },
  );
  onMounted(() => {
    void load();
  });
  return {
    data,
    options,
    loading,
    error,
    exporting,
    exportState,
    filters,
    apply,
    reset,
    load,
    refresh,
    createExport,
  };
}
export type { OverviewResponse, PerformanceResponse, UserInsightsResponse };
