import { apiBlob, apiFetch } from "../api/client";
import type {
  Paged,
  SurveyAudiencePreview,
  SurveyAuditEvent,
  SurveyCampaign,
  SurveyDelivery,
  SurveyOptions,
  SurveyResponse,
  SurveyResponseRevision,
  SurveySchedule,
  SurveySettings,
  SurveyTemplate,
  SurveyType,
} from "./types";
const base = "/api/v1/surveys";
type RawTemplate = Record<string, unknown>;
function record(value: unknown): RawTemplate {
  return value !== null && typeof value === "object"
    ? (value as RawTemplate)
    : {};
}
function text(value: unknown, fallback = "") {
  return typeof value === "string" ? value : fallback;
}
function number(value: unknown, fallback = 0) {
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : fallback;
}
function strings(value: unknown) {
  return Array.isArray(value)
    ? value.filter((item): item is string => typeof item === "string")
    : [];
}
function normalizeTemplate(rawValue: unknown): SurveyTemplate {
  const raw = record(rawValue),
    version = record(raw.version),
    flatVersion = typeof raw.version === "number" ? raw.version : undefined;
  return {
    id: number(raw.id),
    name: text(raw.name),
    survey_type: text(raw.survey_type, "general") as SurveyType,
    is_active: Boolean(raw.is_active),
    version_id: number(raw.version_id ?? version.ID ?? version.id),
    version_number: number(
      raw.version_number ??
        raw.current_version ??
        version.Version ??
        flatVersion,
    ),
    locale: text(raw.locale ?? version.Locale ?? version.locale),
    direction:
      text(raw.direction ?? version.Direction ?? version.direction) ||
      undefined,
    title: text(raw.title ?? version.Title ?? version.title),
    message: text(raw.message ?? version.Message ?? version.message),
    close_confirmation_text:
      text(
        raw.close_confirmation_text ??
          version.CloseConfirmationText ??
          version.close_confirmation_text,
      ) || undefined,
    thank_you_text: text(
      raw.thank_you_text ?? version.ThankYouText ?? version.thank_you_text,
    ),
    low_score_text:
      text(
        raw.low_score_text ?? version.LowScoreText ?? version.low_score_text,
      ) || undefined,
    option_labels: strings(
      raw.option_labels ?? version.OptionLabels ?? version.option_labels,
    ),
    allowed_variables: strings(
      raw.allowed_variables ??
        version.AllowedVariables ??
        version.allowed_variables,
    ),
    updated_at:
      text(raw.updated_at ?? version.CreatedAt ?? version.created_at) ||
      undefined,
  };
}
export const surveysApi = {
  options: (type?: string) =>
    apiFetch<{ data: SurveyOptions }>(
      `${base}/options${type ? `?type=${type}` : ""}`,
    ),
  campaigns: (q = "") =>
    apiFetch<Paged<SurveyCampaign>>(`${base}/campaigns${q ? `?${q}` : ""}`),
  campaign: (id: number) => apiFetch<SurveyCampaign>(`${base}/campaigns/${id}`),
  deleteCampaign: (id: number) =>
    apiFetch(`${base}/campaigns/${id}`, { method: "DELETE" }),
  createCampaign: (body: unknown) =>
    apiFetch<SurveyCampaign>(`${base}/campaigns`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateCampaign: (id: number, body: unknown) =>
    apiFetch<SurveyCampaign>(`${base}/campaigns/${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  previewAudience: (body: unknown) =>
    apiFetch<SurveyAudiencePreview>(`${base}/campaigns/preview-audience`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  action: (id: number, action: string, body: unknown = {}) =>
    apiFetch(`${base}/campaigns/${id}/${action}`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  deliveries: (id: number) =>
    apiFetch<Paged<SurveyDelivery>>(`${base}/campaigns/${id}/deliveries`),
  audit: (id: number) =>
    apiFetch<{ data: SurveyAuditEvent[] }>(`${base}/campaigns/${id}/audit`),
  templates: async (type?: SurveyType) => {
    const response = await apiFetch<{ data: unknown[] }>(`${base}/templates`);
    const templates = (response.data ?? []).map(normalizeTemplate);
    return {
      ...response,
      data: type
        ? templates.filter((template) => template.survey_type === type)
        : templates,
    };
  },
  template: async (id: number) =>
    normalizeTemplate(await apiFetch<unknown>(`${base}/templates/${id}`)),
  createTemplate: async (body: unknown) =>
    normalizeTemplate(
      await apiFetch<unknown>(`${base}/templates`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    ),
  updateTemplate: async (id: number, body: unknown) =>
    normalizeTemplate(
      await apiFetch<unknown>(`${base}/templates/${id}`, {
        method: "PATCH",
        body: JSON.stringify(body),
      }),
    ),
  templateAction: (id: number, action: string) =>
    apiFetch(`${base}/templates/${id}/${action}`, { method: "POST" }),
  settings: () => apiFetch<SurveySettings>(`${base}/settings`),
  updateSettings: (body: unknown) =>
    apiFetch<SurveySettings>(`${base}/settings`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  testBot: () =>
    apiFetch<{ username: string; user_id: string }>(
      `${base}/settings/test-bot`,
      { method: "POST" },
    ),
  testSurveyTargets: (teamID?: number) =>
    apiFetch<{ data: { teams: Array<{ id: number; name: string }>; channels: Array<{ id: number; name: string; channel_name: string }> } }>(
      `${base}/settings/test-targets${teamID ? `?team_id=${teamID}` : ""}`,
    ),
  testSurvey: (body: { team_id: number; channel_id: number }) =>
    apiFetch(`${base}/settings/test-survey`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  analyticsStatus: () => apiFetch(`${base}/settings/analytics-status`),
  responses: (q = "") =>
    apiFetch<Paged<SurveyResponse>>(`${base}/responses${q ? `?${q}` : ""}`),
  revisions: (id: number) =>
    apiFetch<{ data: SurveyResponseRevision[] }>(
      `${base}/responses/${id}/revisions`,
    ),
  exportResponses: (q = "") =>
    apiBlob(`${base}/responses/export.csv${q ? `?${q}` : ""}`),
  responseFilterOptions: (q = "") =>
    apiFetch<{ data: { resolvers: Array<{ id: number; name: string }>; teams: Array<{ id: number; name: string }>; channels: Array<{ id: number; name: string }> } }>(
      `${base}/responses/filter-options${q ? `?${q}` : ""}`,
    ),
  schedules: () => apiFetch<{ data: SurveySchedule[] }>(`${base}/schedules`),
  createSchedule: (body: unknown) =>
    apiFetch<SurveySchedule>(`${base}/schedules`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateSchedule: (id: number, body: unknown) =>
    apiFetch<SurveySchedule>(`${base}/schedules/${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  deleteSchedule: (id: number) =>
    apiFetch(`${base}/schedules/${id}`, { method: "DELETE" }),
  runSchedule: (id: number) =>
    apiFetch(`${base}/schedules/${id}/run`, { method: "POST" }),
};
