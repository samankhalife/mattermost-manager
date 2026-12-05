export type DrilldownTarget = {
  path: "/notifier" | "/advanced-search";
  query: Record<string, string>;
  exact: boolean;
  notice?: string;
};

export type AnalyticsRisk =
  | "open"
  | "waiting"
  | "unread"
  | "incident"
  | "sla";

export function analyticsRiskTarget(risk: AnalyticsRisk): DrilldownTarget {
  switch (risk) {
    case "waiting":
      return { path: "/notifier", query: { section: "waiting" }, exact: true };
    case "incident":
      return { path: "/notifier", query: { section: "incident" }, exact: true };
    case "open":
      return {
        path: "/notifier",
        query: { section: "normal" },
        exact: true,
      };
    case "unread":
      return {
        path: "/advanced-search",
        query: { archived: "false", unread: "true" },
        exact: true,
      };
    case "sla":
      return {
        path: "/advanced-search",
        query: { archived: "false", first_reply_sla: "first_reply_breached" },
        exact: true,
      };
  }
}

export function analyticsAttentionTarget(
  notificationID: number,
): DrilldownTarget {
  return {
    path: "/notifier",
    query: { notification_id: String(notificationID) },
    exact: true,
  };
}

export function analyticsBreakdownTarget(
  scope: "agent" | "team" | "channel",
  id: string,
): DrilldownTarget {
  const key =
    scope === "agent"
      ? "assigned_to"
      : scope === "team"
        ? "team_id"
        : "channel_id";
  return { path: "/notifier", query: { [key]: id }, exact: true };
}

export function readNotifierDrilldown(query: Record<string, unknown>) {
  const section = String(query.section || "");
  return {
    threadID: positiveInteger(query.thread_id) ?? positiveInteger(query.notification_id),
    section:
      section === "waiting" || section === "incident" || section === "normal"
        ? section
        : undefined,
    assignedTo: optionalString(query.assigned_to),
    teamID: optionalString(query.team_id),
    channelID: optionalString(query.channel_id),
  };
}

export function readAdvancedSearchDrilldown(query: Record<string, unknown>) {
  const archived = booleanQuery(query.archived);
  const explicitNotificationID = positiveInteger(query.notification_id);
  const threadID = optionalString(query.thread_id);
  const legacyNotificationID = explicitNotificationID
    ? undefined
    : positiveInteger(threadID);
  return {
    notificationID: explicitNotificationID ?? legacyNotificationID,
    threadID: legacyNotificationID ? undefined : threadID,
    teamID: optionalString(query.team_id),
    channelID: optionalString(query.channel_id),
    assignedTo: optionalString(query.assigned_to),
    archived,
    unreadOnly: booleanQuery(query.unread),
    firstReplySLA: slaQuery(query.first_reply_sla),
  };
}

function slaQuery(value: unknown) {
  const normalized = optionalString(value);
  return normalized === "first_reply_breached" ||
    normalized === "resolution_breached" ||
    normalized === "breached"
    ? normalized === "breached"
      ? "first_reply_breached"
      : normalized
    : undefined;
}

function booleanQuery(value: unknown) {
  const normalized = optionalString(value);
  return normalized === "true" || normalized === "false"
    ? normalized
    : undefined;
}

function optionalString(value: unknown) {
  if (Array.isArray(value)) value = value[0];
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function positiveInteger(value: unknown) {
  const raw = Array.isArray(value) ? value[0] : value;
  const parsed = Number(raw);
  return Number.isInteger(parsed) && parsed > 0 ? parsed : undefined;
}
