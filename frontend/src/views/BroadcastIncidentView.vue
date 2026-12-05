<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import MultiSelect from 'primevue/multiselect';
import Select from 'primevue/select';
import InputText from 'primevue/inputtext';
import Textarea from 'primevue/textarea';
import PrimeButton from 'primevue/button';
import Message from 'primevue/message';
import { useOperationToast } from '../composables/useOperationToast';
import Card from 'primevue/card';
import { apiFetch } from '../api/client';
import Loading from '../components/Loading.vue';
import ErrorState from '../components/ErrorState.vue';
import { incidentsApi } from '../incidents/api';
import { buildIncidentBroadcastTemplate } from '../incidents/broadcast-template';
import type { ExternalIncident, IncidentUpdate } from '../incidents/types';

type Product = { id: number; name: string; is_active?: boolean };
type Team = { id: number; name?: string; display_name?: string; product_ids?: number[]; products?: Product[]; is_active?: boolean };
type Channel = { id: number; name: string; display_name?: string; is_active?: boolean; sync_status?: string };
type ChannelOption = { name: string; display_name: string; option_label: string };
type Form = { title: string; message: string; severity: string; status: string; product_ids: number[]; channel_name: string };

const severityOptions = [
  { label: 'Informational', value: 'info' },
  { label: 'Warning', value: 'warning' },
  { label: 'Critical', value: 'critical' },
];
const statusOptions = [
  { label: 'Reported', value: 'reported' },
  { label: 'Investigating', value: 'investigating' },
  { label: 'Identified', value: 'identified' },
  { label: 'Watching', value: 'monitoring' },
  { label: 'Fixed', value: 'resolved' },
];
const route = useRoute();
const router = useRouter();
const operationToast = useOperationToast();
const teams = ref<Team[]>([]);
const products = ref<Product[]>([]);
const channels = ref<ChannelOption[]>([]);
const incident = ref<ExternalIncident>();
const incidentUpdates = ref<IncidentUpdate[]>([]);
const loading = ref(true);
const incidentLoading = ref(false);
const sending = ref(false);
const error = ref('');
const lastGeneratedMessage = ref('');
const messageDirty = ref(false);
const titleDirty = ref(false);
const form = reactive<Form>({ title: '', message: '', severity: 'info', status: 'investigating', product_ids: [], channel_name: '' });

const productOptions = computed(() => products.value.filter(product => product.is_active !== false).sort((a, b) => a.name.localeCompare(b.name)));
function teamProductIDs(team: Team) { return team.products?.map(product => product.id) ?? team.product_ids ?? []; }
const eligibleTeams = computed(() => teams.value.filter(team => team.is_active !== false && form.product_ids.some(productID => teamProductIDs(team).includes(productID))));
const selectedProductNames = computed(() => productOptions.value.filter(product => form.product_ids.includes(product.id)).map(product => product.name));
const valid = computed(() => Boolean(form.title.trim() && form.message.trim() && form.product_ids.length && form.channel_name));

function teamName(team: Team) { return team.display_name || team.name || `Team ${team.id}`; }
function productNamesForTeam(team: Team) { return form.product_ids.filter(productID => teamProductIDs(team).includes(productID)).map(productID => productOptions.value.find(product => product.id === productID)?.name).filter(Boolean).join(', '); }
function regenerateMessage(force = false) {
  if (!incident.value) return;
  if (!force && messageDirty.value && form.message !== lastGeneratedMessage.value) return;
  const template = buildIncidentBroadcastTemplate(incident.value, incidentUpdates.value, {
    title: form.title,
    severity: form.severity,
    status: form.status,
  });
  form.message = template.message;
  lastGeneratedMessage.value = template.message;
  messageDirty.value = false;
}
function onMessageInput() {
  messageDirty.value = form.message !== lastGeneratedMessage.value;
}
function onTitleInput() {
  titleDirty.value = true;
}

watch(() => [form.title, form.severity, form.status], () => regenerateMessage());

