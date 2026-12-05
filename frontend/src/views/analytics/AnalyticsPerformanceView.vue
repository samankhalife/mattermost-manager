<script setup lang="ts">
import { ref } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import PrimeTab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import AnalyticsChartCard from "../../components/analytics/AnalyticsChartCard.vue";
import AnalyticsDataFreshness from "../../components/analytics/AnalyticsDataFreshness.vue";
import AnalyticsFilterBar from "../../components/analytics/AnalyticsFilterBar.vue";
import AnalyticsKpiCard from "../../components/analytics/AnalyticsKpiCard.vue";
import AnalyticsRankingTable from "../../components/analytics/AnalyticsRankingTable.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import { formatDurationSeconds } from "../../analytics/duration";
import { useAnalyticsPage } from "../../analytics/useAnalyticsPage";
import type { PerformanceResponse } from "../../analytics/types";
const page = useAnalyticsPage<PerformanceResponse>(
  "/api/v1/analytics/performance/summary",
  "performance",
);
const tab = ref("summary");
const metrics = [
  ["First Reply Time Average", "first_reply_average", "seconds"],
  ["Full Resolution Time Average", "resolution_average", "seconds"],
  ["Resolved Threads Count", "resolved_threads", "count"],
  ["First Reply SLA Errors", "first_reply_sla_errors", "count"],
  ["Resolution SLA Errors", "resolution_sla_errors", "count"],
] as const;
const rankingGroups = [
  {
    key: "first_reply",
    high: "Slowest average first reply",
    low: "Fastest average first reply",
    unit: "seconds",
    empty: "No measured first replies are available for agents or teams in this period.",
  },
  {
    key: "resolution",
    high: "Longest average resolution",
    low: "Shortest average resolution",
    unit: "seconds",
    empty: "No archived conversations have enough resolution samples in this period.",
  },
  {
    key: "resolved_threads",
    high: "Most archived threads",
    low: "Least archived threads",
    unit: "count",
    empty: "No archived conversations qualify for ranking in this period.",
  },
] as const;
</script>
<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Analytics</p>
      <h1>Performance & SLA</h1>
      <p class="muted">
        Agent performance, team output, and SLA compliance reporting.
      </p>
    </div>
    <AnalyticsDataFreshness
      v-if="page.data.value"
      :data-through="page.data.value.data_through"
      :generated-at="page.data.value.generated_at"
      :timezone="page.data.value.timezone || page.filters.timezone"
      :loading="page.loading.value"
      @refresh="page.refresh"
    />
    <AnalyticsFilterBar
      :model-value="page.filters"
      :options="page.options.value"
      @update:model-value="Object.assign(page.filters, $event)"
      :loading="page.loading.value"
      :exporting="page.exporting.value"
      @apply="page.apply"
      @reset="page.reset"
      @export="page.createExport"
    />
    <Tabs v-model:value="tab" class="analytics-tabs">
      <TabList>
        <PrimeTab value="summary">Summary</PrimeTab>
        <PrimeTab value="agents">Agent Performance</PrimeTab>
        <PrimeTab value="teams">Team Output</PrimeTab>
        <PrimeTab value="sla">SLA Errors</PrimeTab>
      </TabList>
    </Tabs>
    <Loading v-if="page.loading.value && !page.data.value" />
    <ErrorState
      v-else-if="page.error.value && !page.data.value"
      :message="page.error.value"
      @retry="page.load"
    />
    <template v-else>
      <ErrorState v-if="page.error.value" :message="page.error.value" @retry="page.load" />
      <p v-if="page.filters.compare" class="muted">Summary KPI cards compare the selected period with the immediately preceding equal-length period. Charts, tables, and rankings show the selected period only.</p>
      <div v-if="tab === 'summary'" class="analytics-kpi-grid">
        <AnalyticsKpiCard
          v-for="item in metrics"
          :key="item[1]"
          :label="item[0]"
          :metric="
            page.data.value?.metrics?.[item[1]]
              ? {
                  ...page.data.value.metrics[item[1]],
                  unit: page.data.value.metrics[item[1]].unit || item[2],
                }
              : undefined
          "
        />
      </div>
      <div v-if="tab === 'summary'" class="analytics-chart-grid">
        <AnalyticsChartCard
          title="First Reply Time (AVG)"
          :series="page.data.value?.trends?.first_reply"
        />
        <AnalyticsChartCard
          title="Resolution Time (AVG)"
          :series="page.data.value?.trends?.resolution"
        />
        <AnalyticsChartCard
          title="Resolved Threads per Period"
          :series="page.data.value?.trends?.resolved_threads"
        />
        <AnalyticsChartCard
          title="SLA Errors per Period"
          :series="page.data.value?.trends?.sla_errors"
        />
      </div>
      <template v-if="tab === 'agents'">
        <section class="analytics-table-card">
          <h2>Owned Threads per Agent</h2>
          <DataTable
            :value="page.data.value?.owned_threads || []"
            striped-rows
            scrollable
          >
            <Column field="name" header="Agent" />
            <Column field="active_owned" header="Active Owned" />
            <Column field="waiting" header="Waiting" />
            <Column field="incident" header="Incident" />
            <Column field="resolved" header="Resolved" />
            <Column field="first_reply_average" header="Avg First Reply"><template #body="{ data }">{{ formatDurationSeconds(data.first_reply_average) }}</template></Column>
            <Column field="resolution_average" header="Avg Resolution"><template #body="{ data }">{{ formatDurationSeconds(data.resolution_average) }}</template></Column>
            <Column field="sla_errors" header="SLA Errors" />
          </DataTable>
        </section> </template
      ><template v-else-if="tab === 'teams'">
        <section class="analytics-table-card">
          <h2>Team Output</h2>
          <DataTable
            :value="page.data.value?.dimensions || []"
            striped-rows
            scrollable
          >
            <Column field="name" header="Team" />
            <Column field="conversations" header="Conversations" />
            <Column field="resolved" header="Resolved" />
            <Column field="first_reply_average" header="First Reply"><template #body="{ data }">{{ formatDurationSeconds(data.first_reply_average) }}</template></Column>
            <Column field="resolution_average" header="Resolution"><template #body="{ data }">{{ formatDurationSeconds(data.resolution_average) }}</template></Column>
            <Column field="sla_errors" header="SLA Errors" />
          </DataTable>
        </section>
      </template>
      <div v-else-if="tab === 'sla'" class="analytics-chart-grid">
        <AnalyticsChartCard
          title="First Reply SLA Breaches"
          :series="page.data.value?.trends?.first_reply_sla_errors"
        />
        <AnalyticsChartCard
          title="Resolution SLA Breaches"
          :series="page.data.value?.trends?.resolution_sla_errors"
        />
      </div>
      <p
        v-if="tab === 'summary' && page.filters.lifecycle === 'current'"
        class="muted"
      >
        Resolution and archived-thread rankings require Threads to be set to Archived or All.
      </p>
      <section v-if="tab === 'summary'" class="analytics-rankings">
        <template v-for="group in rankingGroups" :key="group.key">
          <AnalyticsRankingTable
            v-if="page.filters.lifecycle !== 'current' || group.key === 'first_reply'"
            :title="group.high"
            :rows="page.data.value?.rankings?.[group.key]?.highest"
            :value-unit="group.unit"
            :empty-message="group.empty"
          />
          <AnalyticsRankingTable
            v-if="page.filters.lifecycle !== 'current' || group.key === 'first_reply'"
            :title="group.low"
            :rows="page.data.value?.rankings?.[group.key]?.lowest"
            :value-unit="group.unit"
            :empty-message="group.empty"
          />
        </template>
      </section>
    </template>
  </section>
</template>
