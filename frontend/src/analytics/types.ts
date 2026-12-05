export type AnalyticsPreset =
  | "daily"
  | "weekly"
  | "monthly"
  | "quarterly"
  | "yearly"
  | "custom";
export type AnalyticsScope = "total" | "agent" | "team" | "channel" | "user";
export type AnalyticsLifecycle = "current" | "archived" | "all";
export type AnalyticsFilters = {
  preset: AnalyticsPreset;
  from: string;
  to: string;
  timezone: string;
  scope: AnalyticsScope;
  scope_id: string;
  compare: boolean;
  lifecycle: AnalyticsLifecycle;
};
export type AnalyticsOption = { label: string; value: string | number };
export type AnalyticsOptions = {
  agents: AnalyticsOption[];
  teams: AnalyticsOption[];
  channels: AnalyticsOption[];
  users: AnalyticsOption[];
  timezones?: string[];
};
export type MetricValue = {
  value: number | null;
  previous?: number | null;
  delta_percent?: number | null;
  lower_is_better?: boolean;
  unit?: string;
  available?: boolean;
  reason?: string;
  sample_count?: number;
};
export type SeriesUnit = "seconds" | "count" | "percent" | "score";
export type Series = {
  labels: string[];
  unit?: SeriesUnit;
  xAxisTitle?: string;
  yAxisTitle?: string;
  datasets: Array<{ label: string; data: Array<number | null>; color?: string }>;
};
export type RankingRow = {
  id?: string | number;
  name: string;
  value: number | null;
  sample_count?: number;
  secondary?: string;
};
export type Freshness = {
  data_through?: string;
  generated_at?: string;
  timezone?: string;
  freshness_status?: "fresh" | "delayed" | "stale";
  freshness_reason?: string;
};
export type AttentionRow = {
  id: number;
  reason: string;
  age_seconds?: number;
  sender?: string;
  team?: string;
  channel?: string;
  assignee?: string;
  thread_url?: string;
  severity?: "info" | "warning" | "critical";
};
export type BreakdownRow = {
  id: string | number;
  name: string;
  scope: "agent" | "team" | "channel";
  open: number;
  waiting: number;
  unanswered: number;
  incident: number;
  unassigned?: number;
  resolved: number;
  first_reply_average_seconds?: number | null;
  sla_breaches: number;
  sla_compliance_percent?: number | null;
  sample_count: number;
};
export type CSATSummary = {
  configured: boolean;
  average?: number | null;
  coverage_percent?: number | null;
  response_count?: number;
  eligible_count?: number;
  low_score_count?: number;
  distribution?: number[];
  trend?: Series;
  reason?: string;
};
export type ExportState = {
  status: "idle" | "queued" | "running" | "completed" | "failed";
  message?: string;
  download_url?: string;
};
export type BackendFilter = {
  Preset: string;
  From: string;
  To: string;
  Timezone: string;
  Scope: string;
  ScopeID: string;
  Page: number;
  PageSize: number;
  Compare: boolean;
  Lifecycle?: string;
};
export type BackendFreshness = {
  data_through?: string;
  generated_at?: string;
  timezone?: string;
  granularity?: "hour" | "day" | "week" | "month";
  status?: "fresh" | "delayed" | "stale";
  reason?: string;
};
export type BackendCatalogCounts = {
  active: number;
  inactive: number;
  archived?: number;
  stale?: number;
};
export type BackendConversationCounts = {
  created: number;
  open: number;
  resolved: number;
  archived: number;
  waiting: number;
  incident: number;
  unanswered: number;
};
export type BackendNamedCount = { id: string; name: string; count: number };
export type BackendMetricValue = {
  value: number | null;
  previous?: number | null;
  delta_percent?: number | null;
  lower_is_better?: boolean;
  available: boolean;
  reason?: string;
};
export type BackendOverview = {
  filter: BackendFilter;
  conversations: BackendConversationCounts;
  agents: BackendCatalogCounts;
  teams: BackendCatalogCounts;
  channels: BackendCatalogCounts;
  agents_by_tag: BackendNamedCount[];
  agents_by_access_level: BackendNamedCount[];
  freshness: BackendFreshness;
  metrics?: Record<
    string,
    BackendMetricValue & {
      previous?: number | null;
      delta_percent?: number | null;
    }
  >;
  timeseries?: BackendTimePoint[];
  attention?: Array<Record<string, unknown>>;
  breakdown?: Array<Record<string, unknown>>;
  csat?: Record<string, unknown>;
};
export type BackendPerformance = {
  filter: BackendFilter;
  first_reply_average_seconds: BackendMetricValue;
  resolution_average_seconds: BackendMetricValue;
  resolved_threads: number;
  resolved_threads_comparison?: BackendMetricValue;
  first_reply_sla_errors: number;
  first_reply_sla_errors_comparison?: BackendMetricValue;
  resolution_sla_errors: number;
  resolution_sla_errors_comparison?: BackendMetricValue;
  csat_score_average: BackendMetricValue;
  csat_satisfaction_percent: BackendMetricValue;
  csat_coverage_percent: BackendMetricValue;
  csat_score_errors: number;
  csat_coverage_errors: number;
  freshness: BackendFreshness;
};
export type BackendTimePoint = {
  bucket: string;
  conversations: number;
  created?: number;
  open?: number;
  backlog?: number;
  sla_breaches?: number;
  resolved: number;
  first_reply_average_seconds: number | null;
  resolution_average_seconds: number | null;
  first_reply_sla_errors: number;
  resolution_sla_errors: number;
  csat_score_average: number | null;
  csat_coverage_percent: number | null;
};
export type BackendTimeseries = {
  filter: BackendFilter;
  data: BackendTimePoint[];
  freshness: BackendFreshness;
  granularity?: "hour" | "day" | "week" | "month";
  timezone?: string;
};
export type BackendRanking = {
  dimension_id: string;
  name: string;
  sample_count: number;
  resolved_threads: number;
  first_reply_average_seconds: number | null;
  resolution_average_seconds: number | null;
  csat_score_average: number | null;
  csat_coverage_percent: number | null;
};
export type BackendStatus = {
  dimension_id: string;
  name: string;
  conversations: number;
  resolved: number;
  waiting: number;
  incident: number;
  archived: number;
  unanswered: number;
  sla_errors: number;
};
export type BackendUserInsight = {
  dimension_id: string;
  name: string;
  conversations: number;
  eligible: number;
  rated: number;
  csat_average: number | null;
  coverage_percent: number | null;
  highest_score: number | null;
  lowest_score: number | null;
  score_errors: number;
  coverage_errors: number;
  last_rating_at: string | null;
};
export type BackendList<T> = { filter: BackendFilter; data: T[] };
export type OverviewResponse = Freshness & {
  metrics: Record<string, MetricValue>;
  flow?: Series;
  backlog?: Series;
  attention?: AttentionRow[];
  breakdown?: BreakdownRow[];
  csat?: CSATSummary;
  health?: "healthy" | "attention" | "critical";
  health_reason?: string;
  conversations?: Series;
  status?: Series;
  agents_by_tag?: RankingRow[];
  agents_by_access?: RankingRow[];
  status_report?: Array<Record<string, unknown>>;
};
export type PerformanceRow = {
  id?: string | number;
  name: string;
  conversations: number;
  active_owned: number;
  waiting: number;
  incident: number;
  resolved: number;
  unanswered: number;
  first_reply_average?: number | null;
  resolution_average?: number | null;
  sla_errors: number;
};
export type PerformanceResponse = Freshness & {
  metrics: Record<string, MetricValue>;
  trends?: Record<string, Series>;
  rankings?: Record<string, { highest: RankingRow[]; lowest: RankingRow[] }>;
  owned_threads?: PerformanceRow[];
  dimensions?: PerformanceRow[];
  csat_configured?: boolean;
};
export type UserInsightsResponse = Freshness & {
  configured: boolean;
  reason?: string;
  metrics?: Record<string, MetricValue>;
  distribution?: Series;
  trends?: Record<string, Series>;
  users?: Array<Record<string, unknown>>;
  channels?: Array<Record<string, unknown>>;
  teams?: Array<Record<string, unknown>>;
};
export type ExportJob = {
  id: number;
  status: "queued" | "running" | "completed" | "failed";
  expires_at?: string;
  last_error?: string;
  file_size_bytes?: number;
  row_count?: number;
  download_url?: string;
};
