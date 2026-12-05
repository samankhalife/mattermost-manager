import { describe, expect, it } from "vitest";
import {
  formatShortTime,
  noteFromHistory,
  noteFromTimeline,
  notesWithDateSeparators,
  threadListModel,
  withDateSeparators,
} from "./conversationPresentation";
import type { ConversationTimelineItem, NotifierRow } from "./types";

const row: NotifierRow = {
  id: 1,
  team_name: "Support",
  sender_name: "Farzaneh",
  channel_name: "general",
  message: "Latest available preview",
  posted_at: "2026-01-02T12:41:00Z",
  new_messages_count: 0,
  comments_count: 0,
  is_read: true,
};

describe("conversation presentation", () => {
  it("prioritizes team, sender, preview, and timestamp for thread rows", () => {
    expect(threadListModel(row)).toEqual({
      team: "Support",
      sender: "Farzaneh",
      channel: "general",
      preview: "Latest available preview",
      timestamp: "2026-01-02T12:41:00Z",
    });
  });

  it("prefers the actual latest thread message and activity time", () => {
    expect(
      threadListModel({
        ...row,
        last_message_preview: "Latest reply",
        last_message_at: "2026-01-03T09:15:00Z",
      }),
    ).toMatchObject({
      preview: "Latest reply",
      timestamp: "2026-01-03T09:15:00Z",
    });
  });

  it("formats time without date fields", () => {
    const value = formatShortTime("2026-01-02T12:41:00Z", "en-US");
    expect(value).toMatch(/\d{1,2}:\d{2}/);
    expect(value).not.toMatch(/2026|Jan|January/);
  });

  it("sorts stably, skips invalid timestamps, and inserts one separator per day", () => {
    const sameTime = Date.UTC(2026, 0, 2, 12);
    const timeline: ConversationTimelineItem[] = [
      {
        id: "c",
        kind: "message",
        author: "C",
        text: "three",
        timestamp: Date.UTC(2026, 0, 3, 10),
      },
      {
        id: "a",
        kind: "message",
        author: "A",
        text: "one",
        timestamp: sameTime,
      },
      {
        id: "invalid",
        kind: "message",
        author: "X",
        text: "bad",
        timestamp: Number.NaN,
      },
      {
        id: "b",
        kind: "message",
        author: "B",
        text: "two",
        timestamp: sameTime,
      },
    ];
    const result = withDateSeparators(timeline, "en-US", "UTC");
    expect(result.filter((entry) => entry.kind === "date")).toHaveLength(2);
    expect(
      result.filter((entry) => entry.kind === "item").map((entry) => entry.id),
    ).toEqual(["a", "b", "c"]);
  });

  it("adds the same date separators to notes-only display", () => {
    const result = notesWithDateSeparators(
      [
        {
          id: "note-1",
          author: "A",
          text: "one",
          timestamp: Date.UTC(2026, 0, 2, 10),
          action: "note",
          canEdit: false,
          canDelete: false,
        },
        {
          id: "note-2",
          author: "B",
          text: "two",
          timestamp: Date.UTC(2026, 0, 3, 10),
          action: "note",
          canEdit: false,
          canDelete: false,
        },
      ],
      "en-US",
      "UTC",
    );
    expect(result.map((entry) => entry.kind)).toEqual([
      "date",
      "note",
      "date",
      "note",
    ]);
  });

  it("normalizes timeline and notes-tab entries to one note model", () => {
    const source = {
      id: 4,
      action: "commented",
      agent_name: "Admin",
      notes: "Internal note",
      created_at: "2026-01-02T12:41:00Z",
      can_edit: true,
    };
    const timeline = noteFromTimeline({
      id: "note-4",
      kind: "note",
      author: "Admin",
      text: "Internal note",
      timestamp: new Date(source.created_at).getTime(),
      action: "commented",
      sourceNote: source,
    });
    expect(timeline).toMatchObject(noteFromHistory(source));
  });
});
