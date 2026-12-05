<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import MultiSelect from "primevue/multiselect";
import Dialog from "primevue/dialog";
import PrimeButton from "primevue/button";
import PrimeCard from "primevue/card";
import Tag from "primevue/tag";
import ProgressBar from "primevue/progressbar";
import Message from "primevue/message";
import { apiFetch } from "../../api/client";
import { useOperationToast } from "../../composables/useOperationToast";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";

type TargetMode = "all_teams" | "teams" | "products";
type ProductOption = {
  id: number;
  name: string;
  is_active?: boolean;
};
type TeamOption = {
  id: number;
  name: string;
  display_name: string;
  channels_count?: number;
  product_ids?: number[];
};
type ChannelRow = {
  id: number;
  name: string;
  display_name: string;
  sync_status?: string;
  is_active?: boolean;
};
type ChannelOption = {
  name: string;
  display_name: string;
  option_label: string;
};
type Meta = {
  page: number;
  per_page: number;
  total: number;
  total_pages: number;
  has_more: boolean;
};
type Broadcast = {
  id: number;
  channel_name?: string;
  title?: string;
  message: string;
  status: string;
  total_teams: number;
  sent_count: number;
  skipped_count: number;
  failed_count: number;
  target_mode?: string;
  target_count?: number;
  kind?: string;
  created_at?: string;
  updated_at?: string;
};
type BroadcastDelivery = {
  broadcast_id: number;
  team_id: number;
  team_name?: string;
  channel_id?: number;
  mattermost_channel_id?: string;
  channel_name: string;
  status: string;
  attempts: number;
  remote_post_id?: string;
  root_post_id?: string;
  last_error?: string;
  queued_at: string;
  started_at?: string;
  completed_at?: string;
};
type BroadcastDetailResponse = {
  data: Broadcast;
  deliveries: BroadcastDelivery[];
};

const toast = useOperationToast();
const items = ref<Broadcast[]>([]),
  teams = ref<TeamOption[]>([]),
  products = ref<ProductOption[]>([]),
  channelResults = ref<ChannelOption[]>([]),
  selectedChannel = ref<ChannelOption | null>(null),
  loading = ref(true),
  targetLoading = ref(false),
  targetError = ref(""),
  error = ref(""),
  sending = ref(false),
  composeOpen = ref(false),
  actionKey = ref(""),
  channelSearch = ref(""),
  channelPage = ref(1),
  channelMeta = ref<Meta>({
    page: 1,
    per_page: 50,
    total: 0,
    total_pages: 0,
    has_more: false,
  }),
  confirmOpen = ref(false),
  detailsOpen = ref(false),
  detailsLoading = ref(false),
  detailsError = ref(""),
  selectedDetailsID = ref<number | null>(null),
  selectedBroadcast = ref<Broadcast | null>(null),
  selectedDeliveries = ref<BroadcastDelivery[]>([]);
const form = reactive({
  target_mode: "all_teams" as TargetMode,
  team_ids: [] as number[],
  product_ids: [] as number[],
  channel_name: "",
  title: "",
  message: "",
});
const targetModes = [
  { label: "All teams", value: "all_teams", icon: "pi pi-globe" },
  { label: "Selected teams", value: "teams", icon: "pi pi-users" },
  { label: "Selected products", value: "products", icon: "pi pi-box" },
];
let refreshTimer: ReturnType<typeof setInterval> | undefined,
  searchTimer: ReturnType<typeof setTimeout> | undefined,
  channelSequence = 0;
