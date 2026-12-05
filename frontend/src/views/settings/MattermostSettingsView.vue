<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import Checkbox from "primevue/checkbox";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import { apiFetch } from "../../api/client";
import Card from "../../components/Card.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import SettingsLayout from "../../components/settings/SettingsLayout.vue";
import SurveyIntegrationSettings from "../../components/settings/SurveyIntegrationSettings.vue";
import { useOperationToast } from "../../composables/useOperationToast";

const toast = useOperationToast();
const loading = ref(true);
const saving = ref<"connection" | "reliability" | "">("");
const testingServer = ref(false);
const testingPublic = ref(false);
const error = ref("");
const serverResult = ref<any>(null);
const publicResult = ref<any>(null);
const form = reactive({
  server_url: "",
  public_url: "",
  api_token: "",
  is_active: true,
  token_configured: false,
  default_settings: {
    default_channel: "announcement",
    sync_interval_minutes: 5,
    sync_lookback_minutes: 30,
    request_timeout_seconds: 10,
    retry_count: 2,
    auto_assign_agents: true,
    create_default_channels: true,
  },
});
function payload() {
  const value: any = {
    server_url: form.server_url,
    public_url: form.public_url,
    is_active: form.is_active,
    default_settings: form.default_settings,
  };
  if (form.api_token.trim()) value.api_token = form.api_token;
  return value;
}
async function load() {
  loading.value = true;
  try {
    const response = await apiFetch<any>("/api/v1/settings");
    const data = response.data;
    form.server_url = data.server_url || "";
    form.public_url = data.public_url || "";
    form.is_active = Boolean(data.is_active);
    form.token_configured = Boolean(data.token_configured);
    form.api_token = "";
    Object.assign(form.default_settings, data.default_settings || {});
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Settings unavailable";
  } finally {
    loading.value = false;
  }
}
async function save(section: "connection" | "reliability") {
  saving.value = section;
  try {
    await apiFetch("/api/v1/settings", {
      method: "PATCH",
      body: JSON.stringify(payload()),
    });
    if (section === "connection") {
      form.api_token = "";
      form.token_configured = true;
    }
    toast.success(
      section === "connection"
        ? "Mattermost connection saved."
        : "Connection reliability saved.",
    );
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Could not save settings";
    toast.error(error.value);
  } finally {
    saving.value = "";
  }
}
async function testServer() {
  testingServer.value = true;
  try {
    serverResult.value = await apiFetch("/api/v1/settings/test-server", {
      method: "POST",
      body: JSON.stringify(payload()),
    });
    toast.success("Mattermost connection test completed.");
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Connection test failed.",
    );
  } finally {
    testingServer.value = false;
  }
}
async function testPublic() {
  testingPublic.value = true;
  try {
    publicResult.value = await apiFetch("/api/v1/settings/test-public-url", {
      method: "POST",
      body: JSON.stringify(payload()),
    });
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Public URL test failed.",
    );
  } finally {
    testingPublic.value = false;
  }
}
onMounted(load);
</script>

<template>
  <SettingsLayout>
    <div class="page-heading">
      <p class="eyebrow">Settings</p>
      <h1>Mattermost</h1>
      <p class="muted">
        Manage the Mattermost connection, public callback URL, token, and
        reliability settings.
      </p>
    </div>
    <Loading v-if="loading" />
    <ErrorState
      v-else-if="error && !form.server_url"
      :message="error"
      @retry="load"
    />
    <div v-else class="settings-grid typed-settings">
      <Card class="survey-settings-card settings-section">
        <header class="survey-settings-card-heading">
          <span><i class="pi pi-server" /></span>
          <div>
            <h2>Mattermost connection</h2>
            <p>Configure the server, browser-facing URL, and API token.</p>
          </div>
          <Tag
            :value="form.is_active ? 'Active' : 'Inactive'"
            :severity="form.is_active ? 'success' : 'secondary'"
          />
        </header>
        <label class="field survey-settings-edit-field">
          <span>Server URL</span>
          <InputText v-model="form.server_url" type="url" fluid required />
        </label>
        <label class="field survey-settings-edit-field">
          <span>Public URL</span>
          <InputText v-model="form.public_url" type="url" fluid />
        </label>
        <label class="field survey-settings-edit-field">
          <span>API token</span>
          <InputText
            v-model="form.api_token"
            type="password"
            fluid
            :placeholder="
              form.token_configured
                ? 'Token configured; leave blank to keep it'
                : 'Enter token'
            "
          />
        </label>
        <label class="switch-row">
          <Checkbox
            v-model="form.is_active"
            binary
            input-id="settings-active"
          />
          Active configuration
        </label>
        <div v-if="serverResult || publicResult" class="settings-diagnostic-results">
          <Message v-if="serverResult" severity="info" :closable="false">
            Server: {{ serverResult.status }} ·
            {{ serverResult.latency_ms ?? "—" }}ms<span v-if="serverResult.user">
              · {{ serverResult.user.username }}</span
            >
          </Message>
          <Message v-if="publicResult" severity="info" :closable="false">
            Public URL: {{ publicResult.status }} ·
            {{ publicResult.latency_ms ?? "—" }}ms
          </Message>
        </div>
        <div class="survey-settings-card-actions">
          <div class="survey-settings-secondary-actions">
            <PrimeButton
              label="Test Server URL"
              icon="pi pi-check-circle"
              severity="secondary"
              outlined
              :loading="testingServer"
              @click="testServer"
            />
            <PrimeButton
              label="Test Public URL"
              icon="pi pi-globe"
              severity="secondary"
              outlined
              :loading="testingPublic"
              @click="testPublic"
            />
          </div>
          <PrimeButton
            label="Save Connection"
            icon="pi pi-save"
            severity="success"
            :loading="saving === 'connection'"
            @click="save('connection')"
          />
        </div>
      </Card>

      <Card class="survey-settings-card settings-section">
        <header class="survey-settings-card-heading">
          <span><i class="pi pi-shield" /></span>
          <div>
            <h2>Connection reliability</h2>
            <p>Configure request timeouts and retry behavior.</p>
          </div>
          <Tag value="Configured" severity="info" />
        </header>
        <label class="field survey-settings-edit-field">
          <span>Request timeout (seconds)</span>
          <InputNumber
            v-model="form.default_settings.request_timeout_seconds"
            fluid
            :min="1"
            :max="120"
            :use-grouping="false"
          />
        </label>
        <label class="field survey-settings-edit-field">
          <span>Retry count</span>
          <InputNumber
            v-model="form.default_settings.retry_count"
            fluid
            :min="0"
            :max="10"
            :use-grouping="false"
          />
        </label>
        <div class="survey-settings-card-actions">
          <PrimeButton
            label="Save Reliability"
            icon="pi pi-save"
            severity="success"
            :loading="saving === 'reliability'"
            @click="save('reliability')"
          />
        </div>
      </Card>
      <p v-if="error" class="form-error settings-grid-message">{{ error }}</p>
    </div>
    <SurveyIntegrationSettings />
  </SettingsLayout>
</template>
