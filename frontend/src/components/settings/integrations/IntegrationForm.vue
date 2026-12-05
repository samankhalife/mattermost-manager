<script setup lang="ts">
import { computed, reactive, watch } from "vue";
import Checkbox from "primevue/checkbox";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import type {
  ConnectionTestResult,
  ExternalIntegration,
  IntegrationDraft,
  IntegrationPayload,
  IntegrationProvider,
  JiraAuthMode,
} from "./types";

const props = defineProps<{
  visible: boolean;
  value?: ExternalIntegration | null;
  saving?: boolean;
  testing?: boolean;
  testResult?: ConnectionTestResult | null;
  error?: string;
}>();
const emit = defineEmits<{
  "update:visible": [value: boolean];
  save: [payload: IntegrationPayload];
  test: [payload: IntegrationPayload];
}>();

const providerOptions: Array<{ label: string; value: IntegrationProvider }> = [
  { label: "Jira Data Center / Self-hosted", value: "jira_data_center" },
  { label: "Jira Cloud", value: "jira_cloud" },
  { label: "Organizational Mattermost", value: "mattermost" },
];
const jiraAuthOptions: Array<{ label: string; value: JiraAuthMode }> = [
  { label: "Personal access token (recommended)", value: "pat" },
  { label: "Username and password / token", value: "basic" },
];
const iconOptions = [
  { label: "Link", value: "pi pi-link" },
  { label: "Ticket", value: "pi pi-ticket" },
  { label: "Comments", value: "pi pi-comments" },
  { label: "Building", value: "pi pi-building" },
];
const form = reactive<IntegrationDraft>(emptyDraft());
const title = computed(() =>
  props.value ? `Edit ${props.value.name}` : "Add integration",
);
const isJira = computed(() => form.provider !== "mattermost");
const providerLabel = computed(() => {
  if (form.provider === "jira_data_center") return "Jira Data Center";
  if (form.provider === "jira_cloud") return "Jira Cloud";
  return "Organizational Mattermost";
});
const allowlistLabel = computed(() =>
  isJira.value ? "Allowed Jira project keys" : "Allowed Mattermost channels",
);
const valid = computed(
  () =>
    Boolean(form.name.trim()) &&
    isHTTPS(form.base_url) &&
    (!form.public_url.trim() || isHTTPS(form.public_url)) &&
    (form.credentials_configured || Boolean(form.credential.trim())) &&
    (!isJira.value || form.auth_mode === "pat" || Boolean(form.username.trim())) &&
    (form.provider !== "jira_cloud" || Boolean(form.email.trim())),
);

