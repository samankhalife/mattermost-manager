import type { NotifierRow } from "./types";

export type NotifierMergeSelection = {
  targetID: number;
  sourceIDs: number[];
};

function postedAt(row: NotifierRow): number {
  if (!row.posted_at) return Number.POSITIVE_INFINITY;
  const timestamp = new Date(row.posted_at).getTime();
  return Number.isNaN(timestamp) ? Number.POSITIVE_INFINITY : timestamp;
}

/** Chooses the oldest selected thread while preserving selection order for ties. */
export function defaultMergeTarget(
  selectedIDs: number[],
  rows: NotifierRow[],
): number | null {
  const byID = new Map(rows.map((row) => [row.id, row]));
  let targetID: number | null = null;
  let targetTimestamp = Number.POSITIVE_INFINITY;

  for (const id of selectedIDs) {
    const row = byID.get(id);
    if (!row) continue;
    const timestamp = postedAt(row);
    if (targetID === null || timestamp < targetTimestamp) {
      targetID = id;
      targetTimestamp = timestamp;
    }
  }

  return targetID;
}

export function buildMergeSelection(
  selectedIDs: number[],
  targetID: number | null,
): NotifierMergeSelection | null {
  const uniqueIDs = [...new Set(selectedIDs)];
  if (
    uniqueIDs.length < 2 ||
    targetID === null ||
    !uniqueIDs.includes(targetID)
  ) {
    return null;
  }
  return {
    targetID,
    sourceIDs: uniqueIDs.filter((id) => id !== targetID),
  };
}
