<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import PrimeButton from "primevue/button";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeCard from "primevue/card";
import Toolbar from "primevue/toolbar";
import Tag from "primevue/tag";
import Message from "primevue/message";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import { apiFetch } from "../../api/client";
import { channelVisibilityLabel, type ChannelVisibility } from "../../channels/management";
import {
  RealtimeClient,
  type RealtimeConnectionState,
  type RealtimeEvent,
} from "../../realtime/client";
import { useOperationToast } from "../../composables/useOperationToast";
import { useAuthStore } from "../../auth/store";
import EntityListFooter from "../../components/EntityListFooter.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
type TeamOption = { id: number; display_name: string; name: string };
type Meta = {
  page: number;
  per_page: number;
  count: number;
  total: number;
  total_pages: number;
  from: number;
  to: number;
  has_more: boolean;
};
type IngestionStatus = {
  enabled?: boolean;
  connection_status?:
    | "disabled"
    | "stopped"
    | "connecting"
    | "connected"
    | "disconnected"
    | "error";
  last_event_at?: string;
  last_error?: string;
  counts?: { selected?: number; pending?: number; failed?: number };
};
type IngestionChannel = {
  id: number | string;
  name?: string;
  display_name?: string;
  team_name?: string;
  visibility?: ChannelVisibility;
  membership?: "unknown" | "member" | "not_member" | "error";
  membership_error?: string;
  enabled: boolean;
  pending_count?: number;
  failed_count?: number;
  last_error?: string;
};
const toast = useOperationToast(),
  auth = useAuthStore(),
  teams = ref<TeamOption[]>([]),
  rows = ref<IngestionChannel[]>([]),
  loading = ref(true),
  error = ref(""),
  status = ref<IngestionStatus>({}),
  search = ref(""),
  team = ref<string | number | null>(null),
  visibility = ref<ChannelVisibility | "">(""),
  membership = ref(""),
  page = ref(1),
  perPage = ref(25),
  meta = ref<Meta>({
    page: 1,
    per_page: 25,
    count: 0,
    total: 0,
    total_pages: 0,
    from: 0,
    to: 0,
    has_more: false,
  }),
  realtimeState = ref<RealtimeConnectionState>("disconnected");
const canManage = computed(() => auth.canManage("catalog.channels.manage"));
const counts = computed(() => ({
  selected:
    status.value.counts?.selected ??
    rows.value.filter((row) => row.enabled).length,
  pending:
    status.value.counts?.pending ??
    rows.value.reduce((sum, row) => sum + (row.pending_count ?? 0), 0),
  failed:
    status.value.counts?.failed ??
    rows.value.reduce((sum, row) => sum + (row.failed_count ?? 0), 0),
}));
let timer: ReturnType<typeof setTimeout> | undefined,
  fallback: ReturnType<typeof setInterval> | undefined,
  realtime: RealtimeClient | undefined,
  sequence = 0;
