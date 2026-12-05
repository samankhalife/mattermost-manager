import type { NotifierHistoryEntry, NotifierRow } from "./types";

export type NotifierAuditEvent = {
  id: string;
  source?: NotifierHistoryEntry;
  action: string;
  title: string;
  detail?: string;
  note?: string;
  actor?: string;
  timestamp: string;
  icon: string;
  tone: "primary" | "success" | "info" | "warning" | "muted";
  edited?: boolean;
};

const actionPresentation: Record<
  string,
  Pick<NotifierAuditEvent, "title" | "icon" | "tone">
> = {
  started: { title: "Thread started", icon: "pi pi-play", tone: "primary" },
  acknowledged: {
    title: "Thread acknowledged",
    icon: "pi pi-check-circle",
    tone: "success",
  },
  assigned: {
    title: "Assignment changed",
    icon: "pi pi-user-plus",
    tone: "success",
  },
  reassigned: {
    title: "Assignment changed",
    icon: "pi pi-users",
    tone: "success",
  },
  unassigned: {
    title: "Assignment removed",
    icon: "pi pi-user-minus",
    tone: "warning",
  },
  product_tag_changed: {
    title: "Product / Tag changed",
    icon: "pi pi-tags",
    tone: "info",
  },
  product_changed: {
    title: "Product changed",
    icon: "pi pi-box",
    tone: "info",
  },
  tag_changed: { title: "Tag changed", icon: "pi pi-tag", tone: "info" },
  commented: { title: "Note added", icon: "pi pi-file-edit", tone: "info" },
  note: { title: "Note added", icon: "pi pi-file-edit", tone: "info" },
  note_added: { title: "Note added", icon: "pi pi-file-edit", tone: "info" },
  note_edited: { title: "Note edited", icon: "pi pi-pencil", tone: "info" },
  commented_deleted: { title: "Note deleted", icon: "pi pi-trash", tone: "warning" },
  closed: { title: "Thread closed", icon: "pi pi-stop-circle", tone: "muted" },
  ended: { title: "Thread closed", icon: "pi pi-stop-circle", tone: "muted" },
  status_changed: { title: "Workflow changed", icon: "pi pi-sync", tone: "info" },
  incident_flagged: { title: "Incident enabled", icon: "pi pi-exclamation-triangle", tone: "warning" },
  incident_unflagged: { title: "Incident disabled", icon: "pi pi-check", tone: "success" },
  unacknowledged: { title: "Acknowledgment removed", icon: "pi pi-times-circle", tone: "warning" },
  archived: { title: "Thread archived", icon: "pi pi-inbox", tone: "warning" },
  unarchived: {
    title: "Thread restored",
    icon: "pi pi-replay",
    tone: "success",
  },
  restored: { title: "Thread restored", icon: "pi pi-replay", tone: "success" },
};

function clean(value?: string | number | boolean | null) {
  const result = value == null ? undefined : String(value).trim();
  return result || undefined;
}

function displayValue(value?: string | number | boolean | null) {
  const cleaned = clean(value);
  if (cleaned === "true") return "Yes";
  if (cleaned === "false") return "No";
  return cleaned;
}

function transition(previous?: string, next?: string) {
  if (previous && next && previous !== next) return `${previous} → ${next}`;
  if (next) return next;
  if (previous) return `${previous} → None`;
  return undefined;
}

function changeValue(
  entry: NotifierHistoryEntry,
  key: string,
  side: "previous" | "new",
) {
  const change = entry.changes?.[key];
  if (!change) return undefined;
  return clean(side === "previous" ? change.previous : change.current);
}

function eventDetail(entry: NotifierHistoryEntry, action: string) {
  const previousAssignee =
    clean(entry.previous_assignee_name) ||
    clean(entry.previous_agent_name) ||
    changeValue(entry, "assigned_to", "previous");
  const assignee =
    clean(entry.assignee_name) ||
    clean(entry.subject_name) ||
    changeValue(entry, "assigned_to", "new");

  if (["assigned", "reassigned", "unassigned"].includes(action))
    return transition(previousAssignee, assignee);

  const previousProduct =
    clean(entry.previous_product_name) ||
    changeValue(entry, "product", "previous");
  const product =
    clean(entry.product_name) || changeValue(entry, "product", "new");
  const previousTag =
    clean(entry.previous_tag_name) || changeValue(entry, "tag", "previous");
  const tag = clean(entry.tag_name) || changeValue(entry, "tag", "new");

  if (
    ["product_tag_changed", "product_changed", "tag_changed"].includes(action)
  ) {
    const details = [
      transition(previousProduct, product),
      transition(previousTag, tag),
    ].filter(Boolean);
    return details.join(" · ") || undefined;
  }

  const changeLabels: Record<string, string> = {
    workflow_status: "Workflow",
    archive_status: "Archived",
    incident_status: "Incident",
    acknowledged_by: "Acknowledged by",
  };
  const details = Object.entries(changeLabels)
    .map(([key, label]) => {
      const previous = displayValue(changeValue(entry, key, "previous"));
      const current = displayValue(changeValue(entry, key, "new"));
      const value = transition(previous, current);
      return value ? `${label}: ${value}` : undefined;
    })
    .filter(Boolean);
  if (details.length) return details.join(" · ");

  return [product, tag].filter(Boolean).join(" · ") || clean(entry.detail);
}

export function buildNotifierAuditTimeline(
  thread: NotifierRow | null,
  history: NotifierHistoryEntry[],
): NotifierAuditEvent[] {
  const events: NotifierAuditEvent[] = history.map((entry) => {
    const action = entry.action.trim().toLowerCase().replaceAll("-", "_");
    const presentation = actionPresentation[action] ?? {
      title: entry.action.replaceAll("_", " "),
      icon: "pi pi-history",
      tone: "muted" as const,
    };
    return {
      id: `history-${entry.id}`,
      source: entry,
      action,
      ...presentation,
      detail: eventDetail(entry, action),
      note: clean(entry.new_notes) || clean(entry.notes),
      actor: clean(entry.actor_name) || clean(entry.agent_name) || "System",
      timestamp: entry.created_at,
      edited: Boolean(entry.edited_at),
    };
  });

  if (
    thread?.posted_at &&
    !events.some((event) => event.action === "started")
  ) {
    events.push({
      id: `thread-${thread.id}-started`,
      action: "started",
      ...actionPresentation.started,
      detail: [
        thread.sender_name || thread.sender_username,
        thread.channel_name && `#${thread.channel_name}`,
      ]
        .filter(Boolean)
        .join(" · "),
      timestamp: thread.posted_at,
    });
  }

  return events.sort(
    (left, right) =>
      new Date(left.timestamp).getTime() - new Date(right.timestamp).getTime(),
  );
}
