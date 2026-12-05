import { HttpError } from "../api/client";
import type { ChannelVisibility } from "../channels/management";
import type { NotifierRow } from "./types";

export type NotifierContextUser = {
  username?: string;
  display_name?: string;
  first_name?: string;
  last_name?: string;
  email?: string;
  is_bot?: boolean;
};

export type NotifierContextProduct = {
  name: string;
};

export type NotifierContextTeamChannel = {
  name: string;
  display_name?: string;
};

export type NotifierContextTeam = {
  name?: string;
  display_name?: string;
  description?: string;
  type?: string;
  is_active?: boolean;
  members_count?: number;
  channels?: NotifierContextTeamChannel[];
  panel_email?: string;
  account_id?: string;
  default_locale?: string;
  products?: NotifierContextProduct[];
  sync_status?: string;
  last_seen_at?: string;
};

export type NotifierContextChannel = {
  name?: string;
  display_name?: string;
  visibility?: ChannelVisibility;
  is_active?: boolean;
  sync_status?: string;
};

export type NotifierContextThread = {
  notification_id: number;
  message?: string;
  thread_url?: string;
  customer_posts_count?: number;
};

export type NotifierContext = {
  thread: NotifierContextThread;
  user?: NotifierContextUser;
  team?: NotifierContextTeam;
  channel?: NotifierContextChannel;
};

export type NotifierContextMeta = {
  can_view_user?: boolean;
  can_view_team?: boolean;
};

export type ContextLoadIssue = {
  kind: "restricted" | "unavailable" | "partial";
  status?: number;
  message: string;
  retryable: boolean;
};

export type RecentNotifierThread = NotifierRow & {
  mattermost_user_id?: string;
  mattermost_team_id?: string;
  mattermost_channel_id?: string;
  mattermost_post_id?: string;
  updated_at?: string;
  last_message_at?: string;
  message_count?: number;
};

function optionalString(value: unknown) {
  return typeof value === "string" && value.trim() ? value : undefined;
}

function optionalNumber(value: unknown) {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function channelVisibility(value: unknown): ChannelVisibility | undefined {
  return value === "public" || value === "private" ? value : undefined;
}

export function fallbackNotifierContext(row: NotifierRow): NotifierContext {
  return {
    thread: {
      notification_id: row.id,
      message: row.message,
      thread_url: row.thread_url,
    },
    user: {
      username: row.sender_username,
      display_name: row.sender_name,
    },
    team: { name: row.team_name, display_name: row.team_name, products: [], channels: [] },
    channel: { name: row.channel_name, display_name: row.channel_name },
  };
}

function normalizeContextProducts(value: unknown): NotifierContextProduct[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry) => {
    if (!entry || typeof entry !== "object") return [];
    const name = optionalString((entry as Record<string, unknown>).name);
    return name ? [{ name }] : [];
  });
}

function normalizeContextChannels(value: unknown): NotifierContextTeamChannel[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry) => {
    if (!entry || typeof entry !== "object") return [];
    const source = entry as Record<string, unknown>;
    const name = optionalString(source.name);
    if (!name) return [];
    return [{ name, display_name: optionalString(source.display_name) }];
  });
}

function userContext(value: unknown): NotifierContextUser | undefined {
  if (!value || typeof value !== "object") return undefined;
  const source = value as Record<string, unknown>;
  return {
    username: optionalString(source.username),
    display_name: optionalString(source.display_name),
    first_name: optionalString(source.first_name),
    last_name: optionalString(source.last_name),
    email: optionalString(source.email),
    is_bot: typeof source.is_bot === "boolean" ? source.is_bot : undefined,
  };
}

