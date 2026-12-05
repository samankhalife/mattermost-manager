<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import Card from "primevue/card";
import Dialog from "primevue/dialog";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import { useOperationToast } from "../../../composables/useOperationToast";
import Select from "primevue/select";
import Tag from "primevue/tag";
import ToggleSwitch from "primevue/toggleswitch";
import Loading from "../../../components/Loading.vue";
import ErrorState from "../../../components/ErrorState.vue";
import { useAuthStore } from "../../../auth/store";
import { incidentsApi } from "../../../incidents/api";
import type {
  ExternalIncident,
  IncidentSource,
} from "../../../incidents/types";

const router = useRouter();
const auth = useAuthStore();
const operationToast = useOperationToast();
const rows = ref<ExternalIncident[]>([]);
const sources = ref<IncidentSource[]>([]);
const loading = ref(true);
const syncing = ref(false);
const saving = ref(false);
const sourceDialogOpen = ref(false);
const error = ref("");
const sourceError = ref("");
const canManageSources = computed(() =>
  auth.canManage("broadcasts.settings.manage"),
);
const sourceForm = reactive({
  name: "ArvanCloud Status",
  base_url: "https://www.arvancloudstatus.ir",
  source_type: "cachet_html",
  enabled: true,
  sync_interval_seconds: 300,
  request_timeout_seconds: 10,
  include_resolved: true,
});

function severity(status: string) {
  return status === "resolved"
    ? "success"
    : status === "monitoring"
      ? "info"
      : status === "identified"
        ? "warn"
        : "danger";
}
function sourceLabel(id: number) {
  return (
    sources.value.find((item) => item.id === id)?.name || "External source"
  );
}
function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : "—";
}
function openSources() {
  const source = sources.value[0];
  if (source) Object.assign(sourceForm, source);
  sourceError.value = "";
  sourceDialogOpen.value = true;
}
async function load() {
  loading.value = true;
  try {
    const [incidentResponse, sourceResponse] = await Promise.all([
      incidentsApi.list(),
      incidentsApi.sources(),
    ]);
    rows.value = incidentResponse.data ?? [];
    sources.value = sourceResponse.data ?? [];
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Incidents unavailable";
  } finally {
    loading.value = false;
  }
}
async function sync() {
  if (!sources.value.length) return;
  syncing.value = true;
  try {
    const result = await incidentsApi.syncSource(sources.value[0].id);
    operationToast.success(
      `${result.incidents_updated} incidents and ${result.updates_created} updates processed.`,
      "Incident sync complete",
    );
    await load();
  } catch (cause) {
    const detail = cause instanceof Error ? cause.message : "Incident sync failed";
    operationToast.error(detail, "Incident sync failed");
  } finally {
    syncing.value = false;
  }
}
async function saveSource() {
  if (!canManageSources.value || saving.value) return;
  saving.value = true;
  sourceError.value = "";
  try {
    if (sources.value[0])
      await incidentsApi.updateSource(sources.value[0].id, sourceForm);
    else await incidentsApi.createSource(sourceForm);
    operationToast.success("Incident source saved successfully.", "Source saved");
    sourceDialogOpen.value = false;
    await load();
  } catch (cause) {
    sourceError.value =
      cause instanceof Error ? cause.message : "Unable to save source";
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <section class="broadcast-page">
    <div class="page-heading page-heading--actions">
      <div>
        <p class="eyebrow">Broadcasts / Incidents</p>
        <h1>External incidents</h1>
        <p class="muted">
          Review synced incidents and their updates before connecting them to
          Mattermost broadcasts.
        </p>
      </div>
      <div class="entity-page-actions">
        <PrimeButton
          label="Sync now"
          icon="pi pi-refresh"
          outlined
          :loading="syncing"
          :disabled="!sources.length"
          @click="sync"
        />
        <PrimeButton
          v-if="canManageSources"
          label="Sources"
          icon="pi pi-cog"
          severity="secondary"
          outlined
          @click="openSources"
        />
      </div>
    </div>
    <Loading v-if="loading" />
    <ErrorState v-else-if="error" :message="error" @retry="load" />
    <Card v-else class="customers-card incident-list-card">
      <template #content>
        <div v-if="!rows.length" class="incident-empty-preview muted">
          No incidents have been synced yet.
        </div>
        <div v-else class="incident-list-grid">
          <button
            v-for="incident in rows"
            :key="incident.id"
            class="incident-list-item"
            @click="router.push(`/broadcasts/incident/${incident.id}`)"
          >
            <div>
              <strong>{{ incident.title }}</strong>
              <small>
                {{ sourceLabel(incident.source_id) }} ·
                {{ formatDate(incident.source_updated_at || incident.last_seen_at) }}
              </small>
            </div>
            <div>
              <Tag
                :value="incident.status"
                :severity="severity(incident.status)"
              />
              <span>{{ incident.updates_count }} updates</span>
            </div>
          </button>
        </div>
      </template>
    </Card>

    <Dialog
      v-model:visible="sourceDialogOpen"
      modal
      header="Source configuration"
      :style="{ width: 'min(760px, 94vw)' }"
    >
      <div class="incident-broadcast-form">
        <Message v-if="sourceError" severity="error" :closable="false">{{
          sourceError
        }}</Message>
        <label class="field"
          ><span>Name</span><InputText v-model="sourceForm.name" fluid
        /></label>
        <label class="field"
          ><span>Base URL</span
          ><InputText v-model="sourceForm.base_url" type="url" fluid
        /></label>
        <label class="field">
          <span>Adapter</span>
          <Select
            v-model="sourceForm.source_type"
            :options="[
              { label: 'Auto detect', value: 'auto' },
              { label: 'Cachet HTML', value: 'cachet_html' },
            ]"
            option-label="label"
            option-value="value"
            fluid
          />
        </label>
        <div class="incident-broadcast-grid">
          <label class="field"
            ><span>Sync interval seconds</span
            ><InputNumber
              v-model="sourceForm.sync_interval_seconds"
              :min="60"
              fluid
          /></label>
          <label class="field"
            ><span>Request timeout seconds</span
            ><InputNumber
              v-model="sourceForm.request_timeout_seconds"
              :min="1"
              fluid
          /></label>
        </div>
        <label class="survey-settings-toggle"
          ><span>Include resolved incidents</span
          ><ToggleSwitch v-model="sourceForm.include_resolved"
        /></label>
        <label class="survey-settings-toggle"
          ><span>Enabled</span><ToggleSwitch v-model="sourceForm.enabled"
        /></label>
      </div>
      <template #footer>
        <PrimeButton
          label="Cancel"
          severity="secondary"
          text
          :disabled="saving"
          @click="sourceDialogOpen = false"
        />
        <PrimeButton
          label="Save source"
          icon="pi pi-save"
          :loading="saving"
          @click="saveSource"
        />
      </template>
    </Dialog>
  </section>
</template>
