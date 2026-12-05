<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { apiFetch } from "../../api/client";
import Card from "../../components/Card.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";

type Permission = {
  id: number;
  name: string;
  slug: string;
  description?: string;
};
const items = ref<Permission[]>([]),
  loading = ref(true),
  error = ref(""),
  search = ref("");
const filtered = computed(() =>
  items.value.filter(
    (item) =>
      !search.value ||
      `${item.name} ${item.slug} ${item.description ?? ""}`
        .toLowerCase()
        .includes(search.value.toLowerCase()),
  ),
);
async function load() {
  loading.value = true;
  try {
    const response = await apiFetch<{ data: Permission[] }>(
      "/api/v1/permissions-managed",
    );
    items.value = response.data ?? [];
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Permissions unavailable.";
  } finally {
    loading.value = false;
  }
}
onMounted(load);
</script>

<template>
  <section>
    <div class="entity-page-header">
      <div class="page-heading">
        <p class="eyebrow">Management</p>
        <h1>Permissions</h1>
      </div>
    </div>
    <Card>
      <input
        v-model="search"
        class="data-search"
        placeholder="Search permissions"
      />
      <Loading v-if="loading" />
      <ErrorState v-else-if="error" :message="error" @retry="load" />
      <div v-else class="table-wrap permissions-catalog-wrap">
        <table class="permissions-catalog-table">
          <colgroup>
            <col class="permissions-catalog-name-column" />
            <col class="permissions-catalog-slug-column" />
            <col class="permissions-catalog-description-column" />
          </colgroup>
          <thead>
            <tr>
              <th>Name</th>
              <th>Slug</th>
              <th>Description</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in filtered" :key="item.id">
              <td class="permissions-catalog-name">{{ item.name }}</td>
              <td class="permissions-catalog-slug ltr"><code>{{ item.slug }}</code></td>
              <td class="permissions-catalog-description">
                <p>{{ item.description || "—" }}</p>
              </td>
            </tr>
            <tr v-if="!filtered.length">
              <td colspan="3">No permissions found.</td>
            </tr>
          </tbody>
        </table>
      </div>
    </Card>
  </section>
</template>
