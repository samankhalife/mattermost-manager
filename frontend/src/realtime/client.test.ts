import { beforeEach, describe, expect, it, vi } from "vitest";
import { createRealtimeClient } from "./client";
import { clearTokens, storeTokenResponse } from "../auth/token-manager";

class MockSocket {
  static OPEN = 1;
  static instances: MockSocket[] = [];
  onopen?: () => void;
  onclose?: () => void;
  onerror?: () => void;
  onmessage?: (event: MessageEvent) => void;
  sent: string[] = [];
  readyState = MockSocket.OPEN;
  constructor(readonly url: string) {
    MockSocket.instances.push(this);
  }
  send(value: string) {
    this.sent.push(value);
  }
  close() {
    this.onclose?.();
  }
}
function response(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  MockSocket.instances = [];
  localStorage.clear();
  clearTokens(false);
  storeTokenResponse({
    access_token: "access",
    refresh_token: "refresh",
    token_type: "Bearer",
    expires_in: 60,
    refresh_expires_in: 120,
  });
});

describe("realtime client", () => {
  it("obtains a one-time ticket, subscribes, and forwards events", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          response(200, { ticket: "ticket-1", expires_in: 30 }),
        ),
    );
    vi.stubGlobal("WebSocket", MockSocket);
    const onEvent = vi.fn();
    const client = createRealtimeClient({ onEvent });
    client.start();
    await vi.waitFor(() => expect(MockSocket.instances).toHaveLength(1));
    const socket = MockSocket.instances[0];
    expect(socket.url).toContain("ticket=ticket-1");
    socket.onopen?.();
    socket.onmessage?.({
      data: JSON.stringify({
        type: "notification.created",
        data: { event_id: "1" },
      }),
    } as MessageEvent);
    expect(socket.sent).toContain(
      JSON.stringify({ type: "subscribe", topic: "notifier" }),
    );
    expect(onEvent).toHaveBeenCalledWith(
      expect.objectContaining({ type: "notification.created" }),
    );
    client.stop();
  });
});