async function loadIncidentPrefill() {
  const incidentID = Number(route.query.incident);
  if (!Number.isInteger(incidentID) || incidentID < 1) return;
  incidentLoading.value = true;
  try {
    const [detail, timeline] = await Promise.all([
      incidentsApi.detail(incidentID),
      incidentsApi.updates(incidentID).catch(() => ({ data: [] })),
    ]);
    incident.value = detail;
    incidentUpdates.value = timeline.data ?? [];
    const preservedTitle = titleDirty.value && form.title.trim() ? form.title : undefined;
    const template = buildIncidentBroadcastTemplate(detail, incidentUpdates.value, { title: preservedTitle });
    if (!preservedTitle) form.title = template.title;
    form.severity = template.severity;
    form.status = statusOptions.some(option => option.value === template.status) ? template.status : 'investigating';
    form.message = template.message;
    lastGeneratedMessage.value = template.message;
  } catch (cause) {
    const detail = cause instanceof Error ? cause.message : 'Incident details are unavailable.';
    operationToast.warn(`${detail} You can still compose the broadcast manually.`, 'Incident prefill unavailable');
  } finally {
    incidentLoading.value = false;
  }
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const [teamResponse, productResponse, channelResponse] = await Promise.all([
      apiFetch<{ data: Team[]; meta?: { total_pages?: number } }>('/api/v1/teams?page=1&per_page=200'),
      apiFetch<{ data: Product[] }>('/api/v1/products-managed?page=1&per_page=200'),
      apiFetch<{ data: Channel[] }>('/api/v1/channels?page=1&per_page=200&sync_status=active'),
    ]);
    const totalPages = Math.max(1, teamResponse.meta?.total_pages ?? 1);
    const remainingTeamPages = await Promise.all(
      Array.from({ length: totalPages - 1 }, (_, index) =>
        apiFetch<{ data: Team[] }>(`/api/v1/teams?page=${index + 2}&per_page=200`),
      ),
    );
    teams.value = [
      ...(teamResponse.data ?? []),
      ...remainingTeamPages.flatMap(response => response.data ?? []),
    ];
    products.value = (productResponse.data ?? []).filter(product => product.is_active !== false);
    const unique = new Map<string, ChannelOption>();
    for (const channel of channelResponse.data ?? []) {
      if (channel.is_active === false || channel.sync_status === 'archived' || channel.sync_status === 'stale') continue;
      if (!unique.has(channel.name)) unique.set(channel.name, {
        name: channel.name,
        display_name: channel.display_name || channel.name,
        option_label: `${channel.display_name || channel.name} (#${channel.name})`,
      });
    }
    channels.value = [...unique.values()].sort((left, right) => left.display_name.localeCompare(right.display_name));
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'Broadcast audience options are unavailable.';
    operationToast.error(error.value, 'Unable to load broadcast options');
  } finally {
    loading.value = false;
  }
}

async function send() {
  if (!valid.value || sending.value) return;
  sending.value = true;
  try {
    const incidentID = Number(route.query.incident);
    if (!Number.isInteger(incidentID) || incidentID < 1) throw new Error('Select a synced incident before publishing.');
    const response = await incidentsApi.publish(incidentID, {
      product_ids: form.product_ids,
      channel_name: form.channel_name,
      title: form.title.trim(),
      message: form.message.trim(),
    });
    operationToast.success(`Incident threads queued for ${response.data.target_count} teams.`, 'Incident broadcast queued');
    await router.push(`/broadcasts/incident/${incidentID}`);
  } catch (cause) {
    const detail = cause instanceof Error ? cause.message : 'Unable to send incident broadcast.';
    operationToast.error(detail, 'Incident broadcast failed');
  } finally {
    sending.value = false;
  }
}

onMounted(() => { void Promise.all([load(), loadIncidentPrefill()]); });
</script>