export function normalizeNotifierContext(
  row: NotifierRow,
  payload?: Partial<NotifierContext> | null,
): NotifierContext {
  const fallback = fallbackNotifierContext(row);
  const thread = payload?.thread;
  const team = payload?.team;
  const channel = payload?.channel;
  return {
    thread: {
      notification_id: optionalNumber(thread?.notification_id) ?? fallback.thread.notification_id,
      message: optionalString(thread?.message) ?? fallback.thread.message,
      thread_url: optionalString(thread?.thread_url) ?? fallback.thread.thread_url,
      customer_posts_count: optionalNumber(thread?.customer_posts_count),
    },
    user: userContext(payload?.user) ?? fallback.user,
    team: {
      name: optionalString(team?.name) ?? fallback.team?.name,
      display_name: optionalString(team?.display_name) ?? fallback.team?.display_name,
      description: optionalString(team?.description),
      type: optionalString(team?.type),
      is_active: typeof team?.is_active === "boolean" ? team.is_active : undefined,
      members_count: optionalNumber(team?.members_count),
      channels: normalizeContextChannels(team?.channels),
      panel_email: optionalString(team?.panel_email),
      account_id: optionalString(team?.account_id),
      default_locale: optionalString(team?.default_locale),
      products: normalizeContextProducts(team?.products),
      sync_status: optionalString(team?.sync_status),
      last_seen_at: optionalString(team?.last_seen_at),
    },
    channel: {
      name: optionalString(channel?.name) ?? fallback.channel?.name,
      display_name: optionalString(channel?.display_name) ?? fallback.channel?.display_name,
      visibility: channelVisibility(channel?.visibility),
      is_active: typeof channel?.is_active === "boolean" ? channel.is_active : undefined,
      sync_status: optionalString(channel?.sync_status),
    },
  };
}

export function normalizeRecentThreads(value: unknown): RecentNotifierThread[] {
  if (!Array.isArray(value)) return [];
  return value
    .flatMap((entry) => {
      if (!entry || typeof entry !== "object") return [];
      const source = entry as Record<string, unknown>;
      const id = optionalNumber(source.id);
      if (id === undefined) return [];
      return [
        {
          ...(source as unknown as RecentNotifierThread),
          id,
          message: optionalString(source.message) ?? "No message preview",
          new_messages_count: optionalNumber(source.new_messages_count) ?? 0,
          comments_count: optionalNumber(source.comments_count) ?? 0,
          is_read: source.is_read !== false,
        },
      ];
    })
    .slice(0, 10);
}

export function displayValue(value: unknown, fallback = "Not available") {
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (value === 0) return "0";
  if (value === null || value === undefined || value === "") return fallback;
  return String(value);
}

export function classifyContextLoadError(error: unknown): ContextLoadIssue {
  if (error instanceof HttpError) {
    if (error.status === 403)
      return {
        kind: "restricted",
        status: 403,
        message: "You do not have access to detailed context data.",
        retryable: false,
      };
    if (error.status === 404)
      return {
        kind: "unavailable",
        status: 404,
        message: "Detailed context is unavailable for this thread.",
        retryable: true,
      };
    return {
      kind: "partial",
      status: error.status,
      message: "Some context details could not be loaded.",
      retryable: true,
    };
  }
  return {
    kind: "partial",
    message: "Some context details could not be loaded.",
    retryable: true,
  };
}

export class ContextRequestEpoch {
  private current = 0;

  begin() {
    return ++this.current;
  }

  reset() {
    this.current++;
  }

  isCurrent(requestID: number) {
    return requestID === this.current;
  }
}

export function shouldLoadRecent(
  loaded: boolean,
  loading: boolean,
  force = false,
) {
  return force || (!loaded && !loading);
}

export class MutationCoordinator {
  private pending = new Set<string>();

  isPending(key: string) {
    return this.pending.has(key);
  }

  async run<T>(
    key: string,
    mutation: () => Promise<T>,
    refresh: () => Promise<unknown>,
  ) {
    if (this.pending.has(key)) return { executed: false as const };
    this.pending.add(key);
    try {
      const value = await mutation();
      await refresh();
      return { executed: true as const, value };
    } finally {
      this.pending.delete(key);
    }
  }
}

export class ConfirmationActionCoordinator {
  private task: (() => Promise<void>) | null = null;
  private pending = false;

  request(task: () => Promise<void>) {
    if (this.pending) return false;
    this.task = task;
    return true;
  }

  cancel() {
    if (this.pending) return false;
    this.task = null;
    return true;
  }

  isPending() {
    return this.pending;
  }

  async confirm() {
    if (!this.task || this.pending) return { executed: false as const };
    const task = this.task;
    this.pending = true;
    try {
      await task();
      this.task = null;
      return { executed: true as const };
    } finally {
      this.pending = false;
    }
  }
}

export async function copyContextValue(
  value: string,
  clipboard: Pick<Clipboard, "writeText"> | undefined = navigator.clipboard,
) {
  if (clipboard?.writeText) {
    await clipboard.writeText(value);
    return true;
  }
  const textarea = document.createElement("textarea");
  textarea.value = value;
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  const copied = document.execCommand("copy");
  textarea.remove();
  return copied;
}
