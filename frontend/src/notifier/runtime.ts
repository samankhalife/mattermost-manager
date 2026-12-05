import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { createRealtimeClient } from "../realtime/client";
import type { RealtimeConnectionState, RealtimeEvent } from "../realtime/types";
import { useNotifierSound } from "./useNotifierSound";

const audibleTypes = new Set([
  "notification.created",
  "message.created",
  "posted",
]);
const updateTypes = new Set([
  ...audibleTypes,
  "message.updated",
  "post_edited",
  "post_deleted",
]);

function eventID(event: RealtimeEvent) {
  return String(
    event.id ??
      event.data?.event_id ??
      event.data?.id ??
      `${event.type}:${event.data?.notification_id ?? event.data?.notifier_message_id ?? ""}`,
  );
}

function safeError(message: string) {
  return message
    .replace(/(Bearer\s+|ticket=)[^\s&]+/gi, "$1[redacted]")
    .slice(0, 240);
}

export const useNotifierRuntimeStore = defineStore("notifier-runtime", () => {
  const connectionState = ref<RealtimeConnectionState>("disconnected");
  const latestEvent = ref<RealtimeEvent | null>(null);
  const eventSequence = ref(0);
  const catchUpSequence = ref(0);
  const lastConnectedAt = ref<string>();
  const lastEventAt = ref<string>();
  const lastError = ref("");
  const sound = useNotifierSound();
  const seen = new Set<string>();
  let client: ReturnType<typeof createRealtimeClient> | undefined;
  let started = false;
  let wasDisconnected = false;

  function handleEvent(event: RealtimeEvent) {
    if (!updateTypes.has(event.type)) return;
    const id = eventID(event);
    if (seen.has(id)) return;
    seen.add(id);
    if (seen.size > 500) seen.delete(seen.values().next().value as string);
    latestEvent.value = event;
    lastEventAt.value = new Date().toISOString();
    eventSequence.value++;
    if (audibleTypes.has(event.type)) sound.play();
  }

  function handleState(state: RealtimeConnectionState) {
    connectionState.value = state;
    if (state === "disconnected") wasDisconnected = true;
    if (state === "connected") {
      lastConnectedAt.value = new Date().toISOString();
      lastError.value = "";
      if (wasDisconnected) catchUpSequence.value++;
      wasDisconnected = false;
    }
  }

  function start() {
    if (started) return;
    started = true;
    lastError.value = "";
    client = createRealtimeClient({
      onEvent: handleEvent,
      onStateChange: handleState,
      onError: (message) => {
        lastError.value = safeError(message);
      },
    });
    client.start();
  }

  function stop() {
    started = false;
    client?.stop();
    client = undefined;
    connectionState.value = "disconnected";
  }

  async function armSound() {
    return sound.arm();
  }
  async function testSound() {
    return sound.test();
  }

  return {
    connectionState,
    latestEvent,
    eventSequence,
    catchUpSequence,
    lastConnectedAt,
    lastEventAt,
    lastError,
    soundState: sound.state,
    muted: sound.muted,
    volume: sound.volume,
    soundReady: computed(() => sound.state.value === "ready"),
    start,
    stop,
    armSound,
    testSound,
  };
});
