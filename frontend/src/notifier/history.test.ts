import { describe, expect, it } from "vitest";
import { buildNotifierAuditTimeline } from "./history";
import type { NotifierHistoryEntry, NotifierRow } from "./types";

const thread: NotifierRow = {
  id: 7,
  sender_name: "Customer",
  channel_name: "support",
  message: "Help",
  posted_at: "2026-01-01T08:00:00Z",
  new_messages_count: 0,
  comments_count: 0,
  is_read: true,
};

describe("buildNotifierAuditTimeline", () => {
  it("adds thread start and sorts all events chronologically", () => {
    const history: NotifierHistoryEntry[] = [
      {
        id: 2,
        action: "archived",
        agent_name: "Sam",
        created_at: "2026-01-01T10:00:00Z",
      },
      {
        id: 1,
        action: "acknowledged",
        agent_name: "Alex",
        created_at: "2026-01-01T09:00:00Z",
      },
    ];

    expect(
      buildNotifierAuditTimeline(thread, history).map((item) => item.action),
    ).toEqual(["started", "acknowledged", "archived"]);
  });

  it("formats assignment and product/tag transitions", () => {
    const history: NotifierHistoryEntry[] = [
      {
        id: 1,
        action: "reassigned",
        actor_name: "Lead",
        previous_assignee_name: "Alex",
        assignee_name: "Sam",
        created_at: "2026-01-01T09:00:00Z",
      },
      {
        id: 2,
        action: "product_tag_changed",
        previous_product_name: "Core",
        product_name: "Cloud",
        previous_tag_name: "Bug",
        tag_name: "Incident",
        created_at: "2026-01-01T10:00:00Z",
      },
    ];

    const events = buildNotifierAuditTimeline(null, history);
    expect(events[0]).toMatchObject({
      title: "Assignment changed",
      actor: "Lead",
      detail: "Alex → Sam",
    });
    expect(events[1].detail).toBe("Core → Cloud · Bug → Incident");
  });

  it("keeps note permissions and content available to the shared view", () => {
    const source: NotifierHistoryEntry = {
      id: 3,
      action: "commented",
      notes: "Internal follow-up",
      can_edit: true,
      can_delete: true,
      created_at: "2026-01-01T11:00:00Z",
    };

    expect(buildNotifierAuditTimeline(null, [source])[0]).toMatchObject({
      title: "Note added",
      note: "Internal follow-up",
      source,
    });
  });

  it("maps the complete API audit lifecycle without duplicating started", () => {
    const actions: NotifierHistoryEntry[] = [
      { id: 0, action: "started", created_at: "2026-01-01T08:00:00Z" },
      {
        id: 1,
        action: "acknowledged",
        actor_name: "Lead",
        created_at: "2026-01-01T08:01:00Z",
      },
      {
        id: 2,
        action: "assigned",
        actor_name: "Lead",
        subject_name: "Agent A",
        created_at: "2026-01-01T08:02:00Z",
      },
      {
        id: 3,
        action: "assigned",
        actor_name: "Lead",
        previous_agent_name: "Agent A",
        subject_name: "Agent B",
        created_at: "2026-01-01T08:03:00Z",
      },
      {
        id: 4,
        action: "unassigned",
        actor_name: "Lead",
        previous_agent_name: "Agent B",
        created_at: "2026-01-01T08:04:00Z",
      },
      {
        id: 5,
        action: "product_tag_changed",
        previous_product_name: "Core",
        product_name: "Cloud",
        previous_tag_name: "Question",
        tag_name: "Incident",
        created_at: "2026-01-01T08:05:00Z",
      },
      {
        id: 6,
        action: "commented",
        notes: "first note",
        created_at: "2026-01-01T08:06:00Z",
      },
      {
        id: -1,
        action: "note_edited",
        notes: "first note",
        new_notes: "updated note",
        created_at: "2026-01-01T08:07:00Z",
      },
      {
        id: -2,
        action: "commented_deleted",
        notes: "updated note",
        created_at: "2026-01-01T08:08:00Z",
      },
      {
        id: 7,
        action: "closed",
        actor_name: "Agent A",
        created_at: "2026-01-01T08:09:00Z",
      },
      {
        id: 8,
        action: "archived",
        actor_name: "Lead",
        created_at: "2026-01-01T08:10:00Z",
      },
      {
        id: 9,
        action: "unarchived",
        actor_name: "Lead",
        created_at: "2026-01-01T08:11:00Z",
      },
    ];

    const events = buildNotifierAuditTimeline(thread, actions);
    expect(events.map((event) => event.action)).toEqual(
      actions.map((entry) => entry.action),
    );
    expect(events[3]).toMatchObject({
      detail: "Agent A → Agent B",
      actor: "Lead",
    });
    expect(events[4].detail).toBe("Agent B → None");
    expect(events[5].detail).toBe("Core → Cloud · Question → Incident");
    expect(events[7]).toMatchObject({
      title: "Note edited",
      note: "updated note",
    });
    expect(events.slice(-3).map((event) => event.title)).toEqual([
      "Thread closed",
      "Thread archived",
      "Thread restored",
    ]);
  });
});
