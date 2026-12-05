<script setup lang="ts">
import { label } from '../ui';
import { onMounted, ref, computed, watch } from 'vue';
import { apiFetch } from '../api/client';
import Card from '../components/Card.vue';
import Loading from '../components/Loading.vue';
import ErrorState from '../components/ErrorState.vue';

const props = defineProps<{ titleKey: string; endpoint: string }>();
const items = ref<Record<string, unknown>[]>([]);
const loading = ref(true);
const error = ref('');
const query = ref('');

const filtered = computed(() => items.value.filter((item) => JSON.stringify(item).toLowerCase().includes(query.value.toLowerCase())));
const columns = computed(() => items.value.length ? Object.keys(items.value[0]).filter((key) => !['password', 'mattermost_token'].includes(key)) : []);

async function load() {
  loading.value = true; error.value = '';
  try { const response = await apiFetch<{ data: Record<string, unknown>[] }>(props.endpoint); items.value = response.data ?? []; }
  catch (cause) { error.value = cause instanceof Error ? cause.message : 'Authentication is unavailable. Check the server connection.'; }
  finally { loading.value = false; }
}
onMounted(load);
watch(() => props.endpoint, () => {
  items.value = [];
  query.value = '';
  void load();
});
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">{{ 'Management' }}</p>
      <h1>{{ label(titleKey) }}</h1>
    </div>
    <Card>
      <input v-model="query" class="data-search" :placeholder="'Search'" />
      <Loading v-if="loading" />
      <ErrorState v-else-if="error" :message="error" @retry="load" />
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th v-for="column in columns" :key="column">{{ column }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(item, index) in filtered" :key="String(item.id ?? index)">
              <td v-for="column in columns" :key="column"
                :class="{ ltr: column.includes('email') || column.includes('slug') }">{{ item[column] ?? '—' }}</td>
            </tr>
            <tr v-if="!filtered.length">
              <td :colspan="columns.length || 1">{{ 'Nothing found' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </Card>
  </section>
</template>
