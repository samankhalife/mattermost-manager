<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import DataTable from "primevue/datatable";
import DatePicker from "primevue/datepicker";
import Column from "primevue/column";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import PrimeButton from "primevue/button";
import Rating from "primevue/rating";
import Tag from "primevue/tag";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
import { useOperationToast } from "../../composables/useOperationToast";
import { surveysApi } from "../../surveys/api";
import type {
  SurveyResponse,
  SurveyResponseRevision,
  SurveyType,
} from "../../surveys/types";

type ResponseRow = SurveyResponse & {
  conversation?: string;
  survey_id?: number;
  user_id?: string;
};
type FilterOption = { label: string; value: number };
type DatePreset = "all" | "last_7_days" | "last_30_days" | "custom";

const props = defineProps<{
  surveyType: Extract<SurveyType, "conversation_csat" | "general">;
}>();
const toast = useOperationToast();
const rows = ref<ResponseRow[]>([]);
const loading = ref(true);
const filterOptionsLoading = ref(false);
const exporting = ref(false);
const error = ref("");
const page = ref(1);
const perPage = ref(25);
const total = ref(0);
const totalPages = ref(0);
const score = ref<number>();
const search = ref("");
const resolverID = ref<number>();
const teamID = ref<number>();
const channelID = ref<number>();
const datePreset = ref<DatePreset>("all");
const dateFrom = ref<Date>();
const dateTo = ref<Date>();
const resolverOptions = ref<FilterOption[]>([]);
const teamOptions = ref<FilterOption[]>([]);
const channelOptions = ref<FilterOption[]>([]);
const revisions = ref<SurveyResponseRevision[]>([]);
const revisionOpen = ref(false);
const isConversation = computed(() => props.surveyType === "conversation_csat");
const title = computed(() =>
  isConversation.value
    ? "Conversation Survey Responses"
    : "Campaign Survey Responses",
);
const description = computed(() =>
  isConversation.value
    ? "Review CSAT ratings collected after customer conversations."
    : "Review ratings collected from general survey campaigns.",
);
const searchPlaceholder = computed(() =>
  isConversation.value
    ? "Search by user, channel, or conversation"
    : "Search by user, channel, or campaign",
);
const averageScore = computed(() => {
  if (!rows.value.length) return "—";
  const total = rows.value.reduce((sum, row) => sum + row.score, 0);
  return (total / rows.value.length).toFixed(1);
});
const changedCount = computed(
  () => rows.value.filter((response) => response.changed).length,
);
const contextCount = computed(() => {
  const values = rows.value.map((row) =>
    isConversation.value ? row.resolver : row.campaign_name,
  );
  return new Set(values.filter(Boolean)).size;
});
const contextMetricLabel = computed(() =>
  isConversation.value ? "Resolvers" : "Campaigns",
);
const datePresetOptions = [
  { label: "All time", value: "all" },
  { label: "Last 7 days", value: "last_7_days" },
  { label: "Last 30 days", value: "last_30_days" },
  { label: "Custom range", value: "custom" },
];
const activeFilterCount = computed(() =>
  [
    search.value.trim(),
    score.value,
    resolverID.value,
    teamID.value,
    channelID.value,
    datePreset.value !== "all" ? datePreset.value : undefined,
  ].filter(Boolean).length,
);

