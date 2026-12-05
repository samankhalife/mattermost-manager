import { beforeEach, describe, expect, it, vi } from "vitest";

class MockChannel {
  postMessage = vi.fn();
  addEventListener = vi.fn();
}
vi.stubGlobal("BroadcastChannel", MockChannel);

import { clearTokens, getTokens, storeTokenResponse } from "./token-manager";

describe("token manager", () => {
  beforeEach(() => {
    localStorage.clear();
    clearTokens(false);
  });

  it("persists access and refresh tokens with expiries", () => {
    storeTokenResponse({
      access_token: "access",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    expect(getTokens()).toEqual(
      expect.objectContaining({
        accessToken: "access",
        refreshToken: "refresh",
      }),
    );
    expect(localStorage.getItem("mattermost-manager:auth-tokens:v1")).toContain(
      "refresh",
    );
  });

  it("clears persisted tokens", () => {
    storeTokenResponse({
      access_token: "access",
      refresh_token: "refresh",
      token_type: "Bearer",
      expires_in: 60,
      refresh_expires_in: 120,
    });
    clearTokens(false);
    expect(getTokens()).toBeNull();
  });
});
