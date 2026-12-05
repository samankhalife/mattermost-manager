import { describe, expect, it } from "vitest";
import { healthReasons, workloadFields } from "./diagnostics";

describe("system health diagnostics", () => {
  it("prioritizes the last error and keeps structured reasons", () => {
    expect(
      healthReasons({
        status: "degraded",
        last_error: "delivery failed",
        reasons: [{ code: "queue", message: "Queue is delayed" }],
      }).map((item) => item.message),
    ).toEqual(["delivery failed", "Queue is delayed"]);
  });

  it("derives explicit workload degradation reasons", () => {
    expect(
      healthReasons({
        status: "degraded",
        workload: {
          failed: 3,
          expired_leases: 1,
          oldest_pending_age_seconds: 725,
        },
      }).map((item) => item.message),
    ).toEqual([
      "3 failed jobs",
      "1 expired lease",
      "Oldest pending item has waited 12m 5s",
    ]);
  });

  it("uses an honest fallback and omits reasons for healthy components", () => {
    expect(healthReasons({ status: "healthy" })).toEqual([]);
    expect(healthReasons({ status: "degraded" })[0].code).toBe(
      "diagnostics_unavailable",
    );
  });

  it("maps only safe scalar workload fields", () => {
    const fields = workloadFields({
      pending: 2,
      leased: 1,
      failed: 0,
      expired_leases: 1,
      oldest_pending_age_seconds: 3665,
      ignored: { secret: true },
    });
    expect(fields.map((field) => [field.label, field.value])).toEqual([
      ["Pending", "2"],
      ["Leased", "1"],
      ["Failed", "0"],
      ["Expired leases", "1"],
      ["Oldest pending age", "1h 1m"],
    ]);
  });
});
