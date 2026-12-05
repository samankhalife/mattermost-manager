import { describe, expect, it } from "vitest";
import { buildIncidentBroadcastTemplate } from "./broadcast-template";
import type { ExternalIncident } from "./types";

const incident: ExternalIncident = {
  id: 12,
  source_id: 1,
  external_id: "incident-12",
  title: "Payment processing disruption",
  status: "investigating",
  severity: "critical",
  source_url: "https://status.example.test/incidents/12",
  started_at: "2026-10-30T02:00:00Z",
  first_seen_at: "2026-10-30T02:01:00Z",
  last_seen_at: "2026-10-30T02:05:00Z",
  updates_count: 1,
};

const updates = [
  {
    id: 2,
    incident_id: 12,
    external_id: "update-2",
    status: "monitoring",
    message: "Payment processing has recovered and is being monitored.",
    published_at: "2026-10-30T02:08:00Z",
  },
  {
    id: 1,
    incident_id: 12,
    external_id: "update-1",
    status: "investigating",
    message: "We are investigating elevated payment failures.",
    published_at: "2026-10-30T02:04:00Z",
  },
];

describe("buildIncidentBroadcastTemplate", () => {
  it("builds an editable template from the first chronological update", () => {
    const result = buildIncidentBroadcastTemplate(incident, updates);
    expect(result.title).toBe(incident.title);
    expect(result.severity).toBe("critical");
    expect(result.status).toBe("investigating");
    expect(result.message).toContain("## 🚨 Incident Update");
    expect(result.message).toContain(updates[1].message);
    expect(result.message).not.toContain(updates[0].message);
    expect(result.message).toContain(
      "**Source:** https://status.example.test/incidents/12",
    );
  });

  it("regenerates status, severity, and title while preserving source content", () => {
    const result = buildIncidentBroadcastTemplate(incident, updates, {
      title: "Updated title",
      severity: "warning",
      status: "monitoring",
    });
    expect(result.message).toContain("**Status:** Watching");
    expect(result.message).toContain("**Severity:** Warning");
    expect(result.message).toContain("Updated title");
    expect(result.message).toContain(updates[1].message);
    expect(result.message).not.toContain(updates[0].message);
  });

  it("uses lifecycle display labels while preserving canonical status values", () => {
    const watching = buildIncidentBroadcastTemplate(incident, updates, {
      status: "monitoring",
    });
    const fixed = buildIncidentBroadcastTemplate(incident, updates, {
      status: "resolved",
    });
    expect(watching.status).toBe("monitoring");
    expect(watching.message).toContain("**Status:** Watching");
    expect(fixed.status).toBe("resolved");
    expect(fixed.message).toContain("**Status:** Fixed");
  });

  it("handles incidents without updates or source links", () => {
    const result = buildIncidentBroadcastTemplate(
      { ...incident, source_url: undefined },
      [],
    );
    expect(result.message).toContain(incident.title);
    expect(result.message).not.toContain("undefined");
  });
});
