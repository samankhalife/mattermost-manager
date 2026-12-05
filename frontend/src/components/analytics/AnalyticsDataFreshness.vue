<script setup lang="ts">
import { computed } from "vue";
import PrimeButton from "primevue/button";

const props = defineProps<{
  dataThrough?: string;
  generatedAt?: string;
  timezone?: string;
  status?: "fresh" | "delayed" | "stale";
  reason?: string;
  loading?: boolean;
}>();
const emit = defineEmits<{ refresh: [] }>();

function validDate(value?: string) {
  if (!value) return undefined;
  const parsed = new Date(value);
  if (!Number.isFinite(parsed.getTime()) || parsed.getUTCFullYear() < 1970) {
    return undefined;
  }
  return parsed;
}

const selectedTimezone = computed(() => props.timezone || "UTC");
const dataThroughDate = computed(() => validDate(props.dataThrough));
const generatedAtDate = computed(() => validDate(props.generatedAt));
const hasGeneratedData = computed(
  () => Boolean(dataThroughDate.value || generatedAtDate.value),
);
const effectiveStatus = computed(() =>
  hasGeneratedData.value ? props.status || "fresh" : "unavailable",
);
const statusLabel = computed(() => {
  switch (effectiveStatus.value) {
    case "stale":
      return "Stale";
    case "delayed":
      return "Delayed";
    case "fresh":
      return "Fresh";
    default:
      return "Not generated";
  }
});
const statusIcon = computed(() => {
  switch (effectiveStatus.value) {
    case "stale":
      return "pi pi-exclamation-triangle";
    case "delayed":
      return "pi pi-hourglass";
    case "fresh":
      return "pi pi-check-circle";
    default:
      return "pi pi-info-circle";
  }
});

function format(value: Date | undefined) {
  if (!value) return "—";
  try {
    return new Intl.DateTimeFormat(undefined, {
      dateStyle: "short",
      timeStyle: "medium",
      timeZone: selectedTimezone.value,
    }).format(value);
  } catch {
    return new Intl.DateTimeFormat(undefined, {
      dateStyle: "short",
      timeStyle: "medium",
      timeZone: "UTC",
    }).format(value);
  }
}
</script>
<template>
  <div
    class="analytics-freshness"
    :class="`analytics-freshness--${effectiveStatus}`"
  >
    <strong><i :class="statusIcon" />{{ statusLabel }}</strong
    ><span>Data updated through {{ format(dataThroughDate) }}</span
    ><span>Timezone: {{ selectedTimezone }}</span
    ><span v-if="generatedAtDate">Generated {{ format(generatedAtDate) }}</span
    ><span v-if="reason">{{ reason }}</span
    ><span v-else-if="!hasGeneratedData">Analytics data has not been generated yet.</span>
    <PrimeButton
      class="analytics-freshness-refresh"
      label="Refresh"
      icon="pi pi-refresh"
      severity="secondary"
      outlined
      size="small"
      :loading="loading"
      :disabled="loading"
      @click="emit('refresh')"
    />
  </div>
</template>