function emptyDraft(): IntegrationDraft {
  return {
    name: "",
    provider: "jira_data_center",
    base_url: "",
    public_url: "",
    enabled: true,
    credential: "",
    credentials_configured: false,
    credential_hint: "",
    auth_mode: "pat",
    username: "",
    email: "",
    allowlist: "",
    preview_enabled: true,
    receive_updates: false,
    color: "#3b82f6",
    icon: "pi pi-ticket",
  };
}
function isHTTPS(value: string) {
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}
function reset(value?: ExternalIntegration | null) {
  Object.assign(form, emptyDraft());
  if (!value) return;
  Object.assign(form, {
    name: value.name,
    provider: value.provider,
    base_url: value.base_url,
    public_url: value.public_url || "",
    enabled: value.enabled,
    credentials_configured: value.credentials_configured,
    credential_hint: value.credential_hint || "",
    auth_mode: value.configuration.auth_mode || "pat",
    username: value.configuration.username || "",
    email: value.configuration.email || "",
    allowlist:
      (value.provider !== "mattermost"
        ? value.configuration.project_allowlist
        : value.configuration.channel_allowlist
      )?.join(", ") || "",
    preview_enabled: value.configuration.preview_enabled,
    receive_updates: value.configuration.receive_updates,
    color: value.configuration.color || "#3b82f6",
    icon: value.configuration.icon || "pi pi-link",
  });
}
function payload(): IntegrationPayload {
  const allowlist = form.allowlist
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);
  const configuration: IntegrationPayload["configuration"] = {
    preview_enabled: form.preview_enabled,
    receive_updates: form.receive_updates,
    color: form.color,
    icon: form.icon,
    ...(isJira.value
      ? {
          deployment: form.provider === "jira_cloud" ? "cloud" : "data_center",
          auth_mode: form.auth_mode,
          username: form.username.trim() || undefined,
          email: form.email.trim() || undefined,
          project_allowlist: allowlist,
        }
      : { channel_allowlist: allowlist }),
  };
  const result: IntegrationPayload = {
    name: form.name.trim(),
    provider: form.provider,
    base_url: form.base_url.trim(),
    public_url: form.public_url.trim() || undefined,
    enabled: form.enabled,
    configuration,
  };
  if (form.credential.trim()) {
    if (form.provider === "jira_cloud") {
      result.credentials = {
        email: form.email.trim(),
        api_token: form.credential.trim(),
      };
    } else if (form.provider === "jira_data_center") {
      result.credentials = form.auth_mode === "pat"
        ? { personal_token: form.credential.trim() }
        : {
            username: form.username.trim(),
            password: form.credential.trim(),
          };
    } else {
      result.credentials = { token: form.credential.trim() };
    }
  }
  return result;
}
function setProvider(value: IntegrationProvider) {
  form.provider = value;
  form.icon = value === "mattermost" ? "pi pi-comments" : "pi pi-ticket";
  form.auth_mode = "pat";
}
watch(() => [props.visible, props.value] as const, ([visible]) => {
  if (visible) reset(props.value);
}, { immediate: true });
</script>

