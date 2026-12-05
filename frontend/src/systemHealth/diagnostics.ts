export type HealthReason = {
  code?: string;
  message: string;
  severity?: "warning" | "critical";
  current?: number;
  threshold?: number;
};

export type HealthWorkload = {
  pending?: number;
  leased?: number;
  failed?: number;
  expired_leases?: number;
  oldest_pending_at?: string;
  oldest_pending_age_seconds?: number;
  [key: string]: unknown;
};

export type HealthComponent = {
  status: string;
  summary?: string;
  reasons?: HealthReason[];
  last_success_at?: string;
  last_error_at?: string;
  last_error?: string;
  workload?: HealthWorkload;
};

export type DiagnosticField = {
  label: string;
  value: string;
  datetime?: string;
};

const backlogThresholdSeconds = 300;

export function healthReasons(component: HealthComponent): HealthReason[] {
  if (component.status === "healthy") return [];
  const reasons: HealthReason[] = [];
  if (component.last_error?.trim())
    reasons.push({
      code: "last_error",
      message: component.last_error.trim(),
      severity: component.status === "unhealthy" ? "critical" : "warning",
    });
  for (const reason of component.reasons ?? []) {
    if (!reason?.message?.trim()) continue;
    if (reasons.some((item) => item.message === reason.message.trim())) continue;
    reasons.push({ ...reason, message: reason.message.trim() });
  }
  const workload = component.workload;
  if (workload) {
    const failed = scalar(workload.failed);
    const expired = scalar(workload.expired_leases);
    const oldest = scalar(workload.oldest_pending_age_seconds);
    if (failed > 0)
      reasons.push({
        code: "failed_workload",
        message: `${failed} failed ${plural(failed, "job", "jobs")}`,
        severity: "warning",
        current: failed,
        threshold: 0,
      });
    if (expired > 0)
      reasons.push({
        code: "expired_leases",
        message: `${expired} expired ${plural(expired, "lease", "leases")}`,
        severity: "warning",
        current: expired,
        threshold: 0,
      });
    if (oldest > backlogThresholdSeconds)
      reasons.push({
        code: "oldest_pending",
        message: `Oldest pending item has waited ${duration(oldest)}`,
        severity: "warning",
        current: oldest,
        threshold: backlogThresholdSeconds,
      });
  }
  if (!reasons.length)
    reasons.push({
      code: "diagnostics_unavailable",
      message: "The backend reported this component as degraded without diagnostic details.",
      severity: component.status === "unhealthy" ? "critical" : "warning",
    });
  return reasons;
}

export function workloadFields(workload?: HealthWorkload): DiagnosticField[] {
  if (!workload) return [];
  const fields: DiagnosticField[] = [];
  addNumber(fields, "Pending", workload.pending);
  addNumber(fields, "Leased", workload.leased);
  addNumber(fields, "Failed", workload.failed);
  addNumber(fields, "Expired leases", workload.expired_leases);
  const age = optionalScalar(workload.oldest_pending_age_seconds);
  if (age !== undefined)
    fields.push({ label: "Oldest pending age", value: duration(age) });
  if (typeof workload.oldest_pending_at === "string" && workload.oldest_pending_at)
    fields.push({
      label: "Oldest pending since",
      value: new Date(workload.oldest_pending_at).toLocaleString(),
      datetime: workload.oldest_pending_at,
    });
  return fields;
}

export function formatHealthTime(value?: string) {
  return value ? new Date(value).toLocaleString() : "Not available";
}

function addNumber(fields: DiagnosticField[], label: string, value: unknown) {
  const number = optionalScalar(value);
  if (number !== undefined) fields.push({ label, value: String(number) });
}

function optionalScalar(value: unknown) {
  if (typeof value !== "number" || !Number.isFinite(value)) return undefined;
  return Math.max(0, Math.floor(value));
}

function scalar(value: unknown) {
  return optionalScalar(value) ?? 0;
}

function duration(seconds: number) {
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  return `${hours}h ${minutes}m`;
}

function plural(value: number, singular: string, pluralValue: string) {
  return value === 1 ? singular : pluralValue;
}
