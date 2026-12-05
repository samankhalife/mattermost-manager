export type NotifierRow = {
  id: number;
  sender_name?: string;
  sender_username?: string;
  team_name?: string;
  message: string;
  new_messages_count: number;
  channel_name?: string;
  posted_at?: string;
  last_message_preview?: string;
  last_message_at?: string;
  assigned_to?: string;
  assigned_at?: string;
  acknowledged_by?: string;
  acknowledged_at?: string;
  product?: string;
  tag?: string;
  notes?: string;
  comments_count: number;
  thread_url?: string;
  is_read: boolean;
  assigned_to_agent_id?: number;
  product_id?: number;
  tag_id?: number;
  is_incident?: boolean;
  is_archived?: boolean;
  workflow_status?: "active" | "waiting" | "incident";
};

export type NotifierMessage = {
  id: string;
  user_id: string;
  username?: string;
  message: string;
  create_at: number;
  is_root: boolean;
};

export type NotifierHistoryEntry = {
  id: number;
  action: string;
  agent_id?: number;
  agent_name?: string;
  actor_name?: string;
  subject_name?: string;
  assignee_name?: string;
  previous_agent_name?: string;
  previous_assignee_name?: string;
  product_name?: string;
  previous_product_name?: string;
  tag_name?: string;
  previous_tag_name?: string;
  detail?: string;
  changes?: Record<
    string,
    { previous?: string | number | boolean | null; current?: string | number | boolean | null }
  >;
  notes?: string;
  new_notes?: string;
  created_at: string;
  edited_at?: string;
  deleted_at?: string;
  can_edit?: boolean;
  can_delete?: boolean;
};

export type ConversationSection = "all" | "notes" | "user" | "history";

export type NotifierAgent = {
  id: number;
  name: string;
  email: string;
  mattermost_user_id?: string;
  role_name?: string;
  role_color?: string;
};

export type ConversationTimelineItem = {
  id: string;
  sourceNote?: NotifierHistoryEntry;
  kind: "message" | "note";
  author: string;
  text: string;
  timestamp: number;
  user_id?: string;
  is_agent?: boolean;
  agent_color?: string;
  is_root?: boolean;
  action?: string;
  product?: string;
  tag?: string;
  edited_at?: string;
};

export type NotifierProductTag = {
  id: number;
  name: string;
  is_active?: boolean;
};
export type NotifierProduct = {
  id: number;
  name: string;
  is_active?: boolean;
  tags?: NotifierProductTag[];
};
export type NotifierVisibleColumns = {
  message: boolean;
  acknowledged: boolean;
  assigned: boolean;
  product: boolean;
};
