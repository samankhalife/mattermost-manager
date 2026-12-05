<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import PrimeButton from "primevue/button";
import Checkbox from "primevue/checkbox";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import Tag from "primevue/tag";
import Textarea from "primevue/textarea";
import { apiFetch, HttpError } from "../../api/client";
import { useAuthStore } from "../../auth/store";
import Card from "../../components/Card.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import SettingsLayout from "../../components/settings/SettingsLayout.vue";
import {
  formatHealthTime,
  healthReasons,
  workloadFields,
  type HealthComponent,
  type HealthReason,
  type HealthWorkload,
} from "../../systemHealth/diagnostics";
import {
  RecoveryRequestEpoch,
  availableActions,
  componentSource,
  globalRecoveryDefaults,
  normalizeRecoveryActivities,
  normalizeWorkloadItems,
  recoverySourceLabel,
  recoverySourceOptions,
  recoveryTabs,
  safePayloadFields,
  validateRecoveryAction,
  type BulkActionResult,
  type RecoveryAction,
  type RecoveryActivity,
  type WorkloadDetail,
  type WorkloadDetailResponse,
  type WorkloadItem,
  type WorkloadSource,
} from "../../systemHealth/recovery";
type Component = HealthComponent & {
  status: string;
  active_instances?: number;
  last_heartbeat_at?: string;
  heartbeat_age_seconds?: number;
  last_success_at?: string;
  last_error_at?: string;
  last_error?: string;
  latency_ms?: number;
  connection_status?: string;
  last_event_at?: string;
  reconnect_count?: number;
  selected_channels?: number;
  workload?: HealthWorkload;
};
type Snapshot = {
  status: string;
  checked_at: string;
  components: Record<string, Component>;
};
const auth = useAuthStore();
const data = ref<Snapshot>(), loading = ref(true), error = ref("");
const recoveryOpen = ref(false), recoverySource = ref<WorkloadSource>("worker_job"), recoveryStatus = ref("failed"), recoveryType = ref(""), recoveryPage = ref(1), recoveryPerPage = ref(25), recoveryTotal = ref(0), recoveryLoading = ref(false), recoveryError = ref("");
const recoveryItems = ref<WorkloadItem[]>([]), recoveryActivities = ref<RecoveryActivity[]>([]), recoverySelected = ref(new Set<number>()), recoveryDetail = ref<WorkloadDetail | null>(null), recoveryDetailLoading = ref(false);
const actionOpen = ref(false), actionKind = ref<RecoveryAction>("retry"), actionReason = ref(""), confirmSideEffect = ref(false), actionSaving = ref(false), actionError = ref(""), actionResults = ref<BulkActionResult[]>([]);
const recoveryEpoch = new RecoveryRequestEpoch();
const canViewRecovery = computed(() => auth.canView("settings.system-health.recovery.view"));
const canManageRecovery = computed(() => auth.canManage("settings.system-health.recovery.manage"));
const selectedItems = computed(() => recoveryItems.value.filter((item) => recoverySelected.value.has(item.id)));
const actionValidation = computed(() => validateRecoveryAction(actionKind.value, actionReason.value, selectedItems.value, confirmSideEffect.value));
function severity(
  v: string,
): "success" | "info" | "warn" | "danger" | "secondary" {
  if (v === "healthy") return "success";
  if (v === "degraded") return "warn";
  if (v === "unhealthy") return "danger";
  if (v === "disabled") return "info";
  return "secondary";
}
function displayName(name: string) {
  return name.replaceAll("_", " ");
}
function componentFields(name: string, component: Component) {
  const fields: Array<{ label: string; value: string; datetime?: string }> = [];
  if (component.active_instances != null)
    fields.push({
      label: "Active instances",
      value: String(component.active_instances),
    });
  if (component.heartbeat_age_seconds != null)
    fields.push({
      label: "Heartbeat age",
      value: `${component.heartbeat_age_seconds}s`,
    });
  if (component.latency_ms != null)
    fields.push({ label: "Latency", value: `${component.latency_ms}ms` });
  if (component.connection_status)
    fields.push({ label: "Connection", value: component.connection_status });
  if (component.last_event_at)
    fields.push({
      label: "Last event",
      value: new Date(component.last_event_at).toLocaleString(),
    });
  if (component.reconnect_count != null)
    fields.push({
      label: "Reconnect attempts",
      value: String(component.reconnect_count),
    });
  if (component.selected_channels != null)
    fields.push({
      label: "Selected channels",
      value: String(component.selected_channels),
    });
  if (component.last_success_at)
    fields.push({
      label: "Last success",
      value: formatHealthTime(component.last_success_at),
      datetime: component.last_success_at,
    });
  if (component.last_error_at)
    fields.push({
      label: "Last error",
      value: formatHealthTime(component.last_error_at),
      datetime: component.last_error_at,
    });
  if (name.toLowerCase().includes("database") && component.latency_ms == null)
    fields.push({ label: "Latency", value: "Not measured" });
  return fields;
}
function reasons(component: Component): HealthReason[] {
  return healthReasons(component);
}
function reasonTitle(component: Component) {
  return component.status === "unhealthy" ? "Why unhealthy" : "Why degraded";
}
async function load() {
  loading.value = true;
  try { data.value = await apiFetch<Snapshot>("/api/v1/system/runtime-health"); error.value = ""; }
  catch (e) { error.value = e instanceof Error ? e.message : "Runtime health unavailable"; }
  finally { loading.value = false; }
}
function resetRecoveryView(source: WorkloadSource, status: string) {
  recoveryEpoch.reset();
  recoverySource.value = source;
  recoveryStatus.value = status;
  recoveryType.value = "";
  recoveryPage.value = 1;
  recoveryTotal.value = 0;
  recoveryItems.value = [];
  recoveryActivities.value = [];
  recoverySelected.value = new Set();
  recoveryDetail.value = null;
  recoveryError.value = "";
}
function openGlobalRecovery() {
  if (!canViewRecovery.value) return;
  const defaults = globalRecoveryDefaults();
  resetRecoveryView(defaults.source, defaults.status);
  recoveryOpen.value = true;
  void loadRecovery();
}
function openRecovery(name: string) {
  const source = componentSource(name);
  if (!source || !canViewRecovery.value) return;
  resetRecoveryView(source, "failed");
  recoveryOpen.value = true;
  void loadRecovery();
}
async function loadRecovery() {
  const requestID = recoveryEpoch.begin(); recoveryLoading.value = true; recoveryError.value = "";
  const query = new URLSearchParams({ source: recoverySource.value, status: recoveryStatus.value, page: String(recoveryPage.value), per_page: String(recoveryPerPage.value) });
  if (recoveryType.value.trim()) query.set("type", recoveryType.value.trim());
  try {
    const response = await apiFetch<{ data: unknown; mode?: string; meta?: { total?: number } }>(`/api/v1/system/workloads?${query}`);
    if (!recoveryEpoch.isCurrent(requestID)) return;
    if (response.mode === "recovered" || recoveryStatus.value === "recovered") {
      recoveryActivities.value = normalizeRecoveryActivities(response.data, recoverySource.value); recoveryItems.value = [];
    } else {
      recoveryItems.value = normalizeWorkloadItems(response.data, recoverySource.value); recoveryActivities.value = [];
    }
    recoveryTotal.value = Number(response.meta?.total || 0); recoverySelected.value = new Set();
  } catch (cause) { if (recoveryEpoch.isCurrent(requestID)) recoveryError.value = cause instanceof Error ? cause.message : "Workload unavailable"; }
  finally { if (recoveryEpoch.isCurrent(requestID)) recoveryLoading.value = false; }
}
async function showDetail(item: WorkloadItem) {
  recoveryDetailLoading.value = true;
  try {
    const response = await apiFetch<{ data: WorkloadDetailResponse }>(`/api/v1/system/workloads/${item.source}/${item.id}`);
    recoveryDetail.value = { ...response.data.item, recovery_history: response.data.history ?? [] };
  } catch (cause) { recoveryError.value = cause instanceof Error ? cause.message : "Workload detail unavailable"; }
  finally { recoveryDetailLoading.value = false; }
}
function toggleRecovery(id: number) { const next = new Set(recoverySelected.value); next.has(id) ? next.delete(id) : next.add(id); recoverySelected.value = next; }
function requestAction(action: RecoveryAction, item?: WorkloadItem) { if (!canManageRecovery.value) return; if (item) recoverySelected.value = new Set([item.id]); actionKind.value = action; actionReason.value = ""; confirmSideEffect.value = false; actionError.value = ""; actionResults.value = []; actionOpen.value = true; }
async function submitAction() {
  if (actionValidation.value || actionSaving.value) return;
  actionSaving.value = true; actionError.value = "";
  try {
    const body = { action: actionKind.value, reason: actionReason.value.trim(), confirm_side_effect: confirmSideEffect.value };
    if (selectedItems.value.length === 1) {
      const item = selectedItems.value[0]; const response = await apiFetch<{ data: BulkActionResult }>(`/api/v1/system/workloads/${item.source}/${item.id}/actions`, { method: "POST", body: JSON.stringify(body) }); actionResults.value = [response.data];
    } else {
      const response = await apiFetch<{ data: { results?: BulkActionResult[] } }>("/api/v1/system/workloads/bulk-actions", { method: "POST", body: JSON.stringify({ source: recoverySource.value, ids: selectedItems.value.map((item) => item.id), ...body }) }); actionResults.value = response.data.results ?? [];
    }
    await Promise.all([loadRecovery(), load()]);
    if (!actionResults.value.some((result) => result.status === "rejected" || result.status === "failed")) actionOpen.value = false;
  } catch (cause) { actionError.value = cause instanceof HttpError && cause.status === 409 ? "This workload changed while you were reviewing it. Refresh and try again." : cause instanceof Error ? cause.message : "Recovery action failed"; }
  finally { actionSaving.value = false; }
}
watch([recoveryStatus, recoverySource], () => {
  if (!recoveryOpen.value) return;
  recoveryEpoch.reset();
  recoveryPage.value = 1;
  recoveryItems.value = [];
  recoveryActivities.value = [];
  recoverySelected.value = new Set();
  recoveryDetail.value = null;
  recoveryError.value = "";
  void loadRecovery();
});
onMounted(load);
</script>
<template>
  <SettingsLayout>
    <div class="page-heading">
      <p class="eyebrow">Settings</p>
      <h1>System Health</h1>
      <p class="muted">
        Read-only backend process, dependency, and durable workload diagnostics.
      </p>
    </div>
    <div class="system-health-refresh-row">
      <PrimeButton
        v-if="canViewRecovery"
        label="Recovery Center"
        icon="pi pi-wrench"
        severity="secondary"
        outlined
        @click="openGlobalRecovery"
      />
      <PrimeButton
        label="Refresh"
        icon="pi pi-refresh"
        outlined
        :loading="loading"
        @click="load"
      />
    </div>
    <Loading v-if="loading && !data" />
    <ErrorState
      v-else-if="error && !data"
      :message="error"
      @retry="load"
    /><template v-else-if="data">
      <div class="settings-health-summary">
        <span>Overall status</span>
        <Tag :value="data.status" :severity="severity(data.status)" /><small
          >Checked {{ new Date(data.checked_at).toLocaleString() }}</small
        >
      </div>
      <div class="settings-health-grid">
        <Card
          v-for="(component, name) in data.components"
          :key="name"
          class="settings-health-card"
        >
          <header>
            <h3>{{ displayName(String(name)) }}</h3>
            <Tag
              :value="component.status"
              :severity="severity(component.status)"
            />
          </header>
          <dl>
            <div
              v-for="field in componentFields(String(name), component)"
              :key="field.label"
            >
              <dt>{{ field.label }}</dt>
              <dd>
                <time v-if="field.datetime" :datetime="field.datetime">{{ field.value }}</time>
                <template v-else>{{ field.value }}</template>
              </dd>
            </div>
          </dl>
          <aside
            v-if="component.status !== 'healthy' && component.status !== 'disabled'"
            class="settings-health-reasons"
            :class="`is-${component.status}`"
            :aria-labelledby="`health-reasons-${String(name)}`"
          >
            <h4 :id="`health-reasons-${String(name)}`">{{ reasonTitle(component) }}</h4>
            <p v-if="component.summary" class="settings-health-reason-summary">
              {{ component.summary }}
            </p>
            <ul>
              <li v-for="reason in reasons(component).slice(0, 3)" :key="reason.code || reason.message">
                {{ reason.message }}
              </li>
            </ul>
            <details v-if="reasons(component).length > 3">
              <summary>{{ reasons(component).length - 3 }} more reasons</summary>
              <ul>
                <li
                  v-for="reason in reasons(component).slice(3)"
                  :key="reason.code || reason.message"
                >
                  {{ reason.message }}
                </li>
              </ul>
            </details>
          </aside>
          <PrimeButton v-if="componentSource(String(name)) && canViewRecovery && component.status !== 'healthy'" class="settings-health-review" label="Review workload" icon="pi pi-wrench" severity="secondary" outlined size="small" @click="openRecovery(String(name))" />
          <details v-if="workloadFields(component.workload).length" class="settings-health-workload">
            <summary>Workload details</summary>
            <dl>
              <div v-for="field in workloadFields(component.workload)" :key="field.label">
                <dt>{{ field.label }}</dt>
                <dd>
                  <time v-if="field.datetime" :datetime="field.datetime">{{ field.value }}</time>
                  <template v-else>{{ field.value }}</template>
                </dd>
              </div>
            </dl>
          </details>
        </Card>
      </div>
    </template>
    <Dialog v-model:visible="recoveryOpen" modal maximizable :header="`Recovery Center · ${recoverySourceLabel(recoverySource)}`" class="recovery-dialog">
      <div class="recovery-toolbar"><Select v-model="recoverySource" :options="recoverySourceOptions" option-label="label" option-value="value" aria-label="Recovery workload source" /><Select v-model="recoveryStatus" :options="recoveryTabs" option-label="label" option-value="value" aria-label="Workload state" /><InputText v-if="recoveryStatus !== 'recovered'" v-model="recoveryType" placeholder="Filter type" aria-label="Filter workload type" @keyup.enter="loadRecovery" /><PrimeButton label="Apply" icon="pi pi-filter" severity="secondary" outlined @click="loadRecovery" /><PrimeButton icon="pi pi-refresh" aria-label="Refresh workloads" text rounded :loading="recoveryLoading" @click="loadRecovery" /></div>
      <Loading v-if="recoveryLoading && !recoveryItems.length" /><ErrorState v-else-if="recoveryError && !recoveryItems.length" :message="recoveryError" @retry="loadRecovery" />
      <template v-else><div v-if="recoveryError" class="recovery-alert" role="alert">{{ recoveryError }}</div><div v-if="recoverySelected.size && canManageRecovery" class="recovery-bulk-bar"><strong>{{ recoverySelected.size }} selected</strong><PrimeButton label="Retry" size="small" @click="requestAction('retry')" /><PrimeButton label="Recover lease" size="small" severity="secondary" @click="requestAction('recover_lease')" /><PrimeButton label="Discard" size="small" severity="danger" outlined @click="requestAction('discard')" /></div>
        <div v-if="recoveryStatus === 'recovered'" class="recovery-table-wrap"><table class="recovery-table"><thead><tr><th>Workload</th><th>Type</th><th>Action</th><th>Outcome</th><th>Actor</th><th>Transition</th><th>Time</th></tr></thead><tbody><tr v-for="entry in recoveryActivities" :key="entry.id"><td>#{{ entry.workload_id }}</td><td>{{ entry.workload_type }}</td><td>{{ entry.action }}</td><td><Tag :value="entry.outcome" :severity="entry.outcome === 'succeeded' ? 'success' : 'warn'" /></td><td>{{ entry.actor_name || 'Unknown' }}</td><td>{{ entry.before_status }} → {{ entry.after_status || 'unchanged' }}</td><td><time :datetime="entry.created_at">{{ formatHealthTime(entry.created_at) }}</time></td></tr></tbody></table></div>
        <div v-else class="recovery-table-wrap"><table class="recovery-table"><thead><tr><th>Select</th><th>ID</th><th>Type</th><th>Status</th><th>Attempts</th><th>Safety</th><th>Last error</th><th>Actions</th></tr></thead><tbody><tr v-for="item in recoveryItems" :key="item.id"><td><Checkbox :model-value="recoverySelected.has(item.id)" binary :aria-label="`Select workload ${item.id}`" @update:model-value="toggleRecovery(item.id)" /></td><td><button class="recovery-id" type="button" @click="showDetail(item)">#{{ item.id }}</button></td><td>{{ item.type }}</td><td><Tag :value="item.status" :severity="item.status === 'failed' ? 'danger' : item.status === 'discarded' ? 'secondary' : 'info'" /></td><td>{{ item.attempts }} / {{ item.max_attempts }}</td><td><Tag :value="item.retry_safety" :severity="item.retry_safety === 'safe' ? 'success' : item.retry_safety === 'guarded' ? 'warn' : 'secondary'" /></td><td class="recovery-error-cell">{{ item.last_error || '—' }}</td><td><div class="recovery-row-actions"><PrimeButton icon="pi pi-eye" text rounded size="small" :aria-label="`View workload ${item.id}`" @click="showDetail(item)" /><PrimeButton v-for="action in availableActions(item)" :key="action" :icon="action === 'retry' ? 'pi pi-replay' : action === 'run_now' ? 'pi pi-play' : action === 'recover_lease' ? 'pi pi-refresh' : 'pi pi-ban'" text rounded size="small" :severity="action === 'discard' ? 'danger' : 'secondary'" :aria-label="`${action.replaceAll('_', ' ')} workload ${item.id}`" :disabled="!canManageRecovery" @click="requestAction(action, item)" /></div></td></tr></tbody></table></div>
        <div v-if="recoveryStatus === 'recovered' ? !recoveryActivities.length : !recoveryItems.length" class="recovery-empty">No items match this filter.</div><div class="recovery-pagination"><PrimeButton icon="pi pi-chevron-left" text :disabled="recoveryPage <= 1" aria-label="Previous workload page" @click="recoveryPage--; loadRecovery()" /><span>Page {{ recoveryPage }} · {{ recoveryTotal }} items</span><PrimeButton icon="pi pi-chevron-right" text :disabled="recoveryPage * recoveryPerPage >= recoveryTotal" aria-label="Next workload page" @click="recoveryPage++; loadRecovery()" /></div></template>
      <aside v-if="recoveryDetail" class="recovery-detail" aria-label="Workload detail"><header><strong>{{ recoveryDetail.type }} #{{ recoveryDetail.id }}</strong><PrimeButton icon="pi pi-times" text rounded aria-label="Close workload detail" @click="recoveryDetail = null" /></header><dl><div><dt>Status</dt><dd>{{ recoveryDetail.status }}</dd></div><div><dt>Attempts</dt><dd>{{ recoveryDetail.attempts }} / {{ recoveryDetail.max_attempts }}</dd></div><div v-if="recoveryDetail.lease_expires_at"><dt>Lease expires</dt><dd><time :datetime="recoveryDetail.lease_expires_at">{{ formatHealthTime(recoveryDetail.lease_expires_at) }}</time></dd></div></dl><details v-if="safePayloadFields(recoveryDetail.payload_summary).length"><summary>Redacted payload summary</summary><dl><div v-for="field in safePayloadFields(recoveryDetail.payload_summary)" :key="field.label"><dt>{{ field.label }}</dt><dd>{{ field.value }}</dd></div></dl></details><details v-if="recoveryDetail.recovery_history?.length"><summary>Recovery history</summary><ul><li v-for="entry in recoveryDetail.recovery_history" :key="entry.id"><strong>{{ entry.action }}</strong> · {{ entry.actor_name || `Agent ${entry.actor_agent_id || ''}` }} · <time :datetime="entry.created_at">{{ formatHealthTime(entry.created_at) }}</time><p v-if="entry.reason">{{ entry.reason }}</p></li></ul></details><Loading v-if="recoveryDetailLoading" /></aside>
    </Dialog>
    <Dialog v-model:visible="actionOpen" modal :header="`${actionKind.replaceAll('_', ' ')} selected workload`" class="recovery-confirm-dialog"><p v-if="actionKind === 'discard'">Discarded items will not run automatically. Their audit history will be retained.</p><p v-else>This operation changes queue state and may repeat external side effects.</p><Textarea v-model="actionReason" rows="3" fluid placeholder="Reason (required)" aria-label="Recovery reason" /><label v-if="selectedItems.some(item => item.retry_safety === 'guarded') && actionKind === 'retry'" class="recovery-side-effect"><Checkbox v-model="confirmSideEffect" binary /> I understand this retry may repeat an external side effect.</label><div v-if="actionError" class="recovery-alert" role="alert">{{ actionError }}</div><ul v-if="actionResults.length" class="recovery-results"><li v-for="result in actionResults" :key="result.id">#{{ result.id }} — {{ result.status }}<span v-if="result.message">: {{ result.message }}</span></li></ul><template #footer><PrimeButton label="Cancel" severity="secondary" text :disabled="actionSaving" @click="actionOpen = false" /><PrimeButton :label="actionKind.replaceAll('_', ' ')" :severity="actionKind === 'discard' ? 'danger' : 'primary'" :loading="actionSaving" :disabled="Boolean(actionValidation)" @click="submitAction" /></template></Dialog>
  </SettingsLayout>
</template>
