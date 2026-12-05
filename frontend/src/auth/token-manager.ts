export type AuthTokens = {
  accessToken: string;
  refreshToken: string;
  accessExpiresAt: number;
  refreshExpiresAt: number;
};

export type TokenResponse = {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  refresh_expires_in: number;
};

const storageKey = "mattermost-manager:auth-tokens:v1";
const channelName = "mattermost-manager-auth";
let cached: AuthTokens | null | undefined;
const listeners = new Set<(tokens: AuthTokens | null) => void>();
const channel =
  typeof BroadcastChannel !== "undefined"
    ? new BroadcastChannel(channelName)
    : undefined;

function valid(value: unknown): value is AuthTokens {
  if (!value || typeof value !== "object") return false;
  const item = value as Partial<AuthTokens>;
  return (
    typeof item.accessToken === "string" &&
    typeof item.refreshToken === "string" &&
    typeof item.accessExpiresAt === "number" &&
    typeof item.refreshExpiresAt === "number"
  );
}

function load(): AuthTokens | null {
  if (cached !== undefined) return cached;
  try {
    const parsed = JSON.parse(localStorage.getItem(storageKey) || "null");
    cached = valid(parsed) ? parsed : null;
  } catch {
    cached = null;
  }
  return cached;
}

function notify(tokens: AuthTokens | null) {
  for (const listener of listeners) listener(tokens);
}

export function getTokens() {
  return load();
}
export function getAccessToken() {
  return load()?.accessToken;
}
export function getRefreshToken() {
  return load()?.refreshToken;
}

export function storeTokenResponse(response: TokenResponse) {
  const now = Date.now();
  const tokens: AuthTokens = {
    accessToken: response.access_token,
    refreshToken: response.refresh_token,
    accessExpiresAt: now + Math.max(0, response.expires_in) * 1000,
    refreshExpiresAt: now + Math.max(0, response.refresh_expires_in) * 1000,
  };
  cached = tokens;
  localStorage.setItem(storageKey, JSON.stringify(tokens));
  channel?.postMessage({ type: "tokens-changed" });
  notify(tokens);
  return tokens;
}

export function clearTokens(broadcast = true) {
  cached = null;
  localStorage.removeItem(storageKey);
  if (broadcast) channel?.postMessage({ type: "logged-out" });
  notify(null);
}

export function onTokensChanged(listener: (tokens: AuthTokens | null) => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function reloadFromStorage() {
  cached = undefined;
  notify(load());
}

channel?.addEventListener("message", (event) => {
  if (event.data?.type === "logged-out") clearTokens(false);
  else if (event.data?.type === "tokens-changed") reloadFromStorage();
});

if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    if (event.key === storageKey) reloadFromStorage();
  });
}
