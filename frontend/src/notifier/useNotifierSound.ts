import { computed, ref, watch } from "vue";

const preferenceKey = "mattermost-manager:notifier:sound:v1";
const notificationSoundURL = "/mixkit-bell-notification-933.wav";
type Preferences = { muted: boolean; volume: number };
export type NotifierSoundState = "blocked" | "ready" | "muted" | "unsupported";

function savedPreferences(): Preferences {
  try {
    const saved = JSON.parse(
      localStorage.getItem(preferenceKey) || "{}",
    ) as Partial<Preferences>;
    return {
      muted: saved.muted === true,
      volume:
        typeof saved.volume === "number"
          ? Math.min(1, Math.max(0, saved.volume))
          : 0.85,
    };
  } catch {
    return { muted: false, volume: 0.85 };
  }
}

const saved = savedPreferences();
const muted = ref(saved.muted);
const volume = ref(saved.volume);
const armed = ref(false);
let audio: HTMLAudioElement | undefined;
let lastPlayedAt = 0;
let persistenceStarted = false;

export function resetNotifierSoundForTests() {
  audio = undefined;
  armed.value = false;
  muted.value = false;
  volume.value = 0.85;
  lastPlayedAt = 0;
}

function persistPreferences() {
  if (persistenceStarted) return;
  persistenceStarted = true;
  watch([muted, volume], () =>
    localStorage.setItem(
      preferenceKey,
      JSON.stringify({ muted: muted.value, volume: volume.value }),
    ),
  );
}

function audioSupported() {
  return typeof window !== "undefined" && typeof Audio !== "undefined";
}

function notificationAudio() {
  if (!audioSupported()) return undefined;
  if (!audio) {
    audio = new Audio(notificationSoundURL);
    audio.preload = "auto";
  }
  return audio;
}

export function useNotifierSound() {
  persistPreferences();
  const supported = computed(audioSupported);
  const state = computed<NotifierSoundState>(() => {
    if (!supported.value) return "unsupported";
    if (muted.value || volume.value === 0) return "muted";
    return armed.value ? "ready" : "blocked";
  });

  async function arm() {
    const current = notificationAudio();
    if (!current) {
      armed.value = false;
      return false;
    }
    const previousMuted = current.muted;
    const previousVolume = current.volume;
    try {
      current.muted = true;
      current.volume = 0;
      await current.play();
      current.pause();
      current.currentTime = 0;
      armed.value = true;
      return true;
    } catch {
      armed.value = false;
      return false;
    } finally {
      current.muted = previousMuted;
      current.volume = previousVolume;
    }
  }

  function play(ignoreRateLimit = false) {
    if (
      !armed.value ||
      muted.value ||
      volume.value === 0 ||
      (!ignoreRateLimit && Date.now() - lastPlayedAt < 800)
    )
      return false;
    const current = notificationAudio();
    if (!current) return false;
    current.pause();
    current.currentTime = 0;
    current.muted = false;
    current.volume = volume.value;
    void current.play().catch(() => {
      armed.value = false;
    });
    lastPlayedAt = Date.now();
    return true;
  }

  async function test() {
    if (!(await arm())) return false;
    return play(true);
  }

  return {
    muted,
    volume,
    armed: computed(() => armed.value),
    supported,
    state,
    arm,
    play,
    test,
  };
}
