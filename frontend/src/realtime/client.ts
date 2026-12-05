import { apiFetch } from "../api/client";
import type { RealtimeConnectionState, RealtimeEvent } from "./types";
export type { RealtimeConnectionState, RealtimeEvent } from "./types";

export type RealtimeClientOptions = {
  onEvent: (event: RealtimeEvent) => void;
  onStateChange?: (state: RealtimeConnectionState) => void;
  onError?: (message: string) => void;
  url?: string;
  reconnectDelayMs?: number;
};

type TicketResponse = { ticket: string; expires_in: number };

function realtimeURL(ticket: string) {
  const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
  const url = new URL(`${protocol}//${window.location.host}/api/v1/realtime`);
  url.searchParams.set("ticket", ticket);
  return url.toString();
}

export class RealtimeClient {
  private socket?: WebSocket;
  private reconnectTimer?: number;
  private stopped = true;
  private connecting = false;
  private readonly topics = new Set<string>();
  private readonly reconnectDelay: number;

  constructor(private readonly options: RealtimeClientOptions) {
    this.reconnectDelay = options.reconnectDelayMs ?? 1_000;
  }

  start() {
    if (!this.stopped) return;
    this.stopped = false;
    void this.connect();
  }

  stop() {
    this.stopped = true;
    if (this.reconnectTimer) window.clearTimeout(this.reconnectTimer);
    this.socket?.close();
    this.socket = undefined;
  }

  subscribe(topic: string) {
    this.topics.add(topic);
    this.send({ type: "subscribe", topic });
  }

  unsubscribe(topic: string) {
    this.topics.delete(topic);
    this.send({ type: "unsubscribe", topic });
  }

  private async connect() {
    if (this.stopped || this.connecting) return;
    this.connecting = true;
    this.options.onStateChange?.("connecting");
    try {
      let url = this.options.url;
      if (!url) {
        const response = await apiFetch<TicketResponse>(
          "/api/v1/auth/realtime-ticket",
          { method: "POST" },
        );
        url = realtimeURL(response.ticket);
      }
      if (this.stopped) return;
      this.socket = new WebSocket(url);
      this.socket.onopen = () => {
        this.options.onStateChange?.("connected");
        if (!this.topics.size) this.topics.add("notifier");
        for (const topic of this.topics)
          this.send({ type: "subscribe", topic });
      };
      this.socket.onmessage = (message) => {
        try {
          this.options.onEvent(
            JSON.parse(String(message.data)) as RealtimeEvent,
          );
        } catch {
          /* Ignore malformed realtime payloads. */
        }
      };
      this.socket.onerror = () => {
        this.options.onError?.("Realtime connection failed");
        this.socket?.close();
      };
      this.socket.onclose = () => {
        this.socket = undefined;
        if (!this.stopped) this.scheduleReconnect();
      };
    } catch (error) {
      this.options.onError?.(
        error instanceof Error
          ? error.message
          : "Realtime ticket request failed",
      );
      if (!this.stopped) this.scheduleReconnect();
    } finally {
      this.connecting = false;
    }
  }

  private scheduleReconnect() {
    this.options.onStateChange?.("disconnected");
    if (this.reconnectTimer) window.clearTimeout(this.reconnectTimer);
    this.reconnectTimer = window.setTimeout(
      () => void this.connect(),
      this.reconnectDelay,
    );
  }

  private send(command: { type: string; topic?: string }) {
    if (this.socket?.readyState === WebSocket.OPEN)
      this.socket.send(JSON.stringify(command));
  }
}

export function createRealtimeClient(options: RealtimeClientOptions) {
  const client = new RealtimeClient(options);
  return { start: () => client.start(), stop: () => client.stop() };
}
