import { beforeEach, describe, expect, it, vi } from "vitest";
import { apiFetch } from "./client";
import { clearTokens, storeTokenResponse } from "../auth/token-manager";

function response(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("api client", () => {
  beforeEach(() => {
    localStorage.clear();
    clearTokens(false);
    vi.restoreAllMocks();
  });

  it("adds the access bearer token", async () => {
    storeTokenResponse({
      access_token: "access",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    const fetchMock = vi.fn().mockResolvedValue(response(200, { ok: true }));
    vi.stubGlobal("fetch", fetchMock);
    await apiFetch("/api/v1/auth/me");
    expect(
      new Headers(fetchMock.mock.calls[0][1].headers).get("Authorization"),
    ).toBe("Bearer access");
  });

  it("performs one shared refresh for concurrent 401 responses", async () => {
    storeTokenResponse({
      access_token: "old",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    let protectedCalls = 0;
    let refreshCalls = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (path: string) => {
        if (path === "/api/v1/auth/refresh") {
          refreshCalls++;
          return response(200, {
            access_token: "new",
            refresh_token: "next",
            token_type: "Bearer",
            expires_in: 60,
            refresh_expires_in: 120,
          });
        }
        protectedCalls++;
        return protectedCalls <= 2
          ? response(401, { message: "expired" })
          : response(200, { ok: true });
      }),
    );
    await Promise.all([apiFetch("/api/v1/a"), apiFetch("/api/v1/b")]);
    expect(refreshCalls).toBe(1);
  });

  it("does not retry a second unauthorized response", async () => {
    storeTokenResponse({
      access_token: "old",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    const fetchMock = vi.fn(async (path: string) =>
      path === "/api/v1/auth/refresh"
        ? response(200, {
            access_token: "new",
            refresh_token: "next",
            token_type: "Bearer",
            expires_in: 60,
            refresh_expires_in: 120,
          })
        : response(401, { message: "unauthorized" }),
    );
    vi.stubGlobal("fetch", fetchMock);
    await expect(apiFetch("/api/v1/protected")).rejects.toMatchObject({
      status: 401,
    });
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
});
