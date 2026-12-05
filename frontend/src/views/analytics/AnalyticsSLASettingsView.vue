<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import { apiFetch } from "../../api/client";
import Card from "../../components/Card.vue";
import Loading from "../../components/Loading.vue";
import SettingsLayout from "../../components/settings/SettingsLayout.vue";

type SLA = {
  id: number;
  version: number;
  name: string;
  first_reply_target_seconds: number;
  resolution_target_seconds: number;
  effective_from: string;
};

const loading = ref(true);
const saving = ref(false);
const error = ref("");
const notice = ref("");
const form = reactive({
  name: "Global SLA",
  first_reply_target_seconds: 900,
  resolution_target_seconds: 86400,
});
const current = ref<SLA>();
const firstReplyLabel = computed(() =>
  formatDuration(form.first_reply_target_seconds),
);
const resolutionLabel = computed(() =>
  formatDuration(form.resolution_target_seconds),
);
const effectiveFrom = computed(() => {
  if (!current.value?.effective_from) return "Not activated yet";
  const date = new Date(current.value.effective_from);
  return Number.isNaN(date.getTime()) || date.getFullYear() <= 1970
    ? "Not activated yet"
    : date.toLocaleString();
});

function formatDuration(value: number) {
  if (!Number.isFinite(value) || value <= 0) return "Set a positive duration";
  if (value % 86400 === 0)
    return `${value / 86400} ${value === 86400 ? "day" : "days"}`;
  if (value % 3600 === 0)
    return `${value / 3600} ${value === 3600 ? "hour" : "hours"}`;
  if (value % 60 === 0)
    return `${value / 60} ${value === 60 ? "minute" : "minutes"}`;
  return `${value.toLocaleString()} seconds`;
}
async function load() {
  loading.value = true;
  try {
    current.value = await apiFetch<SLA>("/api/v1/analytics/settings/sla");
    Object.assign(form, current.value);
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "SLA settings unavailable";
  } finally {
    loading.value = false;
  }
}
async function save() {
  saving.value = true;
  notice.value = "";
  try {
    current.value = await apiFetch<SLA>("/api/v1/analytics/settings/sla", {
      method: "PATCH",
      body: JSON.stringify(form),
    });
    Object.assign(form, current.value);
    notice.value = "SLA settings saved.";
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to save SLA settings";
  } finally {
    saving.value = false;
  }
}
onMounted(load);
</script>

<template>
  <SettingsLayout>
    <div class="page-heading">
      <p class="eyebrow">Analytics</p>
      <h1>Analytics & SLA</h1>
      <p class="muted">
        Manage the global SLA policy used by reporting facts and breach
        calculations.
      </p>
    </div>
    <Loading v-if="loading" />
    <div v-else class="sla-settings-layout">
      <Message v-if="error" severity="error" :closable="false">{{
        error
      }}</Message>
      <Message v-if="notice" severity="success" :closable="false">{{
        notice
      }}</Message>
      <div class="sla-summary-grid">
        <div class="sla-summary-item">
          <span class="sla-summary-icon"><i class="pi pi-reply" /></span>
          <div>
            <small>First reply target</small
            ><strong>{{ firstReplyLabel }}</strong>
          </div>
        </div>
        <div class="sla-summary-item">
          <span class="sla-summary-icon"><i class="pi pi-check-circle" /></span>
          <div>
            <small>Resolution target</small
            ><strong>{{ resolutionLabel }}</strong>
          </div>
        </div>
        <div class="sla-summary-item">
          <span class="sla-summary-icon"><i class="pi pi-history" /></span>
          <div>
            <small>Policy version</small
            ><strong>v{{ current?.version ?? "—" }}</strong>
          </div>
        </div>
      </div>
      <form class="sla-policy-grid" @submit.prevent="save">
        <Card class="sla-policy-card">
          <header class="sla-card-heading">
            <span><i class="pi pi-sliders-h" /></span>
            <div>
              <h2>Policy configuration</h2>
              <p>
                Define the response and resolution expectations used across
                analytics.
              </p>
            </div>
          </header>
          <div class="sla-policy-fields">
            <label class="field sla-policy-name"
              ><span>Policy name</span>
              <InputText
                v-model="form.name"
                fluid
                placeholder="Global SLA"
              /><small
                >A recognizable name for this version of the SLA policy.</small
              >
            </label>
            <label class="field sla-duration-field"
              ><span>First reply target</span>
              <InputNumber
                v-model="form.first_reply_target_seconds"
                :min="1"
                :use-grouping="true"
                fluid
              /><small>{{ firstReplyLabel }} · stored in seconds</small>
            </label>
            <label class="field sla-duration-field"
              ><span>Full resolution target</span>
              <InputNumber
                v-model="form.resolution_target_seconds"
                :min="1"
                :use-grouping="true"
                fluid
              /><small>{{ resolutionLabel }} · stored in seconds</small>
            </label>
          </div>
        </Card>
        <Card class="sla-policy-card sla-policy-meta-card">
          <header class="sla-card-heading">
            <span><i class="pi pi-info-circle" /></span>
            <div>
              <h2>Current policy</h2>
              <p>Version and activation details for the saved configuration.</p>
            </div>
          </header>
          <dl class="sla-policy-meta">
            <div>
              <dt>Version</dt>
              <dd>{{ current?.version ? `v${current.version}` : "—" }}</dd>
            </div>
            <div>
              <dt>Effective from</dt>
              <dd>{{ effectiveFrom }}</dd>
            </div>
            <div>
              <dt>First reply</dt>
              <dd>{{ firstReplyLabel }}</dd>
            </div>
            <div>
              <dt>Resolution</dt>
              <dd>{{ resolutionLabel }}</dd>
            </div>
          </dl>
          <p class="sla-policy-note">
            <i class="pi pi-chart-line" /> Changes apply to analytics and future
            SLA breach calculations after saving.
          </p>
        </Card>
        <div class="sla-settings-actions">
          <div>
            <strong>Ready to update the SLA?</strong
            ><span
              >Review both targets before publishing a new policy version.</span
            >
          </div>
          <PrimeButton
            class="settings-save-action"
            type="submit"
            label="Save SLA policy"
            icon="pi pi-save"
            :loading="saving"
          />
        </div>
      </form>
    </div>
  </SettingsLayout>
</template>
