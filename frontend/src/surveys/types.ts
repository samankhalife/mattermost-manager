export type SurveyCampaignStatus =
  | "draft"
  | "ready"
  | "scheduled"
  | "queued"
  | "sending"
  | "paused"
  | "completed"
  | "completed_with_errors"
  | "cancelled"
  | "expired";
export type SurveyType = "conversation_csat" | "general";
export type SurveyTemplate = {
  id: number;
  name: string;
  survey_type: SurveyType;
  locale: string;
  direction?: string;
  title: string;
  message: string;
  close_confirmation_text?: string;
  thank_you_text: string;
  low_score_text?: string;
  option_labels: string[];
  allowed_variables?: string[];
  is_active: boolean;
  version_id: number;
  version_number: number;
  updated_at?: string;
};
export type SurveySettings = {
  central_end_enabled: boolean;
  close_confirmation_enabled: boolean;
  automatic_csat_enabled: boolean;
  conversation_template_id?: number;
  general_template_id?: number;
  send_delay_seconds: number;
  conversation_expiry_hours: number;
  campaign_expiry_days: number;
  cooldown_hours: number;
  allow_response_change: boolean;
  low_score_threshold: number;
  satisfied_score_threshold: number;
  delivery_rate_per_minute: number;
  batch_size: number;
  default_locale: string;
  monthly_timezone: string;
  expected_bot_username?: string;
  resolved_bot_username?: string;
  resolved_bot_user_id?: string;
  bot_status?: string;
  callback_base_url?: string;
  callback_url?: string;
  callback_status?: string;
  feature_flags?: Record<string, boolean>;
};
export type SurveyCampaign = {
  id: number;
  name: string;
  template_id: number;
  template_name?: string;
  status: SurveyCampaignStatus;
  target_mode: "selected_channels" | "selected_teams" | "all_active_channels";
  target_count: number;
  sent_count: number;
  responded_count: number;
  failed_count: number;
  coverage?: number;
  average_score?: number;
  scheduled_at?: string;
  expires_at?: string;
  created_by?: string;
  created_at: string;
};
export type SurveyAudiencePreview = {
  teams: number;
  channels: number;
  eligible_channels?: number;
  eligible_users: number;
  excluded: number;
  excluded_users?: number;
  warnings?: string[];
  targets?: Array<{ id: string; name: string; team?: string }>;
};
export type SurveyDelivery = {
  id: number;
  team?: string;
  channel?: string;
  status: string;
  remote_post_id?: string;
  attempts: number;
  sent_at?: string;
  responses: number;
  last_error?: string;
};
export type SurveyResponse = {
  id: number;
  score: number;
  survey_type: SurveyType;
  campaign_name?: string;
  notification_id?: number;
  user?: string;
  pseudonymous_user?: string;
  team?: string;
  channel?: string;
  resolver?: string;
  first_submitted_at: string;
  last_updated_at: string;
  changed: boolean;
  comment?: string;
};
export type SurveyResponseRevision = {
  id: number;
  previous_score?: number;
  new_score: number;
  changed_at: string;
  source: string;
};
export type SurveyAuditEvent = {
  id: number;
  action: string;
  actor?: string;
  created_at: string;
  details?: string;
};
export type SurveySchedule = {
  id: number;
  name: string;
  template_id: number;
  target_mode: string;
  day_of_month: number;
  local_time: string;
  timezone: string;
  is_active: boolean;
  next_run_at?: string;
  last_run_at?: string;
};
export type SurveyOption = { label: string; value: string | number };
export type SurveyOptions = {
  templates: SurveyOption[];
  teams: SurveyOption[];
  channels: SurveyOption[];
  users: SurveyOption[];
  locales: string[];
  timezones: string[];
};
export type Paged<T> = {
  data: T[];
  meta: { page: number; per_page: number; total: number; total_pages: number; has_more?: boolean };
};
