<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import { useRouter } from 'vue-router';
import Checkbox from 'primevue/checkbox';
import Message from 'primevue/message';
import Tag from 'primevue/tag';
import ToggleSwitch from 'primevue/toggleswitch';
import { apiFetch } from '../api/client';
import { useAuthStore } from '../auth/store';
import Button from '../components/Button.vue';
import Card from '../components/Card.vue';
import ErrorState from '../components/ErrorState.vue';
import Loading from '../components/Loading.vue';
import { useOperationToast } from '../composables/useOperationToast';

type ConnectionStatus = 'disabled' | 'stopped' | 'connecting' | 'connected' | 'disconnected' | 'error';
type WorkerHealth = 'running' | 'stale' | 'not_seen';
type RealtimeIngestionStatus = {
  enabled: boolean;
  connection_status: ConnectionStatus;
  worker_health?: WorkerHealth;
  selected_channel_count?: number;
  activation_at?: string;
  connected_at?: string;
  disconnected_at?: string;
  last_event_at?: string;
  last_reconciled_at?: string;
  last_error_at?: string;
  last_error?: string;
  reconnect_count: number;
  updated_at?: string;
};

const toast = useOperationToast();
const auth = useAuthStore();
const router = useRouter();
const canManageIngestion = computed(() => auth.canManage('broadcasts.settings.manage'));
const loading = ref(true), saving = ref(false), testingServer = ref(false), testingPublic = ref(false), error = ref('');
const serverResult = ref<any>(null), publicResult = ref<any>(null);
const ingestion = ref<RealtimeIngestionStatus | null>(null);
const ingestionLoading = ref(true), ingestionSaving = ref(false), ingestionError = ref('');
const form = reactive({ server_url: '', public_url: '', api_token: '', is_active: true, token_configured: false, default_settings: { default_channel: 'announcement', sync_interval_minutes: 5, sync_lookback_minutes: 30, request_timeout_seconds: 10, retry_count: 2, auto_assign_agents: true, create_default_channels: true } });
let statusTimer: ReturnType<typeof setInterval> | undefined;
let transitionTimer: ReturnType<typeof setInterval> | undefined;
let ingestionRequest: Promise<void> | undefined;

const statusDescription = computed(() => {
  switch (ingestion.value?.connection_status) {
    case 'disabled': return 'Realtime ingestion is disabled by an administrator.';
    case 'stopped': return 'Ingestion is enabled, but the worker is not currently consuming messages.';
    case 'connecting': return 'Connecting to Mattermost and authenticating the WebSocket session.';
    case 'connected': return 'Connected to Mattermost and listening for messages from selected channels.';
    case 'disconnected': return 'The WebSocket connection is closed. The worker will retry automatically while ingestion remains enabled.';
    case 'error': return 'The worker could not connect or load its configuration. Review the error details below.';
    default: return 'Operational status has not been reported yet.';
  }
});
const workerDescription = computed(() => {
  switch (ingestion.value?.worker_health) {
    case 'running': return 'The ingester is reporting normally.';
    case 'stale': return 'The ingester heartbeat is stale. The process may be blocked or stopped.';
    case 'not_seen': return 'The ingester has not reported a heartbeat yet.';
    default: return 'Worker health is not available.';
  }
});
const errorGuidance = computed(() => {
  const message = ingestion.value?.last_error?.toLowerCase() ?? '';
  if (message.includes('auth') || message.includes('credential') || message.includes('token')) return 'Verify the Mattermost API token and use Test Mattermost connection.';
  if (message.includes('config')) return 'Save an active Mattermost connection before enabling ingestion.';
  if (message.includes('channel')) return 'Select at least one channel under Channels → Notifier ingestion.';
  if (message.includes('dial') || message.includes('network') || message.includes('tls') || message.includes('connect')) return 'Check the Mattermost Server URL, TLS configuration, and network access.';
  return 'Review the Mattermost connection and selected channels, then refresh the status.';
});

function payload() { const value: any = { server_url: form.server_url, public_url: form.public_url, is_active: form.is_active, default_settings: form.default_settings }; if (form.api_token.trim()) value.api_token = form.api_token; return value; }
function formatDate(value?: string, empty = 'Not yet') { return value ? new Date(value).toLocaleString() : empty; }
function statusLabel(value?: string) { return value ? value.replace(/_/g, ' ') : 'unknown'; }
function statusSeverity(value?: string): 'success' | 'info' | 'warn' | 'danger' | 'secondary' { if (value === 'connected' || value === 'running') return 'success'; if (value === 'connecting') return 'info'; if (value === 'stopped' || value === 'stale') return 'warn'; if (value === 'disconnected' || value === 'error') return 'danger'; return 'secondary'; }

