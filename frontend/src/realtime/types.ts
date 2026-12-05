export type RealtimeEventType =
  | "notification.created"
  | "message.created"
  | string;

export type RealtimeEvent = {
  id?: string | number;
  topic?: string;
  type: RealtimeEventType;
  data?: {
    id?: string | number;
    event_id?: string | number;
    notification_id?: string | number;
    notifier_message_id?: string | number;
    [key: string]: unknown;
  };
};

export type RealtimeConnectionState =
  | "connecting"
  | "connected"
  | "disconnected";
