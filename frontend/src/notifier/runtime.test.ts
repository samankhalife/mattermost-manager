import { beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";

const start = vi.fn();
const stop = vi.fn();
let options: any;
vi.mock("../realtime/client", () => ({
  createRealtimeClient: vi.fn((value: any) => {
    options = value;
    return { start, stop };
  }),
}));
const play = vi.fn();
const arm = vi.fn().mockResolvedValue(true);
const test = vi.fn().mockResolvedValue(true);
vi.mock("./useNotifierSound", async () => {
  const { ref } = await import("vue");
  return {
    useNotifierSound: () => ({
      state: ref("ready"),
      muted: ref(false),
      volume: ref(0.5),
      play,
      arm,
      test,
    }),
  };
});

import { useNotifierRuntimeStore } from "./runtime";

describe("notifier runtime", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    start.mockClear();
    stop.mockClear();
    play.mockClear();
    options = undefined;
  });
  it("owns the realtime lifecycle and publishes global event signals", () => {
    const runtime = useNotifierRuntimeStore();
    runtime.start();
    expect(start).toHaveBeenCalledOnce();
    options.onStateChange("connected");
    options.onEvent({ type: "posted", data: { event_id: "1" } });
    expect(runtime.connectionState).toBe("connected");
    expect(runtime.eventSequence).toBe(1);
    expect(play).toHaveBeenCalledOnce();
    options.onEvent({ type: "posted", data: { event_id: "1" } });
    expect(runtime.eventSequence).toBe(1);
    options.onEvent({ type: "post_edited", data: { event_id: "2" } });
    expect(runtime.eventSequence).toBe(2);
    expect(play).toHaveBeenCalledOnce();
    runtime.stop();
    expect(stop).toHaveBeenCalledOnce();
  });
  it("emits a catch-up signal after reconnect and sanitizes connection errors", () => {
    const runtime = useNotifierRuntimeStore();
    runtime.start();
    options.onStateChange("disconnected");
    options.onError("ticket=secret-value failed");
    options.onStateChange("connected");
    expect(runtime.catchUpSequence).toBe(1);
    expect(runtime.lastError).toBe("");
  });
});
