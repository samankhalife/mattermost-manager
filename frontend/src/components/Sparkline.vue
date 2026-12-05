<script setup lang="ts">
import { computed } from "vue";

const props = withDefaults(
  defineProps<{ values?: number[]; color?: string }>(),
  { values: () => [], color: "#3b82f6" },
);
const points = computed(() => {
  if (!props.values.length) return "";
  const max = Math.max(...props.values, 1);
  const step =
    props.values.length === 1 ? 100 : 100 / (props.values.length - 1);
  return props.values
    .map((value, index) => `${index * step},${30 - (value / max) * 26}`)
    .join(" ");
});
</script>

<template>
  <svg
    v-if="points"
    class="sparkline"
    viewBox="0 0 100 32"
    preserveAspectRatio="none"
    aria-hidden="true"
  >
    <polyline
      :points="points"
      fill="none"
      :stroke="color"
      stroke-width="2"
      vector-effect="non-scaling-stroke"
    />
  </svg>
</template>
