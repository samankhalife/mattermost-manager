<script setup lang="ts">
import type { RankingRow } from "../../analytics/types";
const props = defineProps<{
  title: string;
  rows?: RankingRow[];
  valueLabel?: string;
  valueUnit?: "seconds" | "count";
  emptyMessage?: string;
}>();
function formatValue(value: number | null) {
  if (value == null) return "—";
  if (props.valueUnit === "seconds") {
    const total = Math.max(0, Math.round(value));
    const hours = Math.floor(total / 3600);
    const minutes = Math.floor((total % 3600) / 60);
    const seconds = total % 60;
    return [hours ? `${hours}h` : "", minutes ? `${minutes}m` : "", `${seconds}s`]
      .filter(Boolean)
      .join(" ");
  }
  return new Intl.NumberFormat().format(value);
}
</script>
<template>
  <section class="analytics-ranking">
    <h3>{{ title }}</h3>
    <div
      v-if="!rows?.length"
      class="analytics-empty"
    >
      {{ emptyMessage || "No qualifying samples are available for this ranking." }}
    </div>
    <table v-else>
      <thead>
        <tr>
          <th>#</th>
          <th>Name</th>
          <th>{{ valueLabel || "Value" }}</th>
          <th>Samples</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="(row, index) in rows"
          :key="row.id ?? row.name"
        >
          <td>{{ index + 1 }}</td>
          <td>
            <strong>{{ row.name }}</strong><small v-if="row.secondary">{{ row.secondary }}</small>
          </td>
          <td>{{ formatValue(row.value) }}</td>
          <td>{{ row.sample_count ?? "—" }}<small v-if="(row.sample_count ?? 0) < 5">Low sample</small></td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