function normalize(value: any): IngestionStatus {
  if (value?.data) value = value.data;
  const state = value?.status;
  if (value?.data) value = value.data;
  return {
    ...(value ?? {}),
    connection_status: value?.connection_status ?? state ?? "disabled",
  };
}
async function load() {
  const current = ++sequence;
  loading.value = true;
  error.value = "";
  try {
    const query = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value.trim()) query.set("search", search.value.trim());
    if (team.value !== null && team.value !== "")
      query.set("team_id", String(team.value));
    if (visibility.value) query.set("visibility", visibility.value);
    if (membership.value) query.set("membership", membership.value);
    const [statusResponse, rowResponse, teamResponse] = await Promise.all([
      apiFetch("/api/v1/channels/ingestion-status"),
      apiFetch<{ data: IngestionChannel[]; meta: Meta }>(
        `/api/v1/channels/ingestion-catalog?${query}`,
      ),
      apiFetch<{ data: TeamOption[] }>("/api/v1/teams?page=1&per_page=200"),
    ]);
    if (current !== sequence) return;
    status.value = normalize(statusResponse);
    rows.value = rowResponse.data ?? [];
    meta.value = rowResponse.meta ?? meta.value;
    teams.value = teamResponse.data ?? [];
  } catch (cause) {
    if (current === sequence)
      error.value =
        cause instanceof Error
          ? cause.message
          : "Notifier ingestion is unavailable.";
  } finally {
    if (current === sequence) loading.value = false;
  }
}
async function refresh() {
  if (canManage.value) {
    try {
      await apiFetch("/api/v1/channels/ingestion-refresh", { method: "POST" });
      toast.success("Ingestion catalog refreshed.");
    } catch (cause) {
      toast.error(
        cause instanceof Error ? cause.message : "Unable to refresh ingestion.",
      );
    }
  }
  await load();
}
function clearFilters() {
  search.value = "";
  team.value = null;
  visibility.value = "";
  membership.value = "";
  page.value = 1;
  void load();
}
async function toggle(row: IngestionChannel, enabled: boolean) {
  const previous = row.enabled;
  row.enabled = enabled;
  try {
    await apiFetch(
      `/api/v1/channels/${encodeURIComponent(String(row.id))}/ingestion`,
      { method: "PUT", body: JSON.stringify({ enabled }) },
    );
    toast.success(
      enabled
        ? "Channel selected for ingestion."
        : "Channel removed from ingestion.",
    );
    await load();
  } catch (cause) {
    row.enabled = previous;
    toast.error(
      cause instanceof Error
        ? cause.message
        : "Unable to update ingestion channel.",
    );
  }
}
async function retry(row: IngestionChannel) {
  try {
    await apiFetch(
      `/api/v1/channels/${encodeURIComponent(String(row.id))}/ingestion`,
      { method: "PUT", body: JSON.stringify({ enabled: true }) },
    );
    toast.success("Ingestion retry requested.");
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to retry ingestion.",
    );
  }
}
function label(value?: string) {
  return value ? value.replace(/_/g, " ") : "Unknown";
}
function severity(
  value?: string,
): "success" | "info" | "warn" | "danger" | "secondary" {
  if (value === "connected" || value === "member") return "success";
  if (value === "connecting") return "info";
  if (value === "error" || value === "disconnected") return "danger";
  if (value === "not_member" || value === "stopped") return "warn";
  return "secondary";
}
function reset() {
  page.value = 1;
  void load();
}
watch([team, visibility, membership], reset);
watch(search, () => {
  if (timer) clearTimeout(timer);
  timer = setTimeout(reset, 300);
});
function stateChanged(value: RealtimeConnectionState) {
  realtimeState.value = value;
  if (value === "connected") {
    if (fallback) clearInterval(fallback);
    fallback = undefined;
  } else if (!fallback) fallback = setInterval(load, 60000);
}
function eventReceived(event: RealtimeEvent) {
  if (event.topic === "ingestion.status") void load();
}
onMounted(() => {
  void load();
  realtime = new RealtimeClient({
    onEvent: eventReceived,
    onStateChange: stateChanged,
  });
  realtime.subscribe("ingestion.status");
  realtime.start();
});
onBeforeUnmount(() => {
  if (timer) clearTimeout(timer);
  if (fallback) clearInterval(fallback);
  realtime?.stop();
});
</script>
<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Management</p>
      <h1>Notifier Ingestion</h1>
      <p class="muted">Only selected channels are consumed by the notifier.</p>
    </div>
    <PrimeCard class="ingestion-card"
      ><template #content>
        <header class="ingestion-header">
          <div class="ingestion-header__copy">
            <h2>Ingestion channels</h2>
            <p>Manage realtime channel selection and membership health.</p>
          </div>
          <div class="ingestion-header__actions">
            <div class="ingestion-status-cluster">
              <Tag
                :value="label(status.connection_status)"
                :severity="severity(status.connection_status)"
              />
              <Tag
                :value="`Live updates: ${label(realtimeState)}`"
                :severity="severity(realtimeState)"
              />
            </div>
            <PrimeButton
              label="Refresh"
              icon="pi pi-refresh"
              :loading="loading"
              @click="refresh"
            />
          </div>
        </header>
        <Message
          v-if="status.last_error"
          class="ingestion-message"
          severity="error"
          :closable="false"
        >
          {{ status.last_error }}</Message
        >
        <Message
          v-if="!canManage"
          class="ingestion-message"
          severity="info"
          :closable="false"
          >You have read-only access.</Message
        >
        <div class="ingestion-metrics">
          <PrimeCard class="ingestion-metric"
            ><template #content
              ><span class="ingestion-metric__label">Selected</span
              ><strong class="ingestion-metric__value">{{
                counts.selected
              }}</strong></template
            >
          </PrimeCard>
          <PrimeCard class="ingestion-metric"
            ><template #content
              ><span class="ingestion-metric__label">Pending</span
              ><strong class="ingestion-metric__value">{{
                counts.pending
              }}</strong></template
            >
          </PrimeCard>
          <PrimeCard class="ingestion-metric"
            ><template #content
              ><span class="ingestion-metric__label">Failed</span
              ><strong class="ingestion-metric__value">{{
                counts.failed
              }}</strong></template
            >
          </PrimeCard>
          <PrimeCard class="ingestion-metric"
            ><template #content
              ><span class="ingestion-metric__label">Last event</span
              ><strong
                class="ingestion-metric__value ingestion-metric__value--date"
                >{{
                  status.last_event_at
                    ? new Date(status.last_event_at).toLocaleString()
                    : "—"
                }}</strong
              ></template
            >
          </PrimeCard>
        </div>
        <Toolbar class="ingestion-toolbar"
          ><template #start>
            <IconField class="ingestion-search">
              <InputIcon class="pi pi-search" />
              <InputText
                v-model="search"
                placeholder="Search ingestion channels"
              />
            </IconField> </template
          ><template #end
            ><Select
              v-model="team"
              class="ingestion-filter"
              :options="teams"
              option-label="display_name"
              option-value="id"
              placeholder="All teams"
              show-clear
              filter
            /><Select
              v-model="visibility"
              class="ingestion-filter"
              :options="[
                { label: 'Public', value: 'public' },
                { label: 'Private', value: 'private' },
              ]"
              option-label="label"
              option-value="value"
              placeholder="All visibility"
              show-clear
            /><Select
              v-model="membership"
              class="ingestion-filter"
              :options="[
                { label: 'Member', value: 'member' },
                { label: 'Not a member', value: 'not_member' },
                { label: 'Unknown', value: 'unknown' },
                { label: 'Error', value: 'error' },
              ]"
              option-label="label"
              option-value="value"
              placeholder="Membership"
              show-clear
            />
            <PrimeButton
              label="Clear"
              icon="pi pi-filter-slash"
              severity="secondary"
              outlined
              @click="clearFilters"
            />
          </template>
        </Toolbar>
        <Loading v-if="loading && !rows.length" />
        <ErrorState
          v-else-if="error && !rows.length"
          :message="error"
          @retry="load"
        /><template v-else>
          <div class="ingestion-table-wrap">
            <DataTable
              :value="rows"
              data-key="id"
              class="ingestion-table"
              striped-rows
              scrollable
              :loading="loading"
              :table-style="{ minWidth: '68rem' }"
            >
              <Column header="Channel"
                ><template #body="{ data }"
                  ><strong>{{
                    data.display_name || data.name || data.id
                  }}</strong
                  ><small class="muted"
                    >#{{ data.name || data.id }}</small
                  ></template
                >
              </Column>
              <Column header="Team"
                ><template #body="{ data }">{{
                  data.team_name || "—"
                }}</template></Column
              >
              <Column header="Visibility"
                ><template #body="{ data }">
                  <Tag
                    :value="channelVisibilityLabel(data.visibility)"
                    severity="secondary"
                  /> </template
              ></Column>
              <Column header="Membership"
                ><template #body="{ data }">
                  <Tag
                    :value="label(data.membership)"
                    :severity="severity(data.membership)"
                  /> </template
              ></Column>
              <Column header="Queued"
                ><template #body="{ data }">{{
                  data.pending_count ?? 0
                }}</template>
              </Column>
              <Column header="Failures"
                ><template #body="{ data }">{{
                  data.failed_count ?? 0
                }}</template>
              </Column>
              <Column header="Ingest"
                ><template #body="{ data }">
                  <ToggleSwitch
                    :model-value="data.enabled"
                    :disabled="!canManage"
                    @update:model-value="
                      (value) => toggle(data, Boolean(value))
                    "
                  />
                </template>
              </Column>
              <Column header="Actions"
                ><template #body="{ data }">
                  <PrimeButton
                    v-if="
                      data.membership === 'error' ||
                      data.failed_count ||
                      data.last_error
                    "
                    label="Retry"
                    icon="pi pi-refresh"
                    severity="secondary"
                    outlined
                    size="small"
                    :disabled="!canManage"
                    @click="retry(data)"
                  /><span v-else class="muted">—</span>
                </template>
              </Column>
            </DataTable>
          </div>
          <EntityListFooter
            :page="page"
            :per-page="perPage"
            :total="meta.total"
            :total-pages="meta.total_pages"
            :from="meta.from"
            :to="meta.to"
            :loading="loading"
            @page="
              (value) => {
                page = value;
                load();
              }
            "
            @per-page="
              (value) => {
                perPage = value;
                reset();
              }
            "
          />
        </template> </template
    ></PrimeCard>
  </section>
</template>
