import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { apiFetch, HttpError, refreshAccessToken } from "../api/client";
import {
  clearTokens,
  getTokens,
  onTokensChanged,
  storeTokenResponse,
  type TokenResponse,
} from "./token-manager";

export type User = {
  id?: string | number;
  name?: string;
  email?: string;
  username?: string;
  is_super_admin?: boolean;
  permissions?: string[];
};
type AuthResponse = TokenResponse & { user: User };

export const useAuthStore = defineStore("auth", () => {
  const user = ref<User | null>(null);
  const loading = ref(false);
  const initialized = ref(false);
  const error = ref<string | null>(null);
  const isAuthenticated = computed(
    () => user.value !== null && Boolean(getTokens()?.accessToken),
  );
  let refreshTimer: number | undefined;

  function armRefresh() {
    if (refreshTimer) window.clearTimeout(refreshTimer);
    const expiresAt = getTokens()?.accessExpiresAt;
    if (!expiresAt) return;
    refreshTimer = window.setTimeout(
      () => {
        void refresh().catch(() => undefined);
      },
      Math.max(1_000, expiresAt - Date.now() - 30_000),
    );
  }

  async function me() {
    loading.value = true;
    error.value = null;
    try {
      user.value = await apiFetch<User>("/api/v1/auth/me");
      armRefresh();
    } catch (cause) {
      user.value = null;
      if (!(cause instanceof HttpError && cause.status === 401))
        error.value =
          cause instanceof Error ? cause.message : "Authentication unavailable";
    } finally {
      loading.value = false;
      initialized.value = true;
    }
  }

  async function bootstrap() {
    if (initialized.value) return;
    const tokens = getTokens();
    if (!tokens) {
      initialized.value = true;
      return;
    }
    try {
      if (
        tokens.accessExpiresAt <= Date.now() + 5_000 &&
        tokens.refreshExpiresAt > Date.now()
      )
        await refreshAccessToken();
      await me();
    } catch {
      clearTokens();
      user.value = null;
      initialized.value = true;
    }
  }

  async function refresh() {
    await refreshAccessToken();
    await me();
  }

  async function login(email: string, password: string) {
    loading.value = true;
    error.value = null;
    try {
      const response = await apiFetch<AuthResponse>("/api/v1/auth/login", {
        method: "POST",
        body: JSON.stringify({ email, password }),
      });
      storeTokenResponse(response);
      user.value = response.user;
      initialized.value = true;
      armRefresh();
    } catch (cause) {
      error.value =
        cause instanceof Error ? cause.message : "Authentication unavailable";
      throw cause;
    } finally {
      loading.value = false;
    }
  }

  function hasPermission(slug: string) {
    return Boolean(
      user.value?.is_super_admin || user.value?.permissions?.includes(slug),
    );
  }
  function canView(slug: string) {
    return (
      hasPermission(slug) || hasPermission(slug.replace(/\.view$/, ".manage"))
    );
  }
  function canManage(slug: string) {
    return hasPermission(slug);
  }

  async function logout() {
    try {
      if (getTokens())
        await apiFetch("/api/v1/auth/logout", {
          method: "POST",
          body: JSON.stringify({ refresh_token: getTokens()?.refreshToken }),
        });
    } finally {
      clearTokens();
      user.value = null;
      initialized.value = true;
      if (refreshTimer) window.clearTimeout(refreshTimer);
    }
  }

  onTokensChanged((tokens) => {
    if (!tokens) {
      user.value = null;
      if (refreshTimer) window.clearTimeout(refreshTimer);
    } else armRefresh();
  });

  return {
    user,
    loading,
    initialized,
    error,
    isAuthenticated,
    me,
    bootstrap,
    refresh,
    login,
    logout,
    hasPermission,
    canView,
    canManage,
  };
});