<template>
  <section class="broadcast-page incident-broadcast-page">
    <div class="entity-page-header broadcast-page-header">
      <div class="page-heading">
        <p class="eyebrow">Broadcasts / Incident</p>
        <h1>Incident broadcast</h1>
        <p class="broadcast-page-subtitle">Prepare the incident template, then choose the affected products and shared delivery channel.</p>
      </div>
    </div>

    <Message v-if="incidentLoading" severity="info" :closable="false" class="incident-broadcast-notice">Preparing the incident publication template…</Message>

    <Loading v-if="loading" />
    <ErrorState v-else-if="error" :message="error" @retry="load" />
    <Card v-else class="incident-broadcast-card incident-broadcast-card--single">
      <template #title>
        <div class="broadcast-card-heading"><span class="broadcast-card-icon"><i class="pi pi-bolt" /></span><div><h2>Compose incident</h2><p>The broadcast engine resolves all active teams using the selected products.</p></div></div>
      </template>
      <template #content>
        <form class="incident-broadcast-form" @submit.prevent="send">
          <label class="field"><span>Incident title</span><InputText v-model="form.title" fluid placeholder="Payment processing disruption" @input="onTitleInput" /></label>
          <div class="incident-broadcast-grid">
            <label class="field"><span>Severity</span><Select v-model="form.severity" :options="severityOptions" option-label="label" option-value="value" fluid /></label>
            <label class="field"><span>Status</span><Select v-model="form.status" :options="statusOptions" option-label="label" option-value="value" fluid /></label>
          </div>
          <label class="field"><span>Products</span><MultiSelect v-model="form.product_ids" :options="productOptions" option-label="name" option-value="id" display="chip" filter show-toggle-all fluid placeholder="Select products" /></label>
          <label class="field"><span>Shared channel</span><Select v-model="form.channel_name" :options="channels" option-label="option_label" option-value="name" filter fluid placeholder="Select the shared delivery channel" /></label>

          <div class="incident-audience-summary">
            <div><strong>{{ eligibleTeams.length }} matching {{ eligibleTeams.length === 1 ? 'team' : 'teams' }}</strong><span>{{ selectedProductNames.length ? selectedProductNames.join(', ') : 'Select products to calculate the audience.' }}</span></div>
            <details v-if="eligibleTeams.length" class="incident-team-details">
              <summary>Show matching teams</summary>
              <div class="incident-team-list">
                <div v-for="team in eligibleTeams" :key="team.id"><strong>{{ teamName(team) }}</strong><small>{{ productNamesForTeam(team) }}</small></div>
              </div>
            </details>
          </div>

          <label class="field"><span>Message</span><Textarea v-model="form.message" rows="12" fluid placeholder="Describe the impact, mitigation, and next update." @input="onMessageInput" /></label>
          <div class="incident-template-control"><span class="muted">Status, severity, and title update the generated message until you edit it manually.</span><PrimeButton v-if="incident" type="button" label="Regenerate template" icon="pi pi-refresh" severity="secondary" outlined size="small" @click="regenerateMessage(true)" /></div>
          <div class="incident-target-summary" :class="{ 'incident-target-summary--invalid': !valid }"><i :class="valid ? 'pi pi-check-circle' : 'pi pi-info-circle'" /><div><strong>Target summary</strong><span>{{ selectedProductNames.length }} {{ selectedProductNames.length === 1 ? 'product' : 'products' }} · {{ eligibleTeams.length }} matching {{ eligibleTeams.length === 1 ? 'team' : 'teams' }}</span><small v-if="form.channel_name">Shared channel: #{{ form.channel_name }}</small></div></div>
          <div class="incident-broadcast-actions"><span class="muted">{{ valid ? 'Ready to send through the shared broadcast engine.' : 'Select products, a shared channel, title, and message.' }}</span><PrimeButton type="submit" :label="sending ? 'Sending…' : 'Send incident'" icon="pi pi-send" :loading="sending" :disabled="!valid || sending" /></div>
        </form>
      </template>
    </Card>
  </section>
</template>
