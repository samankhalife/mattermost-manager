<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import Message from "primevue/message";
import Tag from "primevue/tag";
import ToggleSwitch from "primevue/toggleswitch";
import { apiFetch } from "../../api/client";
import { useAuthStore } from "../../auth/store";
import Button from "../../components/Button.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import SettingsLayout from "../../components/settings/SettingsLayout.vue";
import { useOperationToast } from "../../composables/useOperationToast";

type Status = {
  enabled: boolean;
  connection_status: string;
  worker_health?: string;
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

const auth = useAuthStore();
const router = useRouter();
const toast = useOperationToast();
const canManage = computed(
  () =>
    auth.canManage("settings.realtime-ingestion.manage") ||
    auth.canManage("broadcasts.settings.manage"),
);
const value = ref<Status | null>(null);
const loading = ref(true);
const saving = ref(false);
const error = ref("");
let timer: ReturnType<typeof setInterval> | undefined;

function date(input?: string, fallback = "Not yet") {
  if (!input) return fallback;
  const parsed = new Date(input);
  return Number.isNaN(parsed.getTime()) || parsed.getFullYear() <= 1970
    ? fallback
    : parsed.toLocaleString();
}
function severity(
  input?: string,
): "success" | "info" | "warn" | "danger" | "secondary" {
  if (input === "connected" || input === "running") return "success";
  if (input === "connecting") return "info";
  if (input === "stopped" || input === "stale") return "warn";
  if (input === "error" || input === "disconnected") return "danger";
  return "secondary";
}
function label(input?: string) {
  return (input || "unknown").replaceAll("_", " ");
}
async function load(silent = false) {
  if (!silent) loading.value = true;
  try {
    value.value = (
      await apiFetch<{ data: Status }>("/api/v1/settings/realtime-ingestion")
    ).data;
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Realtime ingestion unavailable";
  } finally {
    loading.value = false;
  }
}
async function setEnabled(enabled: boolean) {
  if (!canManage.value) return;
  saving.value = true;
  try {
    value.value = (
      await apiFetch<{ data: Status }>("/api/v1/settings/realtime-ingestion", {
        method: "PATCH",
        body: JSON.stringify({ enabled }),
      })
    ).data;
    toast.success(
      enabled ? "Realtime ingestion enabled." : "Realtime ingestion disabled.",
    );
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to update ingestion",
    );
  } finally {
    saving.value = false;
  }
}
onMounted(() => {
  void load();
  timer = setInterval(() => void load(true), 15000);
});
onBeforeUnmount(() => {
  if (timer) clearInterval(timer);
});
</script>