function customRangeTimestamp(value: Date, end: boolean) {
  const result = new Date(value);
  result.setHours(0, 0, 0, 0);
  if (end) result.setDate(result.getDate() + 1);
  return result.toISOString();
}
function filterQuery(includePagination = false) {
  const query = new URLSearchParams({ type: props.surveyType });
  if (includePagination) {
    query.set("page", String(page.value));
    query.set("per_page", String(perPage.value));
  }
  if (score.value) query.set("score", String(score.value));
  if (search.value.trim()) query.set("search", search.value.trim());
  if (resolverID.value) query.set("resolver_id", String(resolverID.value));
  if (teamID.value) query.set("team_id", String(teamID.value));
  if (channelID.value) query.set("channel_id", String(channelID.value));
  if (datePreset.value === "last_7_days" || datePreset.value === "last_30_days") {
    query.set("date_preset", datePreset.value);
  } else if (datePreset.value === "custom") {
    if (dateFrom.value) query.set("from", customRangeTimestamp(dateFrom.value, false));
    if (dateTo.value) query.set("to", customRangeTimestamp(dateTo.value, true));
  }
  return query;
}
function applyFilters() {
  page.value = 1;
  void load();
}
function resetFilters() {
  search.value = "";
  score.value = undefined;
  resolverID.value = undefined;
  teamID.value = undefined;
  channelID.value = undefined;
  datePreset.value = "all";
  dateFrom.value = undefined;
  dateTo.value = undefined;
  page.value = 1;
  void load();
}
async function loadFilterOptions() {
  filterOptionsLoading.value = true;
  try {
    const response = await surveysApi.responseFilterOptions(
      new URLSearchParams({ type: props.surveyType }).toString(),
    );
    resolverOptions.value = (response.data.resolvers ?? []).map((item) => ({ label: item.name, value: item.id }));
    teamOptions.value = (response.data.teams ?? []).map((item) => ({ label: item.name, value: item.id }));
    channelOptions.value = (response.data.channels ?? []).map((item) => ({ label: item.name, value: item.id }));
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Response filter options are unavailable.",
      "Unable to load filters",
    );
  } finally {
    filterOptionsLoading.value = false;
  }
}

async function load() {
  loading.value = true;
  try {
    const query = filterQuery(true);
    const response = await surveysApi.responses(query.toString());
    rows.value = response.data ?? [];
    page.value = response.meta?.page ?? page.value;
    perPage.value = response.meta?.per_page ?? perPage.value;
    total.value = response.meta?.total ?? rows.value.length;
    totalPages.value = response.meta?.total_pages ?? 0;
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Responses unavailable";
  } finally {
    loading.value = false;
  }
}
async function exportResponses() {
  if (exporting.value) return;
  exporting.value = true;
  try {
    const query = filterQuery();
    const { blob, filename } = await surveysApi.exportResponses(query.toString());
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    try {
      link.href = url;
      link.download = filename || `${props.surveyType}-responses.csv`;
      link.style.display = "none";
      document.body.appendChild(link);
      link.click();
    } finally {
      link.remove();
      URL.revokeObjectURL(url);
    }
    toast.success("The filtered responses were downloaded.", "Responses exported");
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to export responses.",
      "Export failed",
    );
  } finally {
    exporting.value = false;
  }
}
async function history(id: number) {
  revisions.value = (await surveysApi.revisions(id)).data ?? [];
  revisionOpen.value = true;
}
function contextName(row: ResponseRow) {
  return (
    row.campaign_name ||
    row.conversation ||
    `${isConversation.value ? "Conversation" : "Survey"} #${row.survey_id ?? row.id}`
  );
}
function userName(row: ResponseRow) {
  return row.user || row.pseudonymous_user || row.user_id || "Protected user";
}
function formatDate(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(date);
}
function scoreSeverity(value: number): "danger" | "warn" | "success" {
  if (value <= 2) return "danger";
  if (value === 3) return "warn";
  return "success";
}
function scoreLabel(value: number) {
  if (value <= 2) return "Low";
  if (value === 3) return "Neutral";
  return "Positive";
}
onMounted(() => {
  void Promise.all([load(), loadFilterOptions()]);
});
</script>

