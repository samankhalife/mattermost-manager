<script setup lang="ts">
import { formatDurationSeconds } from "../../analytics/duration";
import type { MetricValue } from "../../analytics/types";
const props = defineProps<{
  label: string;
  metric?: MetricValue;
  icon?: string;
}>();
function deltaTone() {
  const delta = props.metric?.delta_percent;
  if (delta == null || delta === 0) return "neutral";
  const improved = props.metric?.lower_is_better ? delta < 0 : delta > 0;
  return improved ? "positive" : "negative";
}
function formatValue(value: number | null | undefined, unit?: string) {
  if (value == null) return "Unavailable";
  if (unit === "seconds") return formatDurationSeconds(value);
  if (unit === "percent") return `${value.toFixed(1)}%`;
  if (unit === "score") return `${value.toFixed(2)} / 5`;
  return new Intl.NumberFormat().format(value);
}
function format(metric?: MetricValue) {
  if (!metric || metric.available === false) return "Unavailable";
  return formatValue(metric.value, metric.unit);
}
function comparisonAvailable() {
  return (
    props.metric?.available !== false &&
    props.metric?.value != null &&
    props.metric?.previous != null &&
    props.metric?.delta_percent != null
  );
}
</script>
<template>
  <article
    class="analytics-kpi"
    :class="{
      unavailable:
        !metric || metric.available === false || metric.value == null,
    }"
  >
    <div>
      <i v-if="icon" :class="icon" /><span>{{ label }}</span>
    </div>
    <strong>{{ format(metric) }}</strong
    ><small v-if="comparisonAvailable()" :class="deltaTone()"
      >Previous: {{ formatValue(metric?.previous, metric?.unit) }} ·
      {{ metric!.delta_percent! >= 0 ? "+" : ""
      }}{{ metric!.delta_percent!.toFixed(1) }}% ·
      {{
        deltaTone() === "positive"
          ? "Improved"
          : deltaTone() === "negative"
            ? "Worsened"
            : "No change"
      }}</small
    ><small v-else-if="metric?.reason">{{ metric.reason }}</small>
  </article>
</template>