<template>
  <SettingsLayout>
    <div class="page-heading">
      <p class="eyebrow">Settings</p>
      <h1>Realtime Ingestion</h1>
      <p class="muted">
        Control notifier ingestion and inspect the Mattermost WebSocket worker.
      </p>
    </div>
    <Loading v-if="loading && !value" />
    <ErrorState v-else-if="error && !value" :message="error" @retry="load()" />
    <div v-else-if="value" class="realtime-settings-layout">
      <Message v-if="error" severity="error" :closable="false">{{
        error
      }}</Message>
      <Message v-if="!canManage" severity="info" :closable="false"
        >You have read-only access to realtime ingestion settings.</Message
      >
      <section class="realtime-control-card">
        <div class="realtime-control-copy">
          <span class="realtime-control-icon"><i class="pi pi-bolt" /></span>
          <div>
            <span class="eyebrow">Ingestion control</span>
            <h2>Realtime notifier ingestion</h2>
            <p>
              Globally controls event ingestion for the selected Mattermost
              channels.
            </p>
          </div>
        </div>
        <div class="realtime-control-toggle">
          <span>{{ value.enabled ? "Enabled" : "Disabled" }}</span
          ><ToggleSwitch
            :model-value="value.enabled"
            :disabled="!canManage || loading || saving"
            @update:model-value="setEnabled(Boolean($event))"
          />
        </div>
      </section>
      <div class="realtime-status-grid">
        <div class="realtime-status-card">
          <span class="realtime-status-icon"><i class="pi pi-link" /></span>
          <div>
            <small>Connection</small
            ><strong>{{ label(value.connection_status) }}</strong
            ><Tag
              :value="label(value.connection_status)"
              :severity="severity(value.connection_status)"
            />
          </div>
        </div>
        <div class="realtime-status-card">
          <span class="realtime-status-icon"><i class="pi pi-cog" /></span>
          <div>
            <small>Worker health</small
            ><strong>{{ label(value.worker_health) }}</strong
            ><Tag
              :value="label(value.worker_health)"
              :severity="severity(value.worker_health)"
            />
          </div>
        </div>
        <div class="realtime-status-card">
          <span class="realtime-status-icon"><i class="pi pi-hashtag" /></span>
          <div>
            <small>Selected channels</small
            ><strong>{{ value.selected_channel_count ?? "—" }}</strong
            ><span class="realtime-status-hint"
              >Channels currently monitored</span
            >
          </div>
        </div>
        <div class="realtime-status-card">
          <span class="realtime-status-icon"><i class="pi pi-refresh" /></span>
          <div>
            <small>Reconnect attempts</small
            ><strong>{{ value.reconnect_count || 0 }}</strong
            ><span class="realtime-status-hint"
              >Since the current worker session</span
            >
          </div>
        </div>
      </div>
      <div class="realtime-details-grid">
        <section class="realtime-detail-card">
          <header>
            <div>
              <h2>Connection timeline</h2>
              <p>Recent lifecycle events from the ingestion worker.</p>
            </div>
            <i class="pi pi-clock" />
          </header>
          <dl>
            <div>
              <dt>Enabled since</dt>
              <dd>{{ date(value.activation_at, "Not enabled") }}</dd>
            </div>
            <div>
              <dt>Connected at</dt>
              <dd>{{ date(value.connected_at) }}</dd>
            </div>
            <div>
              <dt>Disconnected at</dt>
              <dd>{{ date(value.disconnected_at) }}</dd>
            </div>
            <div>
              <dt>Last heartbeat</dt>
              <dd>{{ date(value.last_reconciled_at, "Not seen") }}</dd>
            </div>
          </dl>
        </section>
        <section class="realtime-detail-card">
          <header>
            <div>
              <h2>Recent activity</h2>
              <p>Latest event and status timestamps.</p>
            </div>
            <i class="pi pi-chart-line" />
          </header>
          <dl>
            <div>
              <dt>Last event</dt>
              <dd>{{ date(value.last_event_at) }}</dd>
            </div>
            <div>
              <dt>Last error</dt>
              <dd>{{ date(value.last_error_at) }}</dd>
            </div>
            <div>
              <dt>Last updated</dt>
              <dd>{{ date(value.updated_at) }}</dd>
            </div>
            <div>
              <dt>Current state</dt>
              <dd>
                <Tag
                  :value="value.enabled ? 'Enabled' : 'Disabled'"
                  :severity="value.enabled ? 'success' : 'secondary'"
                />
              </dd>
            </div>
          </dl>
        </section>
      </div>
      <section v-if="value.last_error" class="realtime-error-card">
        <div>
          <i class="pi pi-exclamation-triangle" />
          <div>
            <h2>Latest connection error</h2>
            <p>
              The worker reported an error while maintaining the Mattermost
              connection.
            </p>
          </div>
        </div>
        <pre>{{ value.last_error }}</pre>
      </section>
      <div class="realtime-actions">
        <div>
          <strong>Manage ingestion scope</strong
          ><span
            >Choose which Mattermost channels are monitored by the
            notifier.</span
          >
        </div>
        <div>
          <Button variant="secondary" :loading="loading" @click="load()"
            >Refresh status</Button
          ><Button variant="secondary" @click="router.push('/channels/ingestion')"
            >Manage selected channels</Button
          >
        </div>
      </div>
    </div>
  </SettingsLayout>
</template>
