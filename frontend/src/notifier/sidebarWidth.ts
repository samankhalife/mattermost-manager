export const conversationSidebarWidthKey =
  "mattermost-manager:conversation-sidebar-width:v1";
export const conversationSidebarDefaultWidth = 360;
export const conversationSidebarMinWidth = 260;
export const conversationSidebarMaxWidth = 560;

export function clampConversationSidebarWidth(value: number) {
  if (!Number.isFinite(value)) return conversationSidebarDefaultWidth;
  return Math.min(
    conversationSidebarMaxWidth,
    Math.max(conversationSidebarMinWidth, Math.round(value)),
  );
}

export function loadConversationSidebarWidth(
  storage: Pick<Storage, "getItem"> | undefined = typeof localStorage ===
  "undefined"
    ? undefined
    : localStorage,
) {
  if (!storage) return conversationSidebarDefaultWidth;
  const raw = storage.getItem(conversationSidebarWidthKey);
  if (!raw) return conversationSidebarDefaultWidth;
  return clampConversationSidebarWidth(Number(raw));
}

export function saveConversationSidebarWidth(
  value: number,
  storage: Pick<Storage, "setItem"> | undefined = typeof localStorage ===
  "undefined"
    ? undefined
    : localStorage,
) {
  const width = clampConversationSidebarWidth(value);
  storage?.setItem(conversationSidebarWidthKey, String(width));
  return width;
}
