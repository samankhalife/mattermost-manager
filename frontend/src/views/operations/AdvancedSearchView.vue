<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import InputText from "primevue/inputtext";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import DatePicker from "primevue/datepicker";
import { apiFetch } from "../../api/client";
import { readAdvancedSearchDrilldown } from "../../analytics/drilldown";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import NotifierResultsTable from "../../components/NotifierResultsTable.vue";
import type {
  NotifierAgent,
  NotifierRow,
  NotifierVisibleColumns,
} from "../../notifier/types";

const props = withDefaults(
  defineProps<{ fixedSection?: string; title?: string }>(),
  { fixedSection: "", title: "Advanced Search" },
);
type Option = { label: string; value: string | number };
type SearchMeta = {
  total: number;
  total_pages: number;
  from: number;
  to: number;
};
type FilterOptionsResponse = {
  data: {
    teams: Option[];
    channels: Option[];
    agents: Option[];
    products: Option[];
    tags: Option[];
  };
};
const router = useRouter();
const route = useRoute();
const initialDrilldown = readAdvancedSearchDrilldown(route.query);
const rows = ref<NotifierRow[]>([]);
const options = ref<{
  teams: Option[];
  channels: Option[];
  agents: Option[];
  products: Option[];
  tags: Option[];
}>({ teams: [], channels: [], agents: [], products: [], tags: [] });
const agents = ref<NotifierAgent[]>([]);
const selected = ref(new Set<number>());
const loading = ref(true);
const error = ref("");
const page = ref(1);
const perPage = ref<25 | 50 | 100>(25);
const meta = ref<SearchMeta>({ total: 0, total_pages: 1, from: 0, to: 0 });
const columns: NotifierVisibleColumns = {
  message: true,
  acknowledged: false,
  assigned: false,
  product: false,
};
const f = reactive({
  search: "",
  notification_id: initialDrilldown.notificationID?.toString() ?? "",
  thread_id: initialDrilldown.threadID ?? "",
  team_id: initialDrilldown.teamID ?? "",
  channel_id: initialDrilldown.channelID ?? "",
  assigned_to: initialDrilldown.assignedTo ?? "",
  archived: props.fixedSection === "archived" ? "true" : initialDrilldown.archived ?? "",
  incident: "",
  unread: initialDrilldown.unreadOnly ?? "",
  first_reply_sla: initialDrilldown.firstReplySLA ?? "",
  date_from: undefined as Date | undefined,
  date_to: undefined as Date | undefined,
});
function formatDate(value: Date) {
  const year = value.getFullYear();
  const month = String(value.getMonth() + 1).padStart(2, "0");
  const day = String(value.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

const booleanOptions = {
  archived: [
    { label: "Active", value: "false" },
    { label: "Archived", value: "true" },
  ],
  incident: [
    { label: "Incident", value: "true" },
    { label: "Normal", value: "false" },
  ],
};

async function load() {
  loading.value = true;
  try {
    const q = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
      section: props.fixedSection || "all",
    });
    Object.entries(f).forEach(([key, value]) => {
      if (key === "date_from" || key === "date_to") return;
      if (value) q.set(key, String(value));
    });
    if (f.date_from) q.set("date_from", formatDate(f.date_from));
    if (f.date_to) q.set("date_to", formatDate(f.date_to));
    q.set("timezone", Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
    const response = await apiFetch<{ data: NotifierRow[]; meta: SearchMeta }>(
      `/api/v1/notifier/advanced?${q}`,
    );
    rows.value = response.data ?? [];
    meta.value = response.meta;
    selected.value = new Set();
    error.value = "";
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Search unavailable";
  } finally {
    loading.value = false;
  }
}
async function loadOptions() {
  const response = await apiFetch<FilterOptionsResponse>(
    "/api/v1/notifier/filter-options",
  );
  options.value = response.data;
}
async function loadAgents() {
  if (agents.value.length) return;
  const response = await apiFetch<{ data: NotifierAgent[] }>(
    "/api/v1/notifier/agents",
  );
  agents.value = response.data ?? [];
}
function search() {
  page.value = 1;
  void load();
}
function clear() {
  Object.assign(f, {
    search: "",
    notification_id: "",
    thread_id: "",
    team_id: "",
    channel_id: "",
    assigned_to: "",
    archived: props.fixedSection === "archived" ? "true" : "",
    incident: "",
    unread: "",
    first_reply_sla: "",
    date_from: undefined,
    date_to: undefined,
  });
  search();
}
function toggle(id: number) {
  const next = new Set(selected.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selected.value = next;
}
function toggleAll() {
  selected.value =
    selected.value.size === rows.value.length
      ? new Set()
      : new Set(rows.value.map((row) => row.id));
}
function openConversation(row: NotifierRow) {
  if (row.is_archived) {
    localStorage.setItem(
      "mattermost-manager:archived:view-state:v1",
      JSON.stringify({
        viewMode: "conversation",
        threadID: row.id,
        section: "all",
        page: 1,
        perPage: 25,
        search: "",
        scrollPositions: {},
      }),
    );
    void router.push("/archived");
    return;
  }
  const tab =
    row.workflow_status === "waiting"
      ? "waiting"
      : row.workflow_status === "incident" || row.is_incident
        ? "incident"
        : "normal";
  localStorage.setItem(
    "mattermost-manager:notifier:view-state:v1",
    JSON.stringify({
      viewMode: "conversation",
      threadID: row.id,
      section: "all",
      tab,
      page: 1,
      perPage: 25,
      search: "",
      scrollPositions: {},
    }),
  );
  void router.push("/notifier");
}
function changePage(value: number) {
  page.value = value;
  void load();
}
function changePerPage(value: number) {
  perPage.value = value as 25 | 50 | 100;
  search();
}
onMounted(() => {
  void Promise.all([loadOptions(), loadAgents()]);
  void load();
});
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">
        Operations
      </p>
      <h1>{{ title }}</h1>
    </div>
    <Card
      v-if="!fixedSection"
      class="advanced-filters prime-advanced-filters"
    >
      <h2>Filters</h2>
      <div class="filter-grid">
        <InputText
          v-model="f.search"
          placeholder="Sender or message"
          fluid
          @keyup.enter="search"
        />
        <InputText
          v-model="f.notification_id"
          placeholder="Notification ID"
          inputmode="numeric"
          fluid
          @keyup.enter="search"
        />
        <InputText
          v-model="f.thread_id"
          placeholder="Mattermost Thread ID"
          fluid
          @keyup.enter="search"
        />
        <Select
          v-model="f.team_id"
          :options="options.teams"
          option-label="label"
          option-value="value"
          filter
          show-clear
          placeholder="All teams"
          fluid
        />
        <Select
          v-model="f.channel_id"
          :options="options.channels"
          option-label="label"
          option-value="value"
          filter
          show-clear
          placeholder="All channels"
          fluid
        />
        <Select
          v-model="f.assigned_to"
          :options="options.agents"
          option-label="label"
          option-value="value"
          filter
          show-clear
          placeholder="All assignees"
          fluid
        />
        <Select
          v-model="f.archived"
          :options="booleanOptions.archived"
          option-label="label"
          option-value="value"
          show-clear
          placeholder="Active or archived"
          fluid
        />
        <Select
          v-model="f.incident"
          :options="booleanOptions.incident"
          option-label="label"
          option-value="value"
          show-clear
          placeholder="Incident or normal"
          fluid
        />
        <Select
          v-model="f.unread"
          :options="[
            { label: 'Unread only', value: 'true' },
            { label: 'Read only', value: 'false' },
          ]"
          option-label="label"
          option-value="value"
          show-clear
          placeholder="Read state"
          fluid
        />
        <Select
          v-model="f.first_reply_sla"
          :options="[
            { label: 'First-reply SLA breached', value: 'first_reply_breached' },
            { label: 'Full-resolution SLA breached', value: 'resolution_breached' },
          ]"
          option-label="label"
          option-value="value"
          show-clear
          placeholder="SLA breach"
          fluid
        />
        <DatePicker
          v-model="f.date_from"
          date-format="yy-mm-dd"
          show-icon
          show-button-bar
          placeholder="From date"
          :max-date="f.date_to"
          fluid
        />
        <DatePicker
          v-model="f.date_to"
          date-format="yy-mm-dd"
          show-icon
          show-button-bar
          placeholder="To date"
          :min-date="f.date_from"
          fluid
        />
      </div>
      <div class="advanced-filter-actions">
        <PrimeButton
          label="Search"
          icon="pi pi-search"
          @click="search"
        />
        <PrimeButton
          label="Clear"
          icon="pi pi-times"
          severity="secondary"
          outlined
          @click="clear"
        />
      </div>
    </Card>
    <Card class="notifier-card advanced-results">
      <Loading v-if="loading && !rows.length" />
      <ErrorState
        v-else-if="error && !rows.length"
        :message="error"
        @retry="load"
      />
      <template v-else>
        <NotifierResultsTable
          :rows="rows"
          :selected="selected"
          state-key="mattermost-manager-advanced-search-table-v1"
          :columns="columns"
          :agents="agents"
          :editable="false"
          :actions-width="'8rem'"
          show-thread-state
          @toggle="toggle"
          @toggle-all="toggleAll"
          @conversation="openConversation"
        >
          <template #actions="{ row }">
            <div class="notifier-primary-actions advanced-search-row-actions">
              <PrimeButton
                v-if="row.thread_url"
                v-tooltip.top="'Open Mattermost Thread'"
                as="a"
                icon="pi pi-comments"
                size="small"
                rounded
                aria-label="Open Mattermost Thread"
                :href="row.thread_url"
                target="_blank"
                rel="noopener noreferrer"
              />
              <PrimeButton
                v-tooltip.top="'Open in Notifier or Archive'"
                icon="pi pi-comment"
                size="small"
                rounded
                aria-label="Open internal thread"
                @click="openConversation(row)"
              />
            </div>
          </template>
        </NotifierResultsTable>
        <EntityListFooter
          :page="page"
          :per-page="perPage"
          :total="meta.total"
          :total-pages="meta.total_pages"
          :from="meta.from"
          :to="meta.to"
          :loading="loading"
          @page="changePage"
          @per-page="changePerPage"
        />
      </template>
    </Card>
  </section>
</template>
