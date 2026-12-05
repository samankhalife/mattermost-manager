import { describe, expect, it } from "vitest";
import {
  RecoveryRequestEpoch,
  availableActions,
  componentSource,
  globalRecoveryDefaults,
  normalizeRecoveryActivities,
  normalizeWorkloadItems,
  recoverySourceLabel,
  safePayloadFields,
  validateRecoveryAction,
  type WorkloadItem,
} from "./recovery";

const failed: WorkloadItem = {
  id: 1,
  source: "worker_job",
  type: "analytics_refresh",
  status: "failed",
  attempts: 8,
  max_attempts: 8,
  retry_safety: "safe",
  capabilities: { retry: true, discard: true },
};

describe("system health recovery helpers", () => {
  it("maps only processor and worker components", () => {
    expect(componentSource("processor")).toBe("processor_event");
    expect(componentSource("worker")).toBe("worker_job");
    expect(componentSource("api")).toBeUndefined();
  });

  it("opens the global center on worker recovery history with clear source labels", () => {
    expect(globalRecoveryDefaults()).toEqual({
      source: "worker_job",
      status: "recovered",
    });
    expect(recoverySourceLabel("worker_job")).toBe("Worker jobs");
    expect(recoverySourceLabel("processor_event")).toBe("Processor events");
  });

  it("uses backend capabilities and never retries succeeded items", () => {
    expect(availableActions(failed)).toEqual(["retry", "discard"]);
    expect(availableActions({ ...failed, status: "succeeded" })).toEqual([]);
    expect(availableActions({ ...failed, retry_safety: "unsupported" })).toEqual(["discard"]);
  });

  it("requires a reason and explicit confirmation for guarded retries", () => {
    expect(validateRecoveryAction("retry", "", [failed], false)).toContain("reason");
    const guarded = { ...failed, retry_safety: "guarded" as const };
    expect(validateRecoveryAction("retry", "dependency restored", [guarded], false)).toContain("side-effect");
    expect(validateRecoveryAction("retry", "dependency restored", [guarded], true)).toBe("");
  });

  it("normalizes API rows and rejects invalid values", () => {
    const rows = normalizeWorkloadItems([
      null,
      { id: "2", type: "sync", status: "failed", attempts: 2, max_attempts: 8, policy: { safety: "safe" }, capabilities: { retry: true } },
      { id: 0, status: "failed" },
    ], "processor_event");
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ id: 2, source: "processor_event", type: "sync", attempts: 2 });
  });

  it("redacts sensitive and nested payload fields", () => {
    expect(safePayloadFields({ account_id: 3, api_token: "secret", nested: { x: 1 }, enabled: true })).toEqual([
      { label: "account id", value: "3" },
      { label: "enabled", value: "true" },
    ]);
  });

  it("normalizes recovered audit rows as read-only activity", () => {
    expect(normalizeRecoveryActivities([{ id: 9, workload_id: 2, workload_type: "sync", action: "retry", outcome: "succeeded", reason: "fixed", before_status: "failed", after_status: "pending", created_at: "2026-01-01T00:00:00Z" }], "worker_job")).toMatchObject([{ id: 9, workload_id: 2, action: "retry", source: "worker_job" }]);
  });

  it("invalidates stale list requests", () => {
    const epoch = new RecoveryRequestEpoch();
    const first = epoch.begin();
    epoch.reset();
    expect(epoch.isCurrent(first)).toBe(false);
  });
});
