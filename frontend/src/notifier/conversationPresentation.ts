import type {
  ConversationTimelineItem,
  NotifierHistoryEntry,
  NotifierRow,
} from "./types";

export type ConversationDateSeparator = {
  kind: "date";
  id: string;
  timestamp: number;
  label: string;
};

export type ConversationDisplayItem =
  | ConversationDateSeparator
  | { kind: "item"; id: string; item: ConversationTimelineItem };

export type ConversationNoteDisplayItem =
  | ConversationDateSeparator
  | { kind: "note"; id: string; note: ConversationNoteModel };

export type ConversationNoteModel = {
  id: string;
  source?: NotifierHistoryEntry;
  author: string;
  text: string;
  timestamp: number;
  action: string;
  product?: string;
  tag?: string;
  editedAt?: string;
  canEdit: boolean;
  canDelete: boolean;
};

export function threadListModel(row: NotifierRow) {
  return {
    team: row.team_name?.trim() || "Unknown team",
    sender:
      row.sender_name?.trim() ||
      row.sender_username?.trim() ||
      "Unknown sender",
    channel: row.channel_name?.trim(),
    preview:
      row.last_message_preview?.trim() ||
      row.message?.trim() ||
      "No message preview",
    timestamp: row.last_message_at || row.posted_at,
  };
}

export function formatShortTime(timestamp: number | string, locale?: string) {
  const date = new Date(timestamp);
  if (!Number.isFinite(date.getTime())) return "—";
  return new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

export function conversationDayKey(timestamp: number, timeZone?: string) {
  const date = new Date(timestamp);
  if (!Number.isFinite(date.getTime())) return "invalid";
  if (!timeZone)
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(date);
}

export function formatConversationDate(
  timestamp: number,
  locale?: string,
  timeZone?: string,
) {
  const date = new Date(timestamp);
  if (!Number.isFinite(date.getTime())) return "Unknown date";
  const now = new Date();
  const today = conversationDayKey(now.getTime(), timeZone);
  const key = conversationDayKey(timestamp, timeZone);
  const yesterdayDate = new Date(now);
  yesterdayDate.setDate(now.getDate() - 1);
  const yesterday = conversationDayKey(yesterdayDate.getTime(), timeZone);
  if (key === today) return "Today";
  if (key === yesterday) return "Yesterday";
  return new Intl.DateTimeFormat(locale, {
    timeZone,
    year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
    month: "short",
    day: "numeric",
  }).format(date);
}

export function withDateSeparators(
  timeline: ConversationTimelineItem[],
  locale?: string,
  timeZone?: string,
): ConversationDisplayItem[] {
  const output: ConversationDisplayItem[] = [];
  const sorted = timeline
    .filter((item) => Number.isFinite(item.timestamp))
    .map((item, index) => ({ item, index }))
    .sort(
      (left, right) =>
        left.item.timestamp - right.item.timestamp || left.index - right.index,
    )
    .map(({ item }) => item);
  let previousDay = "";
  for (const item of sorted) {
    const day = conversationDayKey(item.timestamp, timeZone);
    if (day !== previousDay) {
      output.push({
        kind: "date",
        id: `date-${day}-${item.id}`,
        timestamp: item.timestamp,
        label: formatConversationDate(item.timestamp, locale, timeZone),
      });
      previousDay = day;
    }
    output.push({ kind: "item", id: item.id, item });
  }
  return output;
}

export function notesWithDateSeparators(
  notes: ConversationNoteModel[],
  locale?: string,
  timeZone?: string,
): ConversationNoteDisplayItem[] {
  const valid = notes
    .map((note, index) => ({ note, index }))
    .filter(({ note }) => Number.isFinite(note.timestamp))
    .sort(
      (left, right) =>
        left.note.timestamp - right.note.timestamp || left.index - right.index,
    );
  const output: ConversationNoteDisplayItem[] = [];
  let previousDay = "";
  for (const { note } of valid) {
    const day = conversationDayKey(note.timestamp, timeZone);
    if (day !== previousDay) {
      output.push({
        kind: "date",
        id: `note-date-${day}-${note.id}`,
        timestamp: note.timestamp,
        label: formatConversationDate(note.timestamp, locale, timeZone),
      });
      previousDay = day;
    }
    output.push({ kind: "note", id: note.id, note });
  }
  return output;
}

export function noteFromTimeline(
  item: ConversationTimelineItem,
): ConversationNoteModel | null {
  if (item.kind !== "note") return null;
  return {
    id: item.id,
    source: item.sourceNote,
    author: item.author || "System",
    text: item.text,
    timestamp: item.timestamp,
    action: item.action || "note",
    product: item.product,
    tag: item.tag,
    editedAt: item.edited_at,
    canEdit: Boolean(item.sourceNote?.can_edit),
    canDelete: Boolean(item.sourceNote?.can_delete),
  };
}

export function noteFromHistory(
  entry: NotifierHistoryEntry,
): ConversationNoteModel {
  return {
    id: `note-${entry.id}`,
    source: entry.id > 0 ? entry : undefined,
    author: entry.agent_name || entry.actor_name || "System",
    text: entry.notes || "",
    timestamp: entry.created_at ? new Date(entry.created_at).getTime() : 0,
    action: entry.action || "note",
    product: entry.product_name,
    tag: entry.tag_name,
    editedAt: entry.edited_at,
    canEdit: Boolean(entry.can_edit),
    canDelete: Boolean(entry.can_delete),
  };
}
