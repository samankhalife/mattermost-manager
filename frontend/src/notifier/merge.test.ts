import { describe, expect, it } from "vitest";
import { buildMergeSelection, defaultMergeTarget } from "./merge";
import type { NotifierRow } from "./types";

function row(id: number, postedAt?: string): NotifierRow {
  return {
    id,
    message: `Thread ${id}`,
    new_messages_count: 0,
    comments_count: 0,
    is_read: false,
    posted_at: postedAt,
  };
}

describe("notifier merge selection", () => {
  it("selects the oldest thread as the default target", () => {
    const rows = [
      row(1, "2025-01-03T00:00:00Z"),
      row(2, "2025-01-01T00:00:00Z"),
      row(3, "2025-01-02T00:00:00Z"),
    ];

    expect(defaultMergeTarget([1, 2, 3], rows)).toBe(2);
  });

  it("uses stable selection order when timestamps are unavailable", () => {
    expect(defaultMergeTarget([3, 1], [row(1), row(3)])).toBe(3);
  });

  it("builds source ids without the surviving target", () => {
    expect(buildMergeSelection([4, 2, 4, 7], 4)).toEqual({
      targetID: 4,
      sourceIDs: [2, 7],
    });
  });

  it("rejects invalid merge selections", () => {
    expect(buildMergeSelection([1], 1)).toBeNull();
    expect(buildMergeSelection([1, 2], 3)).toBeNull();
  });
});