<template>
  <section class="survey-responses-page">
    <div class="page-heading page-heading--actions survey-responses-heading">
      <div>
        <p class="eyebrow">
          {{ isConversation ? "Conversation Surveys" : "Campaign Surveys" }}
        </p>
        <h1>{{ title }}</h1>
        <p class="muted">{{ description }}</p>
      </div>
      <PrimeButton
        label="Export responses"
        icon="pi pi-download"
        outlined
        :loading="exporting"
        :disabled="!rows.length || exporting"
        @click="exportResponses"
      />
    </div>

    <div class="survey-response-metrics" aria-label="Response summary">
      <article class="survey-response-metric">
        <span class="survey-response-metric__icon"><i class="pi pi-inbox" /></span>
        <div><small>Responses shown</small><strong>{{ rows.length }}</strong></div>
      </article>
      <article class="survey-response-metric">
        <span class="survey-response-metric__icon"><i class="pi pi-star" /></span>
        <div><small>Average score</small><strong>{{ averageScore }}</strong></div>
      </article>
      <article class="survey-response-metric">
        <span class="survey-response-metric__icon"><i class="pi pi-history" /></span>
        <div><small>Updated ratings</small><strong>{{ changedCount }}</strong></div>
      </article>
      <article class="survey-response-metric">
        <span class="survey-response-metric__icon">
          <i :class="isConversation ? 'pi pi-user' : 'pi pi-megaphone'" />
        </span>
        <div><small>{{ contextMetricLabel }}</small><strong>{{ contextCount }}</strong></div>
      </article>
    </div>

    <div class="survey-responses-card">
      <div class="survey-responses-toolbar survey-responses-toolbar--advanced">
        <div class="survey-responses-search">
          <i class="pi pi-search" />
          <InputText
            v-model="search"
            :placeholder="searchPlaceholder"
            fluid
            @keyup.enter="applyFilters"
          />
        </div>
        <Select
          v-model="score"
          :options="[1, 2, 3, 4, 5]"
          show-clear
          placeholder="All ratings"
          class="survey-responses-score-filter"
        />
        <Select
          v-if="isConversation"
          v-model="resolverID"
          :options="resolverOptions"
          option-label="label"
          option-value="value"
          show-clear
          filter
          :loading="filterOptionsLoading"
          placeholder="All resolvers"
        />
        <Select
          v-model="teamID"
          :options="teamOptions"
          option-label="label"
          option-value="value"
          show-clear
          filter
          :loading="filterOptionsLoading"
          placeholder="All teams"
        />
        <Select
          v-model="channelID"
          :options="channelOptions"
          option-label="label"
          option-value="value"
          show-clear
          filter
          :loading="filterOptionsLoading"
          placeholder="All channels"
        />
        <Select
          v-model="datePreset"
          :options="datePresetOptions"
          option-label="label"
          option-value="value"
          placeholder="All time"
        />
        <template v-if="datePreset === 'custom'">
          <DatePicker
            v-model="dateFrom"
            date-format="yy-mm-dd"
            show-icon
            placeholder="From date"
            :max-date="dateTo"
          />
          <DatePicker
            v-model="dateTo"
            date-format="yy-mm-dd"
            show-icon
            placeholder="To date"
            :min-date="dateFrom"
          />
        </template>
        <div class="survey-responses-filter-actions">
          <PrimeButton
            :label="activeFilterCount ? `Apply filters (${activeFilterCount})` : 'Apply filters'"
            icon="pi pi-filter"
            @click="applyFilters"
          />
          <PrimeButton
            v-if="activeFilterCount"
            label="Reset"
            icon="pi pi-filter-slash"
            severity="secondary"
            outlined
            @click="resetFilters"
          />
        </div>
      </div>

      <Loading v-if="loading" />
      <div v-else-if="error" class="survey-responses-state">
        <ErrorState :message="error" @retry="load" />
      </div>
      <DataTable
        v-else
        :value="rows"
        striped-rows
        scrollable
        class="survey-responses-table"
      >
        <Column header="Score" style="min-width: 210px">
          <template #body="{ data }">
            <div class="survey-response-score">
              <Rating :model-value="data.score" readonly />
              <Tag
                :value="`${data.score}/5 · ${scoreLabel(data.score)}`"
                :severity="scoreSeverity(data.score)"
              />
            </div>
          </template>
        </Column>
        <Column :header="isConversation ? 'Conversation' : 'Campaign'" style="min-width: 190px">
          <template #body="{ data }">
            <div class="survey-response-primary">
              <span class="survey-response-entity-icon">
                <i :class="isConversation ? 'pi pi-comments' : 'pi pi-megaphone'" />
              </span>
              <div>
                <strong>{{ contextName(data) }}</strong>
                <small>{{ isConversation ? "CSAT response" : "Campaign response" }}</small>
              </div>
            </div>
          </template>
        </Column>
        <Column header="Customer" style="min-width: 210px">
          <template #body="{ data }">
            <div class="survey-response-stacked">
              <strong>{{ userName(data) }}</strong>
              <small>{{ data.team || "No team" }}</small>
            </div>
          </template>
        </Column>
        <Column header="Location" style="min-width: 180px">
          <template #body="{ data }">
            <div class="survey-response-stacked">
              <strong>{{ data.channel ? `#${data.channel}` : "No channel" }}</strong>
              <small>{{ data.team || "—" }}</small>
            </div>
          </template>
        </Column>
        <Column v-if="isConversation" header="Resolver" style="min-width: 150px">
          <template #body="{ data }">
            <span class="survey-response-person">
              <i class="pi pi-user" />{{ data.resolver || "Unassigned" }}
            </span>
          </template>
        </Column>
        <Column header="Submitted" style="min-width: 170px">
          <template #body="{ data }">
            <div class="survey-response-stacked survey-response-date">
              <strong>{{ formatDate(data.first_submitted_at) }}</strong>
              <small v-if="data.changed">Updated {{ formatDate(data.last_updated_at) }}</small>
              <small v-else>Original rating</small>
            </div>
          </template>
        </Column>
        <Column header="Status" style="min-width: 120px">
          <template #body="{ data }">
            <Tag
              :value="data.changed ? 'Revised' : 'Original'"
              :severity="data.changed ? 'info' : 'secondary'"
            />
          </template>
        </Column>
        <Column header="" frozen align-frozen="right" style="width: 74px">
          <template #body="{ data }">
            <PrimeButton
              v-if="data.changed"
              icon="pi pi-history"
              text
              rounded
              aria-label="View rating history"
              v-tooltip.left="'View rating history'"
              @click="history(data.id)"
            />
          </template>
        </Column>
        <template #empty>
          <div class="survey-responses-empty">
            <span><i class="pi pi-inbox" /></span>
            <strong>No responses found</strong>
            <p>
              {{
                activeFilterCount
                  ? "Try clearing or changing the current filters."
                  : isConversation
                    ? "Conversation CSAT responses will appear here after customers submit ratings."
                    : "Campaign responses will appear here after a survey campaign is launched."
              }}
            </p>
          </div>
        </template>
      </DataTable>
      <div class="survey-responses-pagination">
        <div>
          <strong>{{ total.toLocaleString() }}</strong>
          <span>filtered responses</span>
        </div>
        <label>
          <span>Rows per page</span>
          <Select
            v-model="perPage"
            :options="[25, 50, 100]"
            @change="page = 1; load()"
          />
        </label>
        <div class="survey-responses-pagination__actions">
          <PrimeButton
            icon="pi pi-chevron-left"
            severity="secondary"
            outlined
            :disabled="page <= 1 || loading"
            aria-label="Previous page"
            @click="page -= 1; load()"
          />
          <span>Page {{ page }} of {{ Math.max(totalPages, 1) }}</span>
          <PrimeButton
            icon="pi pi-chevron-right"
            severity="secondary"
            outlined
            :disabled="page >= totalPages || loading"
            aria-label="Next page"
            @click="page += 1; load()"
          />
        </div>
      </div>
    </div>

    <Dialog
      v-model:visible="revisionOpen"
      modal
      header="Rating history"
      class="survey-response-history-dialog"
    >
      <DataTable :value="revisions" striped-rows>
        <Column field="previous_score" header="Previous" />
        <Column field="new_score" header="New" />
        <Column header="Changed at">
          <template #body="{ data }">{{ formatDate(data.changed_at) }}</template>
        </Column>
        <Column field="source" header="Source" />
      </DataTable>
    </Dialog>
  </section>
</template>
