<script setup lang="ts">
import { computed, ref, watch } from "vue";
import InputText from "primevue/inputtext";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import ToggleSwitch from "primevue/toggleswitch";
import type {
  AnalyticsFilters,
  AnalyticsLifecycle,
  AnalyticsOptions,
  AnalyticsPreset,
  AnalyticsScope,
} from "../../analytics/types";
const props = withDefaults(
  defineProps<{
    modelValue: AnalyticsFilters;
    options?: AnalyticsOptions;
    loading?: boolean;
    exporting?: boolean;
    showLifecycle?: boolean;
  }>(),
  { showLifecycle: true },
);
const emit = defineEmits<{
  "update:modelValue": [value: AnalyticsFilters];
  apply: [];
  reset: [];
  export: [format: "csv" | "xlsx"];
}>();
const periods = [
  "daily",
  "weekly",
  "monthly",
  "quarterly",
  "yearly",
  "custom",
].map((value) => ({ label: value[0].toUpperCase() + value.slice(1), value }));
const lifecycles: Array<{ label: string; value: AnalyticsLifecycle }> = [
  { label: "Open", value: "current" },
  { label: "Archived", value: "archived" },
  { label: "All", value: "all" },
];
const scopes = ["total", "agent", "team", "channel", "user"].map((value) => ({
  label:
    value === "total"
      ? "Total"
      : `Per ${value[0].toUpperCase() + value.slice(1)}`,
  value,
}));
const entities = computed(() =>
  props.modelValue.scope === "agent"
    ? props.options?.agents
    : props.modelValue.scope === "team"
      ? props.options?.teams
      : props.modelValue.scope === "channel"
        ? props.options?.channels
        : props.modelValue.scope === "user"
          ? props.options?.users
          : [],
);
const exportFormat = ref<"csv" | "xlsx" | "">("");
const entityRequired = computed(
  () => props.modelValue.scope !== "total" && !props.modelValue.scope_id,
);
watch(
  () => props.exporting,
  (exporting) => {
    if (!exporting) exportFormat.value = "";
  },
);
function update(patch: Partial<AnalyticsFilters>) {
  emit("update:modelValue", { ...props.modelValue, ...patch });
}
function requestExport(format: "csv" | "xlsx") {
  if (props.exporting) return;
  exportFormat.value = format;
  emit("export", format);
}
</script>
<template>
  <section class="analytics-filter-bar" aria-label="Analytics filters">
    <label
      ><span>Period</span
      ><Select
        :model-value="modelValue.preset"
        :options="periods"
        option-label="label"
        option-value="value"
        @update:model-value="
          (value) => update({ preset: value as AnalyticsPreset })
        " /></label
    ><template v-if="modelValue.preset === 'custom'"
      ><label
        ><span>From</span
        ><InputText
          type="date"
          :model-value="modelValue.from"
          @update:model-value="
            (value) => update({ from: String(value) })
          " /></label
      ><label
        ><span>To</span
        ><InputText
          type="date"
          :model-value="modelValue.to"
          @update:model-value="
            (value) => update({ to: String(value) })
          " /></label></template
    ><label v-if="props.showLifecycle"
      ><span>Threads</span
      ><Select
        :model-value="modelValue.lifecycle"
        :options="lifecycles"
        option-label="label"
        option-value="value"
        @update:model-value="
          (value) => update({ lifecycle: value as AnalyticsLifecycle })
        " /></label
    ><label
      ><span>Scope</span
      ><Select
        :model-value="modelValue.scope"
        :options="scopes"
        option-label="label"
        option-value="value"
        @update:model-value="
          (value) => update({ scope: value as AnalyticsScope, scope_id: '' })
        " /></label
    ><label v-if="modelValue.scope !== 'total'"
      ><span>Entity</span
      ><Select
        :model-value="modelValue.scope_id"
        :options="entities || []"
        option-label="label"
        option-value="value"
        filter
        show-clear
        placeholder="Select entity"
        @update:model-value="
          (value) => update({ scope_id: String(value ?? '') })
        " /></label
    ><label class="analytics-compare"
      ><span>Compare previous</span
      ><ToggleSwitch
        :model-value="modelValue.compare"
        @update:model-value="(value) => update({ compare: Boolean(value) })"
    /></label>
    <small v-if="entityRequired" class="muted">Select an entity to apply this scope.</small>
    <div class="analytics-filter-actions">
      <PrimeButton
        label="Apply"
        icon="pi pi-filter"
        :loading="loading"
        :disabled="entityRequired"
        @click="emit('apply')"
      /><PrimeButton
        label="Reset"
        severity="secondary"
        outlined
        @click="emit('reset')"
      /><PrimeButton
        icon="pi pi-download"
        label="CSV"
        severity="secondary"
        outlined
        :loading="exporting && exportFormat === 'csv'"
        :disabled="exporting && exportFormat !== 'csv'"
        @click="requestExport('csv')"
      /><PrimeButton
        label="XLSX"
        severity="secondary"
        outlined
        :loading="exporting && exportFormat === 'xlsx'"
        :disabled="exporting && exportFormat !== 'xlsx'"
        @click="requestExport('xlsx')"
      />
    </div>
  </section>
</template>
