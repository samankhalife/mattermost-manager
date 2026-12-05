export type WorkloadSource = "processor_event" | "worker_job";
export type WorkloadStatus = "failed" | "pending" | "leased" | "discarded" | "succeeded";
export type RecoveryAction = "retry" | "run_now" | "recover_lease" | "discard";
export type RetrySafety = "safe" | "guarded" | "unsupported";

export type WorkloadCapabilities = {
  retry?: boolean;
  run_now?: boolean;
  recover_lease?: boolean;
  discard?: boolean;
  view_payload?: boolean;
};

export type WorkloadItem = {
  id: number;
  source: WorkloadSource;
  type: string;
  status: WorkloadStatus;
  attempts: number;
  max_attempts: number;
  recovery_count?: number;
  retry_safety: RetrySafety;
  policy?: { safety?: RetrySafety; retryable?: boolean; discardable?: boolean };
  capabilities: WorkloadCapabilities;
  available_at?: string;
  leased_until?: string;
  lease_expires_at?: string;
  failed_at?: string;
  created_at?: string;
  updated_at?: string;
  last_error?: string;
};

export type RecoveryAuditEntry = {
  id: number;
  action: string;
  actor_agent_id?: number;
  actor_name?: string;
  reason?: string;
  before_status?: string;
  after_status?: string;
  created_at: string;
};

export type WorkloadDetail = WorkloadItem & {
  lease_owner?: string;
  payload_summary?: string | Record<string, unknown>;
  recovery_history?: RecoveryAuditEntry[];
};

export type WorkloadDetailResponse = {
  item: WorkloadItem;
  history?: RecoveryAuditEntry[];
};

export type RecoveryActivity = {
  id: number;
  source: WorkloadSource;
  workload_id: number;
  workload_type: string;
  action: string;
  outcome: string;
  actor_name?: string;
  reason: string;
  before_status: string;
  after_status?: string;
  created_at: string;
};

export type BulkActionResult = {
  id: number;
  status: string;
  message?: string;
};

export const recoverySourceOptions: Array<{
  label: string;
  value: WorkloadSource;
}> = [
  { label: "Worker jobs", value: "worker_job" },
  { label: "Processor events", value: "processor_event" },
];

export const recoveryTabs: Array<{ label: string; value: string }> = [
  { label: "Failed", value: "failed" },
  { label: "Pending", value: "pending" },
  { label: "Expired leases", value: "expired_lease" },
  { label: "Discarded", value: "discarded" },
  { label: "Recent recoveries", value: "recovered" },
];

export function recoverySourceLabel(source: WorkloadSource) {
  return source === "worker_job" ? "Worker jobs" : "Processor events";
}

export function globalRecoveryDefaults() {
  return { source: "worker_job" as WorkloadSource, status: "recovered" };
}

export function componentSource(name: string): WorkloadSource | undefined {
  if (name === "processor") return "processor_event";
  if (name === "worker") return "worker_job";
  return undefined;
}

export function availableActions(item: WorkloadItem): RecoveryAction[] {
  const actions: RecoveryAction[] = [];
  if (item.status === "succeeded") return actions;
  if (item.capabilities.retry && item.retry_safety !== "unsupported") actions.push("retry");
  if (item.capabilities.run_now) actions.push("run_now");
  if (item.capabilities.recover_lease) actions.push("recover_lease");
  if (item.capabilities.discard) actions.push("discard");
  return actions;
}

export function validateRecoveryAction(
  action: RecoveryAction,
  reason: string,
  items: WorkloadItem[],
  confirmSideEffect: boolean,
) {
  if (!items.length) return "Select at least one workload item.";
  if (!reason.trim()) return "A reason is required for recovery actions.";
  const unsupported = items.filter((item) => !availableActions(item).includes(action));
  if (unsupported.length) return `${unsupported.length} selected item(s) do not allow this action.`;
  if (
    action === "retry" &&
    items.some((item) => item.retry_safety === "guarded") &&
    !confirmSideEffect
  )
    return "Confirm the external side-effect risk before retrying guarded items.";
  return "";
}

export function normalizeWorkloadItems(value: unknown, source: WorkloadSource): WorkloadItem[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry) => {
    if (!entry || typeof entry !== "object") return [];
    const row = entry as Record<string, unknown>;
    const id = Number(row.id);
    if (!Number.isInteger(id) || id < 1) return [];
    const status = String(row.status || "");
    if (!["failed", "pending", "leased", "discarded", "succeeded"].includes(status)) return [];
    const policy = row.policy && typeof row.policy === "object"
      ? row.policy as Record<string, unknown>
      : undefined;
    const safety = String(row.retry_safety || policy?.safety || "unsupported");
    return [{
      ...(row as unknown as WorkloadItem),
      id,
      source,
      type: String(row.type || "unknown"),
      status: status as WorkloadStatus,
      attempts: finite(row.attempts),
      max_attempts: finite(row.max_attempts),
      retry_safety: (safety === "safe" || safety === "guarded" ? safety : "unsupported") as RetrySafety,
      capabilities: row.capabilities && typeof row.capabilities === "object" ? row.capabilities as WorkloadCapabilities : {},
      last_error: typeof row.last_error === "string" ? row.last_error : undefined,
    }];
  });
}

export function normalizeRecoveryActivities(value: unknown, source: WorkloadSource): RecoveryActivity[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry) => {
    if (!entry || typeof entry !== "object") return [];
    const row = entry as Record<string, unknown>;
    const id = Number(row.id), workloadID = Number(row.workload_id);
    if (!Number.isInteger(id) || id < 1 || !Number.isInteger(workloadID) || workloadID < 1) return [];
    return [{
      id, source, workload_id: workloadID,
      workload_type: String(row.workload_type || "unknown"),
      action: String(row.action || "unknown"), outcome: String(row.outcome || "unknown"),
      actor_name: typeof row.actor_name === "string" ? row.actor_name : undefined,
      reason: String(row.reason || ""), before_status: String(row.before_status || ""),
      after_status: typeof row.after_status === "string" ? row.after_status : undefined,
      created_at: String(row.created_at || ""),
    }];
  });
}

export class RecoveryRequestEpoch {
  private epoch = 0;
  begin() { return ++this.epoch; }
  isCurrent(value: number) { return value === this.epoch; }
  reset() { this.epoch++; }
}

export function safePayloadFields(value?: string | Record<string, unknown>) {
  if (!value) return [];
  let source: Record<string, unknown>;
  if (typeof value === "string") {
    try {
      const parsed = JSON.parse(value) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return [];
      source = parsed as Record<string, unknown>;
    } catch {
      return [{ label: "summary", value }];
    }
  } else source = value;
  return Object.entries(source).flatMap(([key, field]) => {
    if (/(token|secret|password|authorization|cookie)/i.test(key)) return [];
    if (!["string", "number", "boolean"].includes(typeof field)) return [];
    return [{ label: key.replaceAll("_", " "), value: String(field) }];
  }).slice(0, 20);
}

function finite(value: unknown) {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : 0;
}
