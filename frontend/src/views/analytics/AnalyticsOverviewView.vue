<script setup lang="ts">
import { computed, ref } from "vue";
import { useRouter } from "vue-router";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import PrimeButton from "primevue/button";
import PrimeTab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import AnalyticsChartCard from "../../components/analytics/AnalyticsChartCard.vue";
import AnalyticsKpiCard from "../../components/analytics/AnalyticsKpiCard.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import { useAuthStore } from "../../auth/store";
import {
  analyticsAttentionTarget,
  analyticsBreakdownTarget,
  analyticsRiskTarget,
  type AnalyticsRisk,
} from "../../analytics/drilldown";
import { useOperationsAnalytics } from "../../analytics/useOperationsAnalytics";
import type { OperationsBreakdownRow } from "../../analytics/operations";

const page = useOperationsAnalytics();
const router = useRouter();
const auth = useAuthStore();
const breakdownTab = ref<OperationsBreakdownRow["scope"]>("agent");
const attentionRefreshing = ref(false);
const cards = [
  ["Active", "open", "pi pi-inbox", "open"],
  ["Waiting", "waiting", "pi pi-clock", "waiting"],
  ["Incidents", "incident", "pi pi-exclamation-triangle", "incident"],
  ["Unread", "unread", "pi pi-comment", "unread"],
  ["Avg first reply", "first_reply_average", "pi pi-stopwatch", ""],
  ["SLA risk", "sla_risk", "pi pi-shield", "sla"],
] as const;
const breakdown = computed(() =>
  (page.data.value?.breakdown ?? []).filter((row) => row.scope === breakdownTab.value),
);
const healthSeverity = computed(() =>
  page.data.value?.health === "critical"
    ? "danger"
    : page.data.value?.health === "attention"
      ? "warn"
      : page.data.value?.health === "healthy"
        ? "success"
        : "secondary",
);
const healthLabel = computed(() =>
  page.data.value?.health === "critical"
    ? "Critical"
    : page.data.value?.health === "attention"
      ? "Needs attention"
      : page.data.value?.health === "healthy"
        ? "Healthy"
        : "Data unavailable",
);
const healthIcon = computed(() =>
  page.data.value?.health === "critical"
    ? "pi pi-exclamation-circle"
    : page.data.value?.health === "attention"
      ? "pi pi-bell"
      : page.data.value?.health === "healthy"
        ? "pi pi-check-circle"
        : "pi pi-question-circle",
);
function openTarget(target: ReturnType<typeof analyticsRiskTarget>) {
  if (!auth.canView("operations.notifier.view")) return;
  void router.push({ path: target.path, query: target.query });
}
function drilldown(filter: string) {
  if (!filter) return;
  openTarget(analyticsRiskTarget(filter as AnalyticsRisk));
}
function openAttention(id: number) {
  if (!auth.canView("operations.notifier.view")) return;
  const target = analyticsAttentionTarget(id);
  void router.push({ path: target.path, query: target.query });
}
function openBreakdown(row: OperationsBreakdownRow) {
  if (!auth.canView("operations.notifier.view")) return;
  const target = analyticsBreakdownTarget(row.scope, row.dimension_id);
  void router.push({ path: target.path, query: target.query });
}
async function refreshAttention() {
  if (attentionRefreshing.value) return;
  attentionRefreshing.value = true;
  try {
    await page.refreshAttention();
  } catch (cause) {
    page.errors.attention =
      cause instanceof Error ? cause.message : "Unable to refresh attention items.";
  } finally {
    attentionRefreshing.value = false;
  }
}
function attentionReason(reason: string) {
  const labels: Record<string, string> = {
    incident: "Active incident",
    resolution_sla_breach: "Full resolution SLA breached",
    first_reply_sla_breach: "First reply SLA breached",
    unanswered: "Unanswered conversation",
    waiting: "Waiting for action",
    unassigned: "Unassigned conversation",
  };
  return labels[reason] ?? reason.replaceAll("_", " ").replace(/^./, (value) => value.toUpperCase());
}
function age(seconds?: number) {
  if (!seconds) return "—";
  const hours = Math.floor(seconds / 3600);
  return hours >= 24 ? `${Math.floor(hours / 24)}d ${hours % 24}h` : `${hours}h ${Math.floor((seconds % 3600) / 60)}m`;
}
function formatSeconds(value?: number | null) {
  if (value == null) return "Not available";
  return value >= 60 ? `${Math.floor(value / 60)}m ${Math.round(value % 60)}s` : `${Math.round(value)}s`;
}
</script>

