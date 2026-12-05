import { afterEach, describe, expect, it, vi } from "vitest";
import {
  createIntegration,
  listIntegrations,
  setIntegrationEnabled,
  testIntegration,
} from "./api";
import type { IntegrationPayload } from "./types";

const payload: IntegrationPayload = {
  name: "Organization Jira",
  provider: "jira_cloud",
  base_url: "https://company.atlassian.net",
  enabled: true,
  configuration: {
    email: "integration@example.com",
    project_allowlist: ["OPS"],
    preview_enabled: true,
    receive_updates: true,
    color: "#3b82f6",
    icon: "pi pi-ticket",
  },
  credentials: {
    email: "integration@example.com",
    api_token: "write-only-secret",
  },
};

function response(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe("integrations API", () => {
  it("loads the redacted integration list", async () => {
    const fetch = vi.fn().mockResolvedValue(
      response({
        data: [
          {
            id: 1,
            name: "Organization Jira",
            provider: "jira_cloud",
            base_url: "https://company.atlassian.net",
            enabled: true,
            status: "connected",
            configuration: {
              preview_enabled: true,
              receive_updates: true,
              color: "#3b82f6",
              icon: "pi pi-ticket",
            },
            credentials_configured: true,
            credential_hint: "…abcd",
          },
        ],
      }),
    );
    vi.stubGlobal("fetch", fetch);

    const items = await listIntegrations();

    expect(items).toHaveLength(1);
    expect(items[0]).not.toHaveProperty("credential");
    expect(fetch).toHaveBeenCalledWith(
      "/api/v1/settings/integrations",
      expect.objectContaining({ credentials: "omit" }),
    );
  });

  it("sends credentials only in the write request body", async () => {
    const fetch = vi.fn().mockResolvedValue(
      response({
        data: {
          id: 2,
          ...payload,
          credentials: undefined,
          status: "unknown",
          credentials_configured: true,
        },
      }),
    );
    vi.stubGlobal("fetch", fetch);

    await createIntegration(payload);

    const init = fetch.mock.calls[0][1] as RequestInit;
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toMatchObject({
      credentials: { api_token: "write-only-secret" },
    });
  });

  it("uses a minimal patch for enable and disable", async () => {
    const fetch = vi.fn().mockResolvedValue(response({ data: { id: 7 } }));
    vi.stubGlobal("fetch", fetch);

    await setIntegrationEnabled(7, false);

    expect(fetch).toHaveBeenCalledWith(
      "/api/v1/settings/integrations/7",
      expect.objectContaining({ method: "PATCH", body: '{"enabled":false}' }),
    );
  });

  it("tests an unsaved draft without persisting it", async () => {
    const fetch = vi.fn().mockResolvedValue(
      response({ data: { status: "connected", latency_ms: 45 } }),
    );
    vi.stubGlobal("fetch", fetch);

    await expect(testIntegration(null, payload)).resolves.toMatchObject({
      status: "connected",
      latency_ms: 45,
    });
    expect(fetch).toHaveBeenCalledWith(
      "/api/v1/settings/integrations/test",
      expect.objectContaining({ method: "POST" }),
    );
  });
});
