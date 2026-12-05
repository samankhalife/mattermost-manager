export type ChannelVisibility = "public" | "private";

export function channelVisibilityLabel(value?: string) {
  switch (value) {
    case "public":
      return "Public";
    case "private":
      return "Private";
    default:
      return "Unknown";
  }
}

export type ChannelSyncStatus =
  | "active"
  | "archived"
  | "stale"
  | "missing"
  | "create_failed"
  | "sync_failed"
  | "creating";

export type ChannelFormValue = {
  team_id: number;
  name: string;
  display_name: string;
  internal_note: string;
  header: string;
  visibility: ChannelVisibility;
};

export type ChannelMutationResult = {
  id?: number;
  mattermost_channel_id?: string;
  sync_status?: ChannelSyncStatus;
  last_sync_error?: string;
  sync_error?: string;
  message?: string;
};

export type ChannelLike = ChannelMutationResult & {
  is_active?: boolean;
  internal_note?: string;
  purpose?: string;
};

export function buildChannelPayload(form: ChannelFormValue) {
  return {
    team_id: form.team_id,
    name: form.name.trim(),
    display_name: form.display_name.trim(),
    internal_note: form.internal_note.trim(),
    header: form.header.trim(),
    visibility: form.visibility,
  };
}

export function channelInternalNote(channel: ChannelLike) {
  return channel.internal_note ?? channel.purpose ?? "";
}

export function channelSyncError(channel: ChannelMutationResult) {
  return channel.last_sync_error ?? channel.sync_error ?? "";
}

export function emptyChannelForm(): ChannelFormValue {
  return {
    team_id: 0,
    name: "",
    display_name: "",
    internal_note: "",
    header: "",
    visibility: "public",
  };
}

export function hasRealMattermostChannelID(value?: string) {
  const id = value?.trim();
  return Boolean(id && !id.startsWith("temp-"));
}

export function confirmedRemoteCreation(result?: ChannelMutationResult | null) {
  return Boolean(
    result?.sync_status === "active" &&
    hasRealMattermostChannelID(result.mattermost_channel_id),
  );
}

export function channelStatus(channel: ChannelLike) {
  if (channel.sync_status) return channel.sync_status;
  if (!hasRealMattermostChannelID(channel.mattermost_channel_id))
    return "create_failed" as const;
  return channel.is_active ? ("active" as const) : ("archived" as const);
}

export function channelStatusLabel(channel: ChannelLike) {
  switch (channelStatus(channel)) {
    case "active":
      return "Active in Mattermost";
    case "archived":
      return "Archived";
    case "creating":
      return "Creating";
    case "create_failed":
      return "Creation failed";
    case "sync_failed":
      return "Sync failed";
    case "stale":
    case "missing":
      return "Not available in Mattermost";
  }
}

export type ChannelAction =
  | "edit"
  | "sync"
  | "archive"
  | "restore"
  | "retry-create"
  | "delete-failed";

export function channelActions(channel: ChannelLike): ChannelAction[] {
  switch (channelStatus(channel)) {
    case "active":
      return ["edit", "sync", "archive"];
    case "archived":
      return ["edit", "sync", "restore"];
    case "create_failed":
      return ["retry-create", "delete-failed"];
    case "creating":
      return ["retry-create"];
    case "sync_failed":
      return ["sync"];
    case "stale":
    case "missing":
      return [];
  }
}

export class ChannelActionCoordinator {
  private pending = new Set<string>();

  key(id: number, action: string) {
    return `${id}:${action}`;
  }

  isPending(id: number, action: string) {
    return this.pending.has(this.key(id, action));
  }

  async run<T>(id: number, action: string, task: () => Promise<T>) {
    const key = this.key(id, action);
    if (this.pending.has(key)) return { executed: false as const };
    this.pending.add(key);
    try {
      return { executed: true as const, value: await task() };
    } finally {
      this.pending.delete(key);
    }
  }
}
