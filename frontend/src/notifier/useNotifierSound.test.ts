import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  resetNotifierSoundForTests,
  useNotifierSound,
} from "./useNotifierSound";

class MockAudio {
  static failPlay = false;
  static instances: MockAudio[] = [];
  preload = "";
  muted = false;
  volume = 1;
  currentTime = 0;
  play = vi.fn(async () => {
    if (MockAudio.failPlay) throw new Error("blocked");
  });
  pause = vi.fn();
  constructor(public readonly src: string) {
    MockAudio.instances.push(this);
  }
}

describe("useNotifierSound", () => {
  beforeEach(() => {
    localStorage.clear();
    MockAudio.failPlay = false;
    MockAudio.instances = [];
    vi.stubGlobal("Audio", MockAudio);
    resetNotifierSoundForTests();
  });
  it("arms the provided bell asset and persists preferences", async () => {
    const sound = useNotifierSound();
    expect(sound.state.value).toBe("blocked");
    expect(sound.play()).toBe(false);
    expect(await sound.arm()).toBe(true);
    expect(sound.state.value).toBe("ready");
    expect(MockAudio.instances[0]?.src).toBe(
      "/mixkit-bell-notification-933.wav",
    );
    expect(sound.play()).toBe(true);
    expect(MockAudio.instances[0]?.volume).toBe(0.85);
    sound.muted.value = true;
    sound.volume.value = 0.25;
    await Promise.resolve();
    expect(
      JSON.parse(
        localStorage.getItem("mattermost-manager:notifier:sound:v1") || "{}",
      ),
    ).toEqual({ muted: true, volume: 0.25 });
  });
  it("retries arming after playback permission fails", async () => {
    const sound = useNotifierSound();
    MockAudio.failPlay = true;
    expect(await sound.arm()).toBe(false);
    expect(sound.armed.value).toBe(false);
    MockAudio.failPlay = false;
    expect(await sound.arm()).toBe(true);
    expect(sound.armed.value).toBe(true);
  });
  it("rate limits ordinary notifications but allows an explicit test", async () => {
    const sound = useNotifierSound();
    await sound.arm();
    expect(sound.play()).toBe(true);
    expect(sound.play()).toBe(false);
    expect(await sound.test()).toBe(true);
    expect(MockAudio.instances[0]?.play).toHaveBeenCalledTimes(4);
  });
});