async function load() {
  loading.value = true;
  try {
    const response = await apiFetch<any>('/api/v1/settings');
    const data = response.data;
    form.server_url = data.server_url || ''; form.public_url = data.public_url || ''; form.is_active = !!data.is_active; form.token_configured = !!data.token_configured; form.api_token = '';
    Object.assign(form.default_settings, data.default_settings || {});
    error.value = '';
  } catch (cause) { error.value = cause instanceof Error ? cause.message : 'Settings unavailable'; }
  finally { loading.value = false; }
}
async function loadIngestion(silent = false) {
  if (ingestionRequest) return ingestionRequest;
  ingestionRequest = (async () => {
    if (!silent) ingestionLoading.value = true;
    try {
      const response = await apiFetch<{ data: RealtimeIngestionStatus }>('/api/v1/settings/realtime-ingestion');
      ingestion.value = response.data;
      ingestionError.value = '';
    } catch (cause) { ingestionError.value = cause instanceof Error ? cause.message : 'Realtime ingestion status is unavailable.'; }
    finally { ingestionLoading.value = false; ingestionRequest = undefined; }
  })();
  return ingestionRequest;
}
async function save() { saving.value = true; try { await apiFetch('/api/v1/settings', { method: 'PATCH', body: JSON.stringify(payload()) }); form.api_token = ''; form.token_configured = true; toast.success('Settings saved successfully.'); error.value = ''; } catch (cause) { const message = cause instanceof Error ? cause.message : 'Could not save settings'; error.value = message; toast.error(message); } finally { saving.value = false; } }
async function testServer() { testingServer.value = true; try { serverResult.value = await apiFetch('/api/v1/settings/test-server', { method: 'POST', body: JSON.stringify(payload()) }); toast.success('Mattermost connection test completed.'); } catch (cause) { toast.error(cause instanceof Error ? cause.message : 'Mattermost connection test failed.'); } finally { testingServer.value = false; } }
async function testPublic() { testingPublic.value = true; try { publicResult.value = await apiFetch('/api/v1/settings/test-public-url', { method: 'POST', body: JSON.stringify(payload()) }); } catch (cause) { toast.error(cause instanceof Error ? cause.message : 'Public URL test failed.'); } finally { testingPublic.value = false; } }
async function setRealtimeIngestion(enabled: boolean) {
  if (!canManageIngestion.value || ingestionSaving.value) return;
  ingestionSaving.value = true;
  try {
    const response = await apiFetch<{ data: RealtimeIngestionStatus }>('/api/v1/settings/realtime-ingestion', { method: 'PATCH', body: JSON.stringify({ enabled }) });
    ingestion.value = response.data;
    ingestionError.value = '';
    toast.success(enabled ? 'Realtime ingestion enabled.' : 'Realtime ingestion disabled.');
    startTransitionPolling();
  } catch (cause) { toast.error(cause instanceof Error ? cause.message : 'Unable to update realtime ingestion.'); }
  finally { ingestionSaving.value = false; }
}
function startTransitionPolling() {
  if (transitionTimer) clearInterval(transitionTimer);
  let attempts = 0;
  transitionTimer = setInterval(() => {
    attempts += 1;
    void loadIngestion(true);
    if (attempts >= 10 || ingestion.value?.connection_status === 'connected' || ingestion.value?.connection_status === 'error' || ingestion.value?.connection_status === 'disabled') {
      if (transitionTimer) clearInterval(transitionTimer);
      transitionTimer = undefined;
    }
  }, 2000);
}

onMounted(() => {
  void Promise.all([load(), loadIngestion()]);
  statusTimer = setInterval(() => void loadIngestion(true), 15_000);
});
onBeforeUnmount(() => { if (statusTimer) clearInterval(statusTimer); if (transitionTimer) clearInterval(transitionTimer); });
</script>

