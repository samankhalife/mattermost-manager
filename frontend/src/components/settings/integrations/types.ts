export type IntegrationProvider = "jira_data_center" | "jira_cloud" | "mattermost";
export type JiraAuthMode = "pat" | "basic";
export type IntegrationStatus = "unknown" | "connected" | "degraded" | "failed";

export type IntegrationConfiguration = {
  deployment?: "cloud" | "data_center";
  auth_mode?: JiraAuthMode;
  username?: string;
  email?: string;
  project_allowlist?: string[];
  channel_allowlist?: string[];
  preview_enabled: boolean;
  receive_updates: boolean;
  color: string;
  icon: string;
};

export type ExternalIntegration = {
  id: number;
  name: string;
  provider: IntegrationProvider;
  base_url: string;
  public_url?: string;
  enabled: boolean;
  status: IntegrationStatus;
  configuration: IntegrationConfiguration;
  credentials_configured: boolean;
  credential_hint?: string;
  credentials_updated_at?: string;
  last_tested_at?: string;
  last_success_at?: string;
  last_error_message?: string;
};

export type IntegrationDraft = {
  name: string;
  provider: IntegrationProvider;
  base_url: string;
  public_url: string;
  enabled: boolean;
  credential: string;
  credentials_configured: boolean;
  credential_hint: string;
  auth_mode: JiraAuthMode;
  username: string;
  email: string;
  allowlist: string;
  preview_enabled: boolean;
  receive_updates: boolean;
  color: string;
  icon: string;
};

export type IntegrationPayload = {
  name: string;
  provider: IntegrationProvider;
  base_url: string;
  public_url?: string;
  enabled: boolean;
  configuration: IntegrationConfiguration;
  credentials?: {
    username?: string;
    email?: string;
    api_token?: string;
    personal_token?: string;
    password?: string;
    token?: string;
  };
};

export type ConnectionTestResult = {
  status: IntegrationStatus;
  latency_ms?: number;
  identity?: string;
  server_version?: string;
  message?: string;
};
