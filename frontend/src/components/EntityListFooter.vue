<script setup lang="ts">
import Button from "primevue/button";
import Select from "primevue/select";

const props = withDefaults(
  defineProps<{
    page: number;
    perPage: number;
    total: number;
    totalPages: number;
    from: number;
    to: number;
    loading?: boolean;
    perPageOptions?: number[];
  }>(),
  { loading: false, perPageOptions: () => [25, 50, 100] },
);
const emit = defineEmits<{ page: [value: number]; perPage: [value: number] }>();
</script>

<template>
  <footer class="entity-list-footer">
    <span>Showing {{ from }} to {{ to }} of {{ total }} results</span>
    <div class="entity-list-navigation" aria-label="Pagination">
      <Button
        icon="pi pi-angle-left"
        severity="secondary"
        outlined
        aria-label="Previous page"
        :disabled="loading || page <= 1"
        @click="emit('page', page - 1)"
      />
      <strong class="entity-list-page"
        >{{ page }} / {{ totalPages || 1 }}</strong
      >
      <Button
        icon="pi pi-angle-right"
        severity="secondary"
        outlined
        aria-label="Next page"
        :disabled="loading || page >= totalPages"
        @click="emit('page', page + 1)"
      />
    </div>
    <label class="entity-list-per-page">
      <span>Per page</span>
      <Select
        :model-value="perPage"
        :options="perPageOptions"
        aria-label="Results per page"
        @update:model-value="emit('perPage', $event)"
      />
    </label>
  </footer>
</template>
