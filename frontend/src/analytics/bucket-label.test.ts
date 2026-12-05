import { describe, expect, it } from "vitest";
import { formatAnalyticsBucketLabel } from "./mappers";

describe("formatAnalyticsBucketLabel", () => {
  it("formats hourly buckets as times", () => {
    expect(formatAnalyticsBucketLabel("2026-11-10T08:00:00Z", "hour", "UTC")).toMatch(/08:00|8:00/);
  });
  it("formats monthly buckets with month and year", () => {
    expect(formatAnalyticsBucketLabel("2026-11-01T00:00:00Z", "month", "UTC")).toMatch(/Nov.*2026|2026.*Nov/);
  });
});