<template>
  <section class="analytics-operations-page">
    <div class="analytics-heading-row">
      <div class="page-heading">
        <p class="eyebrow">Analytics</p>
        <h1>Operations health</h1>
        <p class="muted">Monitor backlog, response risk, and where the team needs to act next.</p>
      </div>
    </div>

    <Loading v-if="page.loading.value && !page.data.value" />
    <ErrorState v-else-if="page.error.value && !page.data.value" :message="page.error.value" @retry="page.load" />
    <template v-else>
      <section class="analytics-health-summary" :class="`is-${Object.values(page.errors).some(Boolean) ? 'attention' : page.data.value?.health || 'unknown'}`">
        <span><i :class="Object.values(page.errors).some(Boolean) ? 'pi pi-info-circle' : healthIcon" /></span>
        <div>
          <strong>{{ Object.values(page.errors).some(Boolean) ? 'Some operational data is unavailable' : `Operations ${healthLabel.toLowerCase()}` }}</strong>
          <p>{{ Object.values(page.errors).some(Boolean) ? 'Available sections remain visible.' : page.data.value?.health_reason || 'The operations summary is unavailable, so health cannot be determined.' }}</p>
        </div>
        <PrimeButton v-if="Object.values(page.errors).some(Boolean)" label="Retry" severity="secondary" outlined size="small" @click="page.load" />
      </section>

      <div class="analytics-kpi-grid analytics-kpi-grid--six">
        <button v-for="card in cards" :key="card[1]" type="button" class="analytics-kpi-button" :disabled="!card[3] || !auth.canView('operations.notifier.view')" @click="drilldown(card[3])">
          <AnalyticsKpiCard :label="card[0]" :metric="page.data.value?.metrics?.[card[1]]" :icon="card[2]" />
        </button>
      </div>

      <div class="analytics-chart-grid">
        <AnalyticsChartCard title="Conversation flow" :series="page.data.value?.flow" />
        <AnalyticsChartCard title="Open backlog" :series="page.data.value?.backlog" />
      </div>

      <section class="analytics-table-card analytics-attention-card">
        <header>
          <div><p class="eyebrow">Act now</p><h2>Attention required</h2></div>
          <div class="analytics-attention-header-actions">
            <Tag :value="`${page.data.value?.attention?.length || 0} items`" severity="warn" />
            <PrimeButton
              label="Refresh"
              icon="pi pi-refresh"
              size="small"
              severity="secondary"
              outlined
              :loading="attentionRefreshing"
              :disabled="attentionRefreshing"
              @click="refreshAttention"
            />
          </div>
        </header>
        <ErrorState v-if="page.errors.attention" :message="page.errors.attention" @retry="refreshAttention" />
        <div v-if="!page.data.value?.attention?.length" class="analytics-inline-empty"><i class="pi pi-check-circle" /><strong>No urgent conversations</strong><span>No SLA, incident, unread, or waiting risk was returned for this period.</span></div>
        <div v-else class="analytics-attention-list">
          <article v-for="item in page.data.value.attention" :key="item.notification_id">
            <span class="analytics-attention-icon" :class="item.priority <= 2 ? 'is-critical' : 'is-warning'"><i class="pi pi-bell" /></span>
            <div><strong>{{ attentionReason(item.reason) }}</strong><p>{{ item.sender }} · {{ item.team || 'Unknown team' }} / #{{ item.channel || 'channel' }}</p><small>{{ item.assignee || 'Unassigned' }} · {{ age(item.age_seconds) }}</small></div>
            <div class="analytics-attention-actions"><PrimeButton label="Open" icon="pi pi-comments" size="small" text @click="openAttention(item.notification_id)" /><PrimeButton v-if="item.thread_url" as="a" icon="pi pi-external-link" size="small" text :href="item.thread_url" target="_blank" rel="noopener noreferrer" aria-label="Open Mattermost thread" /></div>
          </article>
        </div>
      </section>

      <section class="analytics-table-card analytics-breakdown-card">
        <header><div><p class="eyebrow">Operational detail</p><h2>Workload and risk breakdown</h2></div></header>
        <Tabs v-model:value="breakdownTab" class="analytics-tabs"><TabList><PrimeTab value="agent">Agents</PrimeTab><PrimeTab value="team">Teams</PrimeTab><PrimeTab value="channel">Channels</PrimeTab></TabList></Tabs>
        <div v-if="!breakdown.length" class="analytics-inline-empty">No breakdown data is available for this scope.</div>
        <DataTable v-else :value="breakdown" striped-rows scrollable removable-sort>
          <Column field="name" header="Dimension" sortable><template #body="{ data }"><button type="button" class="analytics-dimension-link" :aria-label="`Open ${data.name} conversations`" @click="openBreakdown(data)">{{ data.name }}</button><Tag v-if="data.sample_count < 5" value="Low sample" severity="secondary" /></template></Column>
          <Column field="open" header="Open" sortable />
          <Column field="waiting" header="Waiting" sortable />
          <Column field="unanswered" header="Unanswered" sortable />
          <Column field="incident" header="Incident" sortable />
          <Column field="first_reply_sla_breaches" header="SLA breaches" sortable />
          <Column field="first_reply_average_seconds" header="First reply" sortable><template #body="{ data }">{{ formatSeconds(data.first_reply_average_seconds) }}</template></Column>
          <Column field="resolved" header="Resolved" sortable />
          <Column field="sample_count" header="Sample" sortable />
        </DataTable>
      </section>
    </template>
  </section>
</template>
