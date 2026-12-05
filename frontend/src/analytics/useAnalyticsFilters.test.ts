import { describe, expect, it } from "vitest";
import {
  analyticsQuery,
  parseAnalyticsFilters,
  systemAnalyticsTimezone,
} from "./useAnalyticsFilters";
describe("analytics filters", () => {
  it("parses URL filters", () => {
    expect(
      parseAnalyticsFilters({
        preset: "yearly",
        scope: "team",
        scope_id: "7",
        timezone: "Asia/Tehran",
        compare: "true",
      }),
    ).toMatchObject({
      preset: "yearly",
      scope: "team",
      scope_id: "7",
      timezone: "Asia/Tehran",
      compare: true,
    });
  });
  it("serializes custom ranges and scopes", () => {
    const query = analyticsQuery({
      preset: "custom",
      from: "2026-01-01",
      to: "2026-02-01",
      timezone: "UTC",
      scope: "agent",
      scope_id: "2",
      compare: false,
      lifecycle: "all",
    });
    expect(query.get("from")).toBe(new Date("2026-01-01T00:00:00").toISOString());
    expect(query.get("to")).toBe(new Date("2026-02-02T00:00:00").toISOString());
    expect(query.get("scope_id")).toBe("2");
    expect(query.get("timezone")).toBe("UTC");
  });
});
