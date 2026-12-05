<script setup lang="ts">
import { computed, ref, watch } from "vue";
import PrimeChart from "primevue/chart";
import type { ChartOptions, TooltipItem } from "chart.js";
import { formatDurationSeconds } from "../../analytics/duration";
import type { Series, SeriesUnit } from "../../analytics/types";

const props = defineProps<{
  title: string;
  series?: Series;
  unavailable?: string;
}>();

const colors = ["#3b82f6", "#34d399", "#f59e0b", "#a78bfa", "#f87171"];
const selectedIndex = ref<number | null>(null);
const chartSeries = computed<Series>(() =>
  props.series && props.series.labels.length
    ? props.series
    : { labels: [], datasets: [] },
);
const hasData = computed(() =>
  chartSeries.value.datasets.some((dataset) =>
    dataset.data.some((value) => value != null && Number.isFinite(value)),
  ),
);
const unit = computed<SeriesUnit>(() => chartSeries.value.unit || "count");
const numericValues = computed(() =>
  chartSeries.value.datasets.flatMap((dataset) =>
    dataset.data.filter((value): value is number =>
      value != null && Number.isFinite(value),
    ),
  ),
);
const secondsMaximum = computed(() =>
  unit.value === "seconds" && numericValues.value.length
    ? Math.max(...numericValues.value)
    : undefined,
);
const selectedLabel = computed(() =>
  selectedIndex.value == null
    ? undefined
    : chartSeries.value.labels[selectedIndex.value],
);
watch(
  () => props.series,
  () => { selectedIndex.value = null; },
  { deep: true },
);
const selectedValues = computed(() =>
  selectedIndex.value == null
    ? []
    : chartSeries.value.datasets.map((dataset) => ({
        label: dataset.label,
        value: dataset.data[selectedIndex.value!] ?? null,
      })),
);

function formatValue(value: number | null) {
  if (value == null) return "No data";
  if (unit.value === "seconds") return formatDurationSeconds(value);
  if (unit.value === "percent") return `${value.toLocaleString()}%`;
  if (unit.value === "score") return value.toFixed(1);
  return value.toLocaleString();
}

const chartData = computed(() => ({
  labels: chartSeries.value.labels,
  datasets: chartSeries.value.datasets.map((dataset, index) => ({
    label: dataset.label,
    data: dataset.data,
    borderColor: dataset.color || colors[index % colors.length],
    backgroundColor: dataset.color || colors[index % colors.length],
    pointBackgroundColor: dataset.color || colors[index % colors.length],
    pointBorderColor: "#ffffff",
    pointBorderWidth: 1,
    pointRadius: dataset.data.map((value, pointIndex) => {
      if (value == null) return 0;
      if (pointIndex === selectedIndex.value) return 7;
      const sampleCount = dataset.data.filter((item) => item != null).length;
      return sampleCount === 1 ? 6 : 4;
    }),
    pointHoverRadius: 7,
    borderWidth: 2.5,
    tension: 0.2,
    spanGaps: false,
    fill: false,
  })),
}));

const chartOptions = computed<ChartOptions<"line">>(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: "index", intersect: false },
  plugins: {
    legend: {
      display: true,
      position: "top",
      align: "start",
      labels: { color: "#a1a1aa", usePointStyle: true, boxWidth: 8 },
    },
    tooltip: {
      mode: "index",
      intersect: false,
      callbacks: {
        title: (items: TooltipItem<"line">[]) => items[0]?.label || "",
        label: (item: TooltipItem<"line">) =>
          `${item.dataset.label || "Value"}: ${formatValue(
            item.raw == null ? null : Number(item.raw),
          )}`,
      },
    },
  },
  scales: {
    x: {
      grid: { display: false },
      ticks: { color: "#a1a1aa", maxRotation: 0, autoSkip: true },
      title: {
        display: true,
        text: chartSeries.value.xAxisTitle || "Period",
        color: "#a1a1aa",
      },
    },
    y: {
      beginAtZero: true,
      min: 0,
      suggestedMax:
        unit.value === "seconds" && secondsMaximum.value === 0 ? 1 : undefined,
      grid: { color: "rgba(161, 161, 170, 0.18)" },
      ticks: {
        color: "#a1a1aa",
        precision:
          unit.value === "count" ||
          (unit.value === "seconds" && (secondsMaximum.value ?? 0) < 60)
            ? 0
            : undefined,
        stepSize:
          unit.value === "seconds" && (secondsMaximum.value ?? 0) < 60
            ? 1
            : undefined,
        callback: (value) => formatValue(Number(value)),
      },
      title: {
        display: true,
        text: chartSeries.value.yAxisTitle || "Value",
        color: "#a1a1aa",
      },
    },
  },
}));