const totalDeliveries = computed(() =>
  items.value.reduce((total, item) => total + item.total_teams, 0),
);
const completedDeliveries = computed(() =>
  items.value.reduce((total, item) => total + completedCount(item), 0),
);
const failedDeliveries = computed(() =>
  items.value.reduce((total, item) => total + item.failed_count, 0),
);
const channelOptions = computed(() => {
  const options = new Map<string, ChannelOption>();
  if (selectedChannel.value)
    options.set(selectedChannel.value.name, selectedChannel.value);
  channelResults.value.forEach((channel) => options.set(channel.name, channel));
  return [...options.values()].sort((a, b) =>
    a.display_name.localeCompare(b.display_name),
  );
});
const chosenChannel = computed(
  () =>
    channelOptions.value.find(
      (channel) => channel.name === form.channel_name,
    ) ?? selectedChannel.value,
);
const productTeamCount = computed(() =>
  teams.value.filter((team) =>
    team.product_ids?.some((id) => form.product_ids.includes(id)),
  ).length,
);
const targetCount = computed(() => {
  if (form.target_mode === "all_teams") return teams.value.length;
  if (form.target_mode === "products") return productTeamCount.value;
  return form.team_ids.length;
});
const targetSummary = computed(() => {
  const channel = chosenChannel.value;
  const label = channel
    ? `${channel.display_name} (#${channel.name})`
    : "a shared channel";
  if (form.target_mode === "all_teams") return `${label} in every active team.`;
  if (form.target_mode === "products")
    return form.product_ids.length
      ? `${label} in ${productTeamCount.value} teams using the selected products.`
      : `Select products that should receive the message in ${label}.`;
  return form.team_ids.length
    ? `${label} in ${form.team_ids.length} selected ${form.team_ids.length === 1 ? "team" : "teams"}.`
    : `Select teams that should receive the message in ${label}.`;
});
const sendLabel = computed(() => {
  if (form.target_mode === "all_teams") return "Send to all teams";
  if (form.target_mode === "products")
    return `Send to ${productTeamCount.value} product teams`;
  return `Send to ${form.team_ids.length} teams`;
});
const targetValid = computed(
  () =>
    !!form.channel_name &&
    (form.target_mode === "all_teams" ||
      (form.target_mode === "teams" && form.team_ids.length > 0) ||
      (form.target_mode === "products" && form.product_ids.length > 0)),
);
function completedCount(item: Broadcast) {
  return item.sent_count + item.skipped_count + item.failed_count;
}
function progress(item: Broadcast) {
  return item.total_teams
    ? Math.min(100, Math.round((completedCount(item) / item.total_teams) * 100))
    : 0;
}
function statusLabel(status: string) {
  return (status || "unknown").replace(/_/g, " ");
}
function formatTimestamp(value?: string) {
  if (!value || value.startsWith("1000-01-01")) return "—";
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? "—" : parsed.toLocaleString();
}
function statusSeverity(
  status: string,
): "success" | "info" | "warn" | "danger" | "secondary" {
  if (status === "completed" || status === "sent") return "success";
  if (status === "queued" || status === "processing" || status === "running")
    return "info";
  if (status === "partial" || status === "retrying") return "warn";
  if (status === "failed") return "danger";
  return "secondary";
}
function targetLabel(item: Broadcast) {
  const channel = item.channel_name ? `#${item.channel_name}` : "channel";
  if (item.target_mode === "teams")
    return `${item.target_count ?? item.total_teams} teams · ${channel}`;
  if (item.target_mode === "products")
    return `${item.target_count ?? item.total_teams} product teams · ${channel}`;
  if (item.target_mode === "channels")
    return `${item.target_count ?? item.total_teams} channels`;
  return `All teams · ${channel}`;
}
async function load() {
  try {
    const response = await apiFetch<{ data: Broadcast[] }>(
      "/api/v1/broadcasts",
    );
    items.value = response.data ?? [];
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error
        ? cause.message
        : "Broadcast history is unavailable.";
  } finally {
    loading.value = false;
  }
}
async function loadAudienceOptions() {
  try {
    const [teamResponse, productResponse] = await Promise.all([
      apiFetch<{ data: TeamOption[] }>("/api/v1/teams?page=1&per_page=200"),
      apiFetch<{ data: ProductOption[] }>(
        "/api/v1/products-managed?page=1&per_page=200",
      ),
    ]);
    teams.value = teamResponse.data ?? [];
    products.value = (productResponse.data ?? []).filter(
      (product) => product.is_active !== false,
    );
  } catch (cause) {
    targetError.value =
      cause instanceof Error ? cause.message : "Audience options are unavailable.";
  }
}
async function loadChannels(reset = false) {
  const sequence = ++channelSequence;
  if (reset) channelPage.value = 1;
  targetLoading.value = true;
  targetError.value = "";
  try {
    const query = new URLSearchParams({
      page: String(channelPage.value),
      per_page: "50",
      sync_status: "active",
    });
    if (channelSearch.value.trim())
      query.set("search", channelSearch.value.trim());
    const response = await apiFetch<{ data: ChannelRow[]; meta: Meta }>(
      `/api/v1/channels?${query}`,
    );
    if (sequence !== channelSequence) return;
    const unique = new Map<string, ChannelOption>();
    for (const channel of response.data ?? []) {
      if (
        channel.is_active === false ||
        channel.sync_status === "archived" ||
        channel.sync_status === "stale"
      )
        continue;
      if (!unique.has(channel.name))
        unique.set(channel.name, {
          name: channel.name,
          display_name: channel.display_name || channel.name,
          option_label: `${channel.display_name || channel.name} (#${channel.name})`,
        });
    }
    const rows = [...unique.values()];
    channelResults.value = reset
      ? rows
      : [
          ...new Map(
            [...channelResults.value, ...rows].map((channel) => [
              channel.name,
              channel,
            ]),
          ).values(),
        ];
    channelMeta.value = response.meta ?? channelMeta.value;
  } catch (cause) {
    if (sequence === channelSequence)
      targetError.value =
        cause instanceof Error ? cause.message : "Channels are unavailable.";
  } finally {
    if (sequence === channelSequence) targetLoading.value = false;
  }
}
function onChannelFilter(event: { value?: string }) {
  channelSearch.value = event.value ?? "";
}
function loadMoreChannels() {
  if (!channelMeta.value.has_more || targetLoading.value) return;
  channelPage.value += 1;
  void loadChannels(false);
}
function rememberChannel() {
  selectedChannel.value =
    channelOptions.value.find(
      (channel) => channel.name === form.channel_name,
    ) ?? selectedChannel.value;
}
function resetForm() {
  form.target_mode = "all_teams";
  form.team_ids = [];
  form.product_ids = [];
  form.channel_name = "";
  form.title = "";
  form.message = "";
  selectedChannel.value = null;
  channelSearch.value = "";
  targetError.value = "";
  confirmOpen.value = false;
}
function openCompose() {
  resetForm();
  composeOpen.value = true;
}
function requestSend() {
  if (!targetValid.value || !form.message.trim()) return;
  if (form.target_mode === "all_teams") {
    confirmOpen.value = true;
    return;
  }
  void send();
}
async function send() {
  if (!targetValid.value || !form.message.trim()) return;
  confirmOpen.value = false;
  sending.value = true;
  try {
    const payload = {
      target_mode: form.target_mode,
      team_ids: form.target_mode === "teams" ? form.team_ids : [],
      product_ids: form.target_mode === "products" ? form.product_ids : [],
      channel_name: form.channel_name,
      title: form.title.trim(),
      message: form.message.trim(),
    };
    const response = await apiFetch<{ queued: number }>("/api/v1/broadcasts", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    composeOpen.value = false;
    resetForm();
    toast.success(
      `Broadcast queued for ${response.queued} teams.`,
      "Broadcast queued",
    );
    await load();
  } catch (cause) {
    const message =
      cause instanceof Error ? cause.message : "Unable to send broadcast.";
    toast.error(message, "Broadcast failed");
  } finally {
    sending.value = false;
  }
}
async function showDetails(id: number) {
  detailsOpen.value = true;
  selectedDetailsID.value = id;
  detailsLoading.value = true;
  detailsError.value = "";
  selectedBroadcast.value = null;
  selectedDeliveries.value = [];
  try {
    const response = await apiFetch<BroadcastDetailResponse>(
      `/api/v1/broadcasts/${id}`,
    );
    selectedBroadcast.value = response.data;
    selectedDeliveries.value = response.deliveries ?? [];
  } catch (cause) {
    detailsError.value =
      cause instanceof Error ? cause.message : "Broadcast details are unavailable.";
  } finally {
    detailsLoading.value = false;
  }
}
async function action(id: number, name: "retry" | "replay") {
  actionKey.value = `${id}:${name}`;
  try {
    const response = await apiFetch<{ queued: number }>(
      `/api/v1/broadcasts/${id}/${name}`,
      { method: "POST" },
    );
    toast.success(
      `${name === "retry" ? "Failed deliveries retried" : "Broadcast replayed"}: ${response.queued} queued.`,
    );
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error
        ? cause.message
        : "Unable to run broadcast action.",
    );
  } finally {
    actionKey.value = "";
  }
}
watch(channelSearch, () => {
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(() => void loadChannels(true), 300);
});
watch(() => form.channel_name, rememberChannel);
watch(
  () => form.target_mode,
  (mode) => {
    if (mode !== "teams") form.team_ids = [];
    if (mode !== "products") form.product_ids = [];
  },
);
onMounted(() => {
  void Promise.all([load(), loadAudienceOptions(), loadChannels(true)]);
  refreshTimer = setInterval(load, 10000);
});
onBeforeUnmount(() => {
  if (refreshTimer) clearInterval(refreshTimer);
  if (searchTimer) clearTimeout(searchTimer);
});
</script>
<template>
  <section class="broadcast-page">
    <div class="entity-page-header broadcast-page-header">
      <div class="page-heading">
        <p class="eyebrow">Broadcasts / General</p>
        <h1>General broadcasts</h1>
        <p class="broadcast-page-subtitle">
          Send general announcements to one shared channel across every team or
          selected teams.
        </p>
      </div>
      <div class="entity-page-actions">
        <PrimeButton
          label="New Broadcast"
          icon="pi pi-plus"
          @click="openCompose"
        />
        <PrimeButton
          label="Refresh history"
          icon="pi pi-refresh"
          severity="secondary"
          outlined
          :loading="loading"
          @click="load"
        />
      </div>
    </div>
    <div class="broadcast-overview">
      <div class="broadcast-overview-item">
        <span>Broadcasts</span><strong>{{ items.length }}</strong>
      </div>
      <div class="broadcast-overview-item">
        <span>Total deliveries</span><strong>{{ totalDeliveries }}</strong>
      </div>
      <div class="broadcast-overview-item">
        <span>Completed</span><strong>{{ completedDeliveries }}</strong>
      </div>
      <div class="broadcast-overview-item broadcast-overview-item--danger">
        <span>Failed</span><strong>{{ failedDeliveries }}</strong>
      </div>
    </div>
    <div class="broadcast-layout broadcast-layout--history">
      <Dialog
        v-model:visible="composeOpen"
        modal
        header="New Broadcast"
        :style="{ width: 'min(960px, calc(100vw - 32px))' }"
        :closable="!sending"
        @hide="resetForm"
      >
      <PrimeCard class="broadcast-compose-card"
        ><template #title>
          <div class="broadcast-card-heading">
            <span class="broadcast-card-icon"
              ><i class="pi pi-megaphone"
            /></span>
            <div>
              <h2>Compose general broadcast</h2>
              <p>Select teams and the shared channel.</p>
            </div>
          </div> </template
        ><template #content>
          <form class="broadcast-compose-form" @submit.prevent="requestSend">
            <div class="field broadcast-target-mode">
              <span>Send to</span>
              <SelectButton
                v-model="form.target_mode"
                :options="targetModes"
                option-label="label"
                option-value="value"
                :allow-empty="false"
                :disabled="sending"
                ><template #option="{ option }"
                  ><i :class="option.icon" /><span>{{
                    option.label
                  }}</span></template
                >
              </SelectButton>
            </div>
            <label
              v-if="form.target_mode === 'teams'"
              class="field broadcast-target-picker"
              ><span>Teams</span>
              <MultiSelect
                v-model="form.team_ids"
                :options="teams"
                option-label="display_name"
                option-value="id"
                display="chip"
                filter
                show-toggle-all
                fluid
                :disabled="sending"
                placeholder="Search and select teams"
                ><template #option="{ option }">
                  <div class="broadcast-option">
                    <strong>{{ option.display_name }}</strong
                    ><small
                      >{{ option.name
                      }}<template v-if="option.channels_count != null">
                        · {{ option.channels_count }} channels</template
                      ></small
                    >
                  </div>
                </template></MultiSelect
              >
            </label>
            <label
              v-if="form.target_mode === 'products'"
              class="field broadcast-target-picker"
              ><span>Products</span>
              <MultiSelect
                v-model="form.product_ids"
                :options="products"
                option-label="name"
                option-value="id"
                display="chip"
                filter
                show-toggle-all
                fluid
                :disabled="sending"
                placeholder="Search and select products"
              />
            </label>
            <div class="broadcast-common-channel">
              <label class="field broadcast-target-picker"
                ><span>Shared channel</span
                ><Select
                  v-model="form.channel_name"
                  :options="channelOptions"
                  option-label="option_label"
                  option-value="name"
                  filter
                  fluid
                  :loading="targetLoading"
                  :disabled="sending"
                  placeholder="Announcement (#off-topic) or General (#town-square)"
                  @filter="onChannelFilter"
                  ><template #option="{ option }">
                    <div class="broadcast-option">
                      <strong>{{ option.display_name }}</strong
                      ><small>#{{ option.name }}</small>
                    </div>
                  </template></Select
                ></label
              >
              <div class="broadcast-channel-search-meta">
                <span
                  >{{ channelOptions.length }} unique channel names loaded</span
                >
                <PrimeButton
                  v-if="channelMeta.has_more"
                  type="button"
                  label="Load more"
                  icon="pi pi-plus"
                  severity="secondary"
                  text
                  size="small"
                  :loading="targetLoading"
                  @click="loadMoreChannels"
                />
              </div>
            </div>
            <Message v-if="targetError" severity="error" :closable="false">{{
              targetError
            }}</Message>
            <div
              class="broadcast-target-summary"
              :class="{ 'broadcast-target-summary--invalid': !targetValid }"
            >
              <i
                :class="
                  targetValid
                    ? 'pi pi-check-circle'
                    : 'pi pi-exclamation-circle'
                "
              />
              <div>
                <strong>Target summary</strong
                ><span>{{
                  targetValid
                    ? targetSummary
                    : !form.channel_name
                      ? "Select the shared channel before sending."
                      : form.target_mode === "products"
                        ? "Select at least one product before sending."
                        : "Select at least one team before sending."
                }}</span>
              </div>
              <Tag
                v-if="targetCount"
                :value="String(targetCount)"
                severity="info"
              />
            </div>
            <label class="field"
              ><span>Title <small class="muted">Optional</small></span>
              <InputText
                v-model="form.title"
                fluid
                :disabled="sending"
              /> </label
            ><label class="field"
              ><span>Message</span
              ><Textarea
                v-model="form.message"
                rows="10"
                fluid
                required
                :disabled="sending"
            /></label>
            <div class="broadcast-compose-actions">
              <span class="muted">Messages are delivered asynchronously.</span>
              <PrimeButton
                type="submit"
                :label="sendLabel"
                icon="pi pi-send"
                :loading="sending"
                :disabled="!form.message.trim() || !targetValid"
              />
            </div>
          </form> </template
      ></PrimeCard>
      </Dialog>
      <PrimeCard class="broadcast-history-card"
        ><template #title>
          <div class="broadcast-history-heading">
            <div>
              <h2>Broadcast history</h2>
              <p>Live delivery status refreshes every 10 seconds.</p>
            </div>
            <Tag :value="`${items.length} broadcasts`" severity="secondary" />
          </div> </template
        ><template #content>
          <Loading v-if="loading && !items.length" />
          <ErrorState
            v-else-if="error && !items.length"
            :message="error"
            @retry="load"
          /><template v-else>
            <DataTable
              :value="items"
              data-key="id"
              class="customers-table broadcast-table"
              striped-rows
              :loading="loading"
              empty-message="No broadcasts have been sent yet."
            >
              <Column field="id" header="ID" />
              <Column header="Target"
                ><template #body="{ data }">
                  <div class="broadcast-channel-cell">
                    <i
                      :class="
                        data.target_mode === 'teams'
                          ? 'pi pi-users'
                          : data.target_mode === 'products'
                            ? 'pi pi-box'
                            : data.target_mode === 'channels'
                              ? 'pi pi-hashtag'
                              : 'pi pi-globe'
                      "
                    /><span>{{ targetLabel(data) }}</span>
                  </div>
                </template>
              </Column>
              <Column header="Message"
                ><template #body="{ data }">
                  <div class="broadcast-message-cell">
                    <strong v-if="data.title">{{ data.title }}</strong
                    ><span>{{ data.message }}</span>
                  </div>
                </template>
              </Column>
              <Column header="Status"
                ><template #body="{ data }">
                  <Tag
                    :value="statusLabel(data.status)"
                    :severity="statusSeverity(data.status)"
                  />
                </template>
              </Column>
              <Column header="Progress"
                ><template #body="{ data }">
                  <div class="broadcast-progress-cell">
                    <ProgressBar :value="progress(data)" :show-value="false" />
                    <div>
                      <span
                        >{{ completedCount(data) }} /
                        {{ data.total_teams }}</span
                      ><small
                        v-if="data.failed_count"
                        class="broadcast-failed-count"
                        >{{ data.failed_count }} failed</small
                      >
                    </div>
                  </div>
                </template>
              </Column>
              <Column header="Actions"
                ><template #body="{ data }">
                  <div class="row-actions">
                    <PrimeButton
                      label="Details"
                      icon="pi pi-eye"
                      severity="secondary"
                      outlined
                      size="small"
                      @click="showDetails(data.id)"
                    />
                    <PrimeButton
                      label="Retry failed"
                      severity="secondary"
                      outlined
                      size="small"
                      :loading="actionKey === `${data.id}:retry`"
                      :disabled="!data.failed_count || !!actionKey"
                      @click="action(data.id, 'retry')"
                    />
                    <PrimeButton
                      label="Replay"
                      severity="secondary"
                      outlined
                      size="small"
                      :loading="actionKey === `${data.id}:replay`"
                      :disabled="!!actionKey"
                      @click="action(data.id, 'replay')"
                    />
                  </div>
                </template>
              </Column>
            </DataTable>
          </template>
        </template>
      </PrimeCard>
    </div>
    <Dialog
      v-model:visible="detailsOpen"
      modal
      header="Broadcast details"
      :style="{ width: 'min(1120px, calc(100vw - 32px))' }"
    >
      <Loading v-if="detailsLoading" />
      <ErrorState
        v-else-if="detailsError"
        :message="detailsError"
        @retry="selectedDetailsID && showDetails(selectedDetailsID)"
      />
      <template v-else-if="selectedBroadcast">
        <div class="broadcast-detail-summary">
          <dl class="broadcast-detail-definition">
            <div><dt>ID</dt><dd>{{ selectedBroadcast.id }}</dd></div>
            <div><dt>Type</dt><dd>{{ selectedBroadcast.kind ? statusLabel(selectedBroadcast.kind) : selectedBroadcast.target_mode === 'channels' ? 'incident update' : 'general' }}</dd></div>
            <div><dt>Status</dt><dd><Tag :value="statusLabel(selectedBroadcast.status)" :severity="statusSeverity(selectedBroadcast.status)" /></dd></div>
            <div><dt>Target</dt><dd>{{ targetLabel(selectedBroadcast) }}</dd></div>
            <div><dt>Shared channel</dt><dd>{{ selectedBroadcast.channel_name ? `#${selectedBroadcast.channel_name}` : "—" }}</dd></div>
            <div><dt>Created</dt><dd>{{ formatTimestamp(selectedBroadcast.created_at) }}</dd></div>
            <div><dt>Updated</dt><dd>{{ formatTimestamp(selectedBroadcast.updated_at) }}</dd></div>
            <div><dt>Total</dt><dd>{{ selectedBroadcast.total_teams }}</dd></div>
            <div><dt>Sent</dt><dd>{{ selectedBroadcast.sent_count }}</dd></div>
            <div><dt>Skipped</dt><dd>{{ selectedBroadcast.skipped_count }}</dd></div>
            <div><dt>Failed</dt><dd>{{ selectedBroadcast.failed_count }}</dd></div>
          </dl>
          <div class="broadcast-detail-message">
            <strong v-if="selectedBroadcast.title">{{ selectedBroadcast.title }}</strong>
            <pre>{{ selectedBroadcast.message }}</pre>
          </div>
        </div>
        <div class="broadcast-detail-deliveries">
          <h3>Target deliveries</h3>
          <DataTable
            :value="selectedDeliveries"
            class="customers-table broadcast-detail-table"
            striped-rows
            empty-message="No target deliveries were recorded."
          >
            <Column header="Team / Channel">
              <template #body="{ data }">
                <div class="broadcast-detail-target">
                  <strong>{{ data.team_name || `Team ${data.team_id}` }}</strong>
                  <span>#{{ data.channel_name }}</span>
                  <small v-if="data.mattermost_channel_id">{{ data.mattermost_channel_id }}</small>
                </div>
              </template>
            </Column>
            <Column header="Status">
              <template #body="{ data }">
                <Tag :value="statusLabel(data.status)" :severity="statusSeverity(data.status)" />
              </template>
            </Column>
            <Column field="attempts" header="Attempts" />
            <Column header="Post IDs">
              <template #body="{ data }">
                <div class="broadcast-detail-identifiers">
                  <code v-if="data.remote_post_id">Post: {{ data.remote_post_id }}</code>
                  <code v-if="data.root_post_id">Root: {{ data.root_post_id }}</code>
                  <span v-if="!data.remote_post_id && !data.root_post_id">—</span>
                </div>
              </template>
            </Column>
            <Column header="Timestamps">
              <template #body="{ data }">
                <div class="broadcast-detail-times">
                  <span>Queued: {{ formatTimestamp(data.queued_at) }}</span>
                  <span>Started: {{ formatTimestamp(data.started_at) }}</span>
                  <span>Completed: {{ formatTimestamp(data.completed_at) }}</span>
                </div>
              </template>
            </Column>
            <Column header="Last error">
              <template #body="{ data }">
                <span :class="{ 'broadcast-delivery-error': data.last_error }">{{ data.last_error || "—" }}</span>
              </template>
            </Column>
          </DataTable>
        </div>
      </template>
    </Dialog>
    <Dialog
      v-model:visible="confirmOpen"
      modal
      header="Confirm all-team broadcast"
      :style="{ width: 'min(520px,calc(100vw - 32px))' }"
      :closable="!sending"
    >
      <div class="broadcast-confirm-content">
        <i class="pi pi-exclamation-triangle" />
        <div>
          <strong>Are you sure?</strong>
          <p>
            This message will be sent to
            <b>{{ chosenChannel?.display_name }} (#{{ form.channel_name }})</b>
            in every active team.
          </p>
        </div>
      </div>
      <template #footer>
        <PrimeButton
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="sending"
          @click="confirmOpen = false"
        />
        <PrimeButton
          label="Yes, send to all teams"
          severity="warn"
          icon="pi pi-send"
          :loading="sending"
          @click="send"
        />
      </template>
    </Dialog>
  </section>
</template>