<template>
  <Dialog
    :visible="visible"
    modal
    :header="title"
    class="integration-dialog"
    :style="{ width: 'min(760px, 94vw)' }"
    @update:visible="emit('update:visible', $event)"
  >
    <form
      class="integration-form"
      @submit.prevent="emit('save', payload())"
    >
      <Message
        v-if="error"
        severity="error"
        :closable="false"
      >
        {{ error }}
      </Message>
      <div class="integration-form-grid">
        <label class="field">
          <span>Provider</span>
          <Select
            :model-value="form.provider"
            :options="providerOptions"
            option-label="label"
            option-value="value"
            fluid
            :disabled="Boolean(value)"
            @update:model-value="setProvider($event as IntegrationProvider)"
          />
          <small v-if="form.provider === 'jira_data_center'">Use this for Jira Data Center or another self-hosted Jira deployment.</small>
          <small v-else-if="form.provider === 'jira_cloud'">Use this only for Atlassian-hosted Jira Cloud.</small>
          <small v-else>This connection is separate from the primary Mattermost server.</small>
        </label>
        <label class="field">
          <span>Display name</span>
          <InputText
            v-model="form.name"
            required
            fluid
            placeholder="Organization Jira"
          />
        </label>
        <label class="field integration-span-two">
          <span>HTTPS base URL</span>
          <InputText
            v-model="form.base_url"
            required
            type="url"
            fluid
            :placeholder="form.provider === 'jira_cloud' ? 'https://company.atlassian.net' : form.provider === 'jira_data_center' ? 'https://jira.internal.example' : 'https://chat.company.test'"
          />
          <small v-if="form.base_url && !isHTTPS(form.base_url)">Only valid HTTPS URLs are accepted.</small>
        </label>
        <label
          v-if="form.provider === 'mattermost'"
          class="field integration-span-two"
        >
          <span>Browser-facing public URL (optional)</span>
          <InputText
            v-model="form.public_url"
            type="url"
            fluid
            placeholder="https://chat.company.test"
          />
        </label>
        <label
          v-if="form.provider === 'jira_data_center'"
          class="field"
        >
          <span>Authentication method</span>
          <Select
            v-model="form.auth_mode"
            :options="jiraAuthOptions"
            option-label="label"
            option-value="value"
            fluid
          />
        </label>
        <label
          v-if="form.provider === 'jira_data_center' && form.auth_mode === 'basic'"
          class="field"
        >
          <span>Jira username</span>
          <InputText
            v-model="form.username"
            required
            fluid
            autocomplete="username"
          />
        </label>
        <label
          v-if="form.provider === 'jira_cloud'"
          class="field"
        >
          <span>Jira account email</span>
          <InputText
            v-model="form.email"
            type="email"
            required
            fluid
            autocomplete="username"
          />
        </label>
        <label class="field">
          <span>{{ form.provider === 'jira_data_center' && form.auth_mode === 'basic' ? 'Jira password / API token' : `${providerLabel} token` }}</span>
          <InputText
            v-model="form.credential"
            type="password"
            fluid
            autocomplete="new-password"
            :placeholder="form.credentials_configured ? `Configured ${form.credential_hint || ''}; leave blank to keep it` : 'Enter a write-only token'"
          />
          <small>Credentials are write-only and are never returned by the API.</small>
          <small v-if="form.provider === 'jira_data_center'">Private CA certificates are not uploaded here yet; the API host must trust your Jira TLS certificate.</small>
        </label>
        <label class="field integration-span-two">
          <span>{{ allowlistLabel }}</span>
          <InputText
            v-model="form.allowlist"
            fluid
            :placeholder="isJira ? 'OPS, NET, SEC' : 'town-square, incident-response'"
          />
          <small>Comma-separated values. Only allowlisted destinations may be previewed or updated.</small>
        </label>
        <label class="field">
          <span>Link color</span>
          <InputText
            v-model="form.color"
            type="color"
            class="integration-color-input"
          />
        </label>
        <label class="field">
          <span>Link icon</span>
          <Select
            v-model="form.icon"
            :options="iconOptions"
            option-label="label"
            option-value="value"
            fluid
          />
        </label>
      </div>
      <div
        class="integration-capabilities"
        aria-label="Integration capabilities"
      >
        <label>
          <Checkbox
            v-model="form.preview_enabled"
            binary
            input-id="integration-preview"
          />
          Enrich recognized links with cached previews
        </label>
        <label>
          <Checkbox
            v-model="form.receive_updates"
            binary
            input-id="integration-updates"
          />
          Receive external updates
        </label>
        <label>
          <Checkbox
            v-model="form.enabled"
            binary
            input-id="integration-enabled"
          />
          Enable this integration
        </label>
      </div>
      <Message
        v-if="testResult"
        :severity="testResult.status === 'connected' ? 'success' : testResult.status === 'degraded' ? 'warn' : 'error'"
        :closable="false"
      >
        {{ testResult.message || `Connection ${testResult.status}` }}
        <span v-if="testResult.identity"> · {{ testResult.identity }}</span>
        <span v-if="testResult.latency_ms != null"> · {{ testResult.latency_ms }}ms</span>
      </Message>
      <div class="integration-form-actions">
        <PrimeButton
          type="button"
          label="Test Connection"
          icon="pi pi-bolt"
          severity="secondary"
          outlined
          :loading="testing"
          :disabled="!valid"
          @click="emit('test', payload())"
        />
        <div>
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            text
            @click="emit('update:visible', false)"
          />
          <PrimeButton
            type="submit"
            label="Save Integration"
            icon="pi pi-save"
            severity="success"
            :loading="saving"
            :disabled="!valid"
          />
        </div>
      </div>
    </form>
  </Dialog>
</template>

<style scoped>
.integration-form { display:grid;gap:18px }
.integration-form-grid { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px }
.integration-span-two { grid-column:1/-1 }
.field { display:grid;gap:7px }
.field>span { font-weight:700 }
.field small { color:var(--muted) }
.integration-color-input { width:100%;min-height:42px;padding:4px }
.integration-capabilities { display:grid;gap:10px;padding:14px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2) }
.integration-capabilities label { display:flex;align-items:center;gap:9px }
.integration-form-actions { display:flex;align-items:center;justify-content:space-between;gap:12px }
.integration-form-actions>div { display:flex;gap:8px }
@media(max-width:640px) {
  .integration-form-grid { grid-template-columns:1fr }
  .integration-span-two { grid-column:auto }
  .integration-form-actions { align-items:stretch;flex-direction:column }
  .integration-form-actions>div { justify-content:flex-end }
}
</style>
