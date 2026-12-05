import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "./store";
import { clearTokens, storeTokenResponse } from "./token-manager";

function response(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("auth store", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    clearTokens(false);
    vi.restoreAllMocks();
  });

  it("reports an unavailable authentication service", async () => {
    storeTokenResponse({
      access_token: "access",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    vi.stubGlobal(
      "fetch",
      vi.fn().mockRejectedValue(new TypeError("Failed to fetch")),
    );
    const store = useAuthStore();
    await store.me();
    expect(store.initialized).toBe(true);
    expect(store.isAuthenticated).toBe(false);
    expect(store.error).toBe("Failed to fetch");
  });

  it("stores login tokens and user", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          response(200, {
            access_token: "access",
            refresh_token: "refresh",
            token_type: "Bearer",
            expires_in: 60,
            refresh_expires_in: 120,
            user: { id: 1, permissions: [] },
          }),
        ),
    );
    const store = useAuthStore();
    await store.login("admin@example.test", "secret");
    expect(store.isAuthenticated).toBe(true);
    expect(store.user?.id).toBe(1);
  });

  it("bootstraps the current user from persisted tokens", async () => {
    storeTokenResponse({
      access_token: "access",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(response(200, { id: 2, permissions: [] })),
    );
    const store = useAuthStore();
    await store.bootstrap();
    expect(store.user?.id).toBe(2);
    expect(store.initialized).toBe(true);
  });
});