function selectPoint(event: { element?: { index?: number } }) {
  const index = event.element?.index;
  if (typeof index === "number") selectedIndex.value = index;
}

function moveSelection(direction: -1 | 1) {
  const count = chartSeries.value.labels.length;
  if (!count) return;
  const current = selectedIndex.value ?? (direction > 0 ? -1 : 0);
  selectedIndex.value = (current + direction + count) % count;
}
</script>

<template>
  <section
    class="analytics-chart-card"
    :aria-label="title"
  >
    <header>
      <h3>{{ title }}</h3>
      <p
        v-if="hasData"
        class="analytics-chart-description"
      >
        {{ chartSeries.xAxisTitle || "Period" }} by
        {{ chartSeries.yAxisTitle || "value" }}. Hover or select a point for exact values.
      </p>
    </header>
    <div
      v-if="unavailable"
      class="analytics-unavailable"
    >
      <i class="pi pi-info-circle" /><strong>Not configured</strong><span>{{ unavailable }}</span>
    </div>
    <div
      v-else-if="!hasData"
      class="analytics-empty"
    >
      No data for this period.
    </div>
    <template v-else>
      <div class="analytics-chart-canvas">
        <PrimeChart
          type="line"
          :data="chartData"
          :options="chartOptions"
          :canvas-props="{
            role: 'img',
            'aria-label': `${title}. ${chartSeries.xAxisTitle || 'Period'} by ${chartSeries.yAxisTitle || 'value'}`,
          }"
          @select="selectPoint"
        />
      </div>

      <div
        class="analytics-chart-navigation"
        aria-label="Chart point navigation"
      >
        <button
          type="button"
          @click="moveSelection(-1)"
        >
          <i class="pi pi-chevron-left" /> Previous
        </button>
        <span>{{ selectedLabel || "Select a chart point" }}</span>
        <button
          type="button"
          @click="moveSelection(1)"
        >
          Next <i class="pi pi-chevron-right" />
        </button>
      </div>

      <div
        v-if="selectedLabel"
        class="analytics-chart-selection"
        role="status"
        aria-live="polite"
      >
        <strong>{{ selectedLabel }}</strong>
        <span
          v-for="item in selectedValues"
          :key="item.label"
        >
          {{ item.label }}: <b>{{ formatValue(item.value) }}</b>
        </span>
      </div>

      <details class="analytics-chart-data">
        <summary>View chart data</summary>
        <div class="analytics-chart-data-scroll">
          <table :aria-label="`${title} data`">
            <thead>
              <tr>
                <th scope="col">
                  Period
                </th>
                <th
                  v-for="dataset in chartSeries.datasets"
                  :key="dataset.label"
                  scope="col"
                >
                  {{ dataset.label }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(label, index) in chartSeries.labels"
                :key="label"
              >
                <th scope="row">
                  {{ label }}
                </th>
                <td
                  v-for="dataset in chartSeries.datasets"
                  :key="dataset.label"
                >
                  {{ formatValue(dataset.data[index] ?? null) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </template>
  </section>
</template>
