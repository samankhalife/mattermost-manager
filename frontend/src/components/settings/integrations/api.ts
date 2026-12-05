import { apiFetch } from "../../../api/client";
import type {
  ConnectionTestResult,
  ExternalIntegration,
  IntegrationPayload,
} from "./types";

const basePath = "/api/v1/settings/integrations";

export async function listIntegrations() {
  const response = await apiFetch<{ data: ExternalIntegration[] }>(basePath);
  return response.data ?? [];
}

export async function createIntegration(payload: IntegrationPayload) {
  const response = await apiFetch<{ data: ExternalIntegration }>(basePath, {
    method: "POST",
    body: JSON.stringify(payload),
  });
  return response.data;
}

export async function updateIntegration(
  id: number,
  payload: IntegrationPayload,
) {
  const response = await apiFetch<{ data: ExternalIntegration }>(
    `${basePath}/${id}`,
    { method: "PATCH", body: JSON.stringify(payload) },
  );
  return response.data;
}

export async function deleteIntegration(id: number) {
  await apiFetch(`${basePath}/${id}`, { method: "DELETE" });
}

export async function setIntegrationEnabled(id: number, enabled: boolean) {
  const response = await apiFetch<{ data: ExternalIntegration }>(
    `${basePath}/${id}`,
    { method: "PATCH", body: JSON.stringify({ enabled }) },
  );
  return response.data;
}

export async function testIntegration(
  id: number | null,
  payload: IntegrationPayload,
) {
  const path = id == null ? `${basePath}/test` : `${basePath}/${id}/test`;
  const response = await apiFetch<{ data: ConnectionTestResult }>(path, {
    method: "POST",
    body: JSON.stringify(payload),
  });
  return response.data;
}
