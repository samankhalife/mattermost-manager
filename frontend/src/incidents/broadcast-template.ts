import type { ExternalIncident, IncidentUpdate } from './types';

export type IncidentBroadcastTemplate = {
  title: string;
  message: string;
  severity: 'info' | 'warning' | 'critical';
  status: string;
};

export type IncidentBroadcastOverrides = {
  title?: string;
  severity?: string;
  status?: string;
};

function label(value: string) {
  return value ? value.replace(/_/g, ' ').replace(/^./, character => character.toUpperCase()) : 'Unknown';
}

function statusLabel(value: string) {
  const normalized = value.toLowerCase();
  if (normalized === 'monitoring' || normalized === 'watching') return 'Watching';
  if (normalized === 'resolved' || normalized === 'fixed') return 'Fixed';
  return label(value);
}

function severity(value: string): IncidentBroadcastTemplate['severity'] {
  const normalized = value.toLowerCase();
  if (normalized === 'critical' || normalized === 'major') return 'critical';
  if (normalized === 'warning' || normalized === 'minor') return 'warning';
  return 'info';
}

function formatTime(value?: string) {
  if (!value) return undefined;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : date.toLocaleString();
}

/** Builds an editable publication draft from the incident's first reported update. */
export function buildIncidentBroadcastTemplate(
  incident: ExternalIncident,
  updates: IncidentUpdate[],
  overrides: IncidentBroadcastOverrides = {},
): IncidentBroadcastTemplate {
  const initial = [...updates].sort(
    (left, right) =>
      new Date(left.published_at).getTime() - new Date(right.published_at).getTime(),
  )[0] ?? incident.latest_update;
  const title = overrides.title ?? incident.title;
  const status = overrides.status ?? incident.status ?? initial?.status ?? 'investigating';
  const severityValue = overrides.severity ?? incident.severity;
  const lines = [
    '## 🚨 Incident Update',
    '',
    `**Status:** ${statusLabel(status)}`,
    `**Severity:** ${label(severityValue)}`,
    '',
    title,
  ];
  if (initial?.message?.trim()) lines.push('', initial.message.trim());
  const startedAt = formatTime(incident.started_at);
  if (startedAt) lines.push('', `**Started:** ${startedAt}`);
  const updatedAt = formatTime(initial?.published_at ?? incident.source_updated_at);
  if (updatedAt) lines.push(`**Last updated:** ${updatedAt}`);
  if (incident.source_url) lines.push('', `**Source:** ${incident.source_url}`);

  return {
    title,
    message: lines.join('\n'),
    severity: severity(severityValue),
    status,
  };
}