<template>
  <section>
    <div class="page-heading"><p class="eyebrow">Management</p><h1>Settings</h1></div>
    <Loading v-if="loading" />
    <ErrorState v-else-if="error && !form.server_url" :message="error" @retry="load" />
    <form v-else class="settings-grid typed-settings" @submit.prevent="save">
      <Card class="settings-section">
        <h2>Mattermost connection</h2>
        <label class="field"><span>Server URL</span><input v-model="form.server_url" type="url" required /></label>
        <label class="field"><span>Public URL</span><input v-model="form.public_url" type="url" /></label>
        <label class="field"><span>API token</span><input v-model="form.api_token" type="password" :placeholder="form.token_configured ? 'Token configured; leave blank to keep it' : 'Enter token'" /></label>
        <label class="switch-row"><Checkbox v-model="form.is_active" binary input-id="settings-active" /> Active configuration</label>
        <div class="diagnostic-actions"><Button type="button" variant="secondary" :loading="testingServer" @click="testServer">Test Server URL</Button><Button type="button" variant="secondary" :loading="testingPublic" @click="testPublic">Test Public URL</Button></div>
        <div v-if="serverResult" class="diagnostic-result"><strong>Server:</strong> {{ serverResult.status }} · {{ serverResult.latency_ms ?? '—' }}ms<span v-if="serverResult.user"> · {{ serverResult.user.username }}</span></div>
        <div v-if="publicResult" class="diagnostic-result"><strong>Public URL:</strong> {{ publicResult.status }} · {{ publicResult.latency_ms ?? '—' }}ms</div>
      </Card>
      <Card class="settings-section">
        <h2>Connection reliability</h2><p class="muted">Configure how long Mattermost requests may run and how many times failed requests are retried.</p>
        <label class="field"><span>Request timeout (seconds)</span><input v-model.number="form.default_settings.request_timeout_seconds" type="number" min="1" max="120" /></label>
        <label class="field"><span>Retry count</span><input v-model.number="form.default_settings.retry_count" type="number" min="0" max="10" /></label>
      </Card>
      <Card class="settings-section settings-ingestion-card">
        <header class="settings-toggle-header"><div><h2>Realtime notifier ingestion</h2><p class="muted">Globally controls whether messages from selected Mattermost channels are consumed for every user.</p></div><ToggleSwitch :model-value="ingestion?.enabled ?? false" :disabled="!canManageIngestion || ingestionLoading || ingestionSaving" aria-label="Realtime notifier ingestion" @update:model-value="value => setRealtimeIngestion(Boolean(value))" /></header>
        <Loading v-if="ingestionLoading && !ingestion" />
        <ErrorState v-else-if="ingestionError && !ingestion" :message="ingestionError" @retry="loadIngestion" />
        <template v-else-if="ingestion">
          <div class="settings-status-summary"><div><span class="settings-status-label">Connection status</span><p>{{ statusDescription }}</p></div><Tag :value="statusLabel(ingestion.connection_status)" :severity="statusSeverity(ingestion.connection_status)" /></div>
          <div class="settings-status-summary"><div><span class="settings-status-label">Worker health</span><p>{{ workerDescription }}</p></div><Tag :value="statusLabel(ingestion.worker_health)" :severity="statusSeverity(ingestion.worker_health)" /></div>
          <Message v-if="!canManageIngestion" severity="info" :closable="false">You have read-only access. Ask a settings manager to change this global control.</Message>
          <Message v-if="ingestionError" severity="error" :closable="false">{{ ingestionError }}</Message>
          <div class="settings-diagnostics-grid">
            <div><span>Selected channels</span><strong>{{ ingestion.selected_channel_count ?? 'Unknown' }}</strong></div>
            <div><span>Enabled since</span><strong>{{ formatDate(ingestion.activation_at, 'Not enabled') }}</strong></div>
            <div><span>Connected at</span><strong>{{ formatDate(ingestion.connected_at) }}</strong></div>
            <div><span>Disconnected at</span><strong>{{ formatDate(ingestion.disconnected_at) }}</strong></div>
            <div><span>Last worker heartbeat</span><strong>{{ formatDate(ingestion.last_reconciled_at, 'Not seen') }}</strong></div>
            <div><span>Last event received</span><strong>{{ formatDate(ingestion.last_event_at) }}</strong></div>
            <div><span>Reconnect attempts</span><strong>{{ ingestion.reconnect_count ?? 0 }}</strong></div>
            <div><span>Status updated</span><strong>{{ formatDate(ingestion.updated_at) }}</strong></div>
          </div>
          <section v-if="ingestion.last_error" class="settings-error-detail" aria-label="Connection error details"><div><strong>Connection error</strong><span>{{ formatDate(ingestion.last_error_at) }}</span></div><pre>{{ ingestion.last_error }}</pre><p>{{ errorGuidance }}</p></section>
          <div class="settings-diagnostic-actions"><Button type="button" variant="secondary" :loading="ingestionLoading" @click="loadIngestion">Refresh status</Button><Button type="button" variant="secondary" :loading="testingServer" @click="testServer">Test Mattermost connection</Button><Button type="button" variant="secondary" @click="router.push('/channels/ingestion')">Manage selected channels</Button></div>
        </template>
      </Card>
      <div class="settings-footer"><p v-if="error" class="form-error">{{ error }}</p><Button type="submit" :loading="saving">Save changes</Button></div>
    </form>
  </section>
</template>
