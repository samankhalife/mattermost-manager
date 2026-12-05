<script setup lang="ts">
import { onMounted, ref } from "vue";
import ConfirmDialog from "primevue/confirmdialog";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import { useConfirm } from "primevue/useconfirm";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import SettingsLayout from "../../components/settings/SettingsLayout.vue";
import IntegrationCard from "../../components/settings/integrations/IntegrationCard.vue";
import IntegrationForm from "../../components/settings/integrations/IntegrationForm.vue";
import {
  createIntegration,
  deleteIntegration,
  listIntegrations,
  setIntegrationEnabled,
  testIntegration,
  updateIntegration,
} from "../../components/settings/integrations/api";
import type {
  ConnectionTestResult,
  ExternalIntegration,
  IntegrationPayload,
} from "../../components/settings/integrations/types";

const confirm = useConfirm();
const items = ref<ExternalIntegration[]>([]);
const loading = ref(true);
const error = ref("");
const dialogOpen = ref(false);
const selected = ref<ExternalIntegration | null>(null);
const saving = ref(false);
const testingID = ref<number | "draft" | null>(null);
const busyID = ref<number | null>(null);
const formError = ref("");
const testResult = ref<ConnectionTestResult | null>(null);
const notice = ref("");

async function load() {
  loading.value = true;
  try {
    items.value = await listIntegrations();
    error.value = "";
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Integrations unavailable";
  } finally {
    loading.value = false;
  }
}
function openCreate() {
  selected.value = null;
  formError.value = "";
  testResult.value = null;
  dialogOpen.value = true;
}
function openEdit(item: ExternalIntegration) {
  selected.value = item;
  formError.value = "";
  testResult.value = null;
  dialogOpen.value = true;
}
async function save(payload: IntegrationPayload) {
  saving.value = true;
  formError.value = "";
  try {
    const value = selected.value
      ? await updateIntegration(selected.value.id, payload)
      : await createIntegration(payload);
    const index = items.value.findIndex((item) => item.id === value.id);
    if (index >= 0) items.value[index] = value;
    else items.value.unshift(value);
    dialogOpen.value = false;
    notice.value = `${value.name} saved.`;
  } catch (cause) {
    formError.value = cause instanceof Error ? cause.message : "Unable to save integration";
  } finally {
    saving.value = false;
  }
}
function payloadFor(item: ExternalIntegration): IntegrationPayload {
  return {
    name: item.name,
    provider: item.provider,
    base_url: item.base_url,
    public_url: item.public_url,
    enabled: item.enabled,
    configuration: item.configuration,
  };
}
async function runTest(item: ExternalIntegration | null, payload?: IntegrationPayload) {
  testingID.value = item?.id ?? "draft";
  testResult.value = null;
  formError.value = "";
  try {
    const result = await testIntegration(item?.id ?? null, payload || payloadFor(item!));
    if (item) {
      const index = items.value.findIndex((candidate) => candidate.id === item.id);
      if (index >= 0)
        items.value[index] = {
          ...items.value[index],
          status: result.status,
          last_tested_at: new Date().toISOString(),
          last_error_message: result.status === "failed" ? result.message : undefined,
        };
      notice.value = `${item.name} connection test completed.`;
    } else testResult.value = result;
  } catch (cause) {
    const message = cause instanceof Error ? cause.message : "Connection test failed";
    if (item) error.value = message;
    else formError.value = message;
  } finally {
    testingID.value = null;
  }
}
async function toggle(item: ExternalIntegration, enabled: boolean) {
  busyID.value = item.id;
  try {
    const updated = await setIntegrationEnabled(item.id, enabled);
    const index = items.value.findIndex((candidate) => candidate.id === item.id);
    if (index >= 0) items.value[index] = updated;
    notice.value = `${item.name} ${enabled ? "enabled" : "disabled"}.`;
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Unable to update integration";
  } finally {
    busyID.value = null;
  }
}
function remove(item: ExternalIntegration) {
  confirm.require({
    header: "Delete integration",
    message: `Delete ${item.name}? Existing note references remain available, but no new updates will be received.`,
    icon: "pi pi-exclamation-triangle",
    rejectLabel: "Cancel",
    acceptLabel: "Delete",
    acceptClass: "p-button-danger",
    accept: async () => {
      busyID.value = item.id;
      try {
        await deleteIntegration(item.id);
        items.value = items.value.filter((candidate) => candidate.id !== item.id);
        notice.value = `${item.name} deleted.`;
      } catch (cause) {
        error.value = cause instanceof Error ? cause.message : "Unable to delete integration";
      } finally {
        busyID.value = null;
      }
    },
  });
}
onMounted(load);
</script>

<template>
  <SettingsLayout>
    <ConfirmDialog />
    <div class="integrations-heading">
      <div class="page-heading">
        <p class="eyebrow">
          Settings
        </p>
        <h1>External Integrations</h1>
        <p class="muted">
          Connect self-hosted Jira, Jira Cloud, and organizational Mattermost systems for link previews,
          external updates, and future Note destinations.
        </p>
      </div>
      <PrimeButton
        label="Add Integration"
        icon="pi pi-plus"
        severity="success"
        @click="openCreate"
      />
    </div>
    <Message
      v-if="notice"
      severity="success"
      dismissible
      @close="notice = ''"
    >
      {{ notice }}
    </Message>
    <Message
      v-if="error && items.length"
      severity="error"
      dismissible
      @close="error = ''"
    >
      {{ error }}
    </Message>
    <Loading v-if="loading && !items.length" />
    <ErrorState
      v-else-if="error && !items.length"
      :message="error"
      @retry="load"
    />
    <section
      v-else-if="!items.length"
      class="integrations-empty"
    >
      <i class="pi pi-link" />
      <h2>No external integrations configured</h2>
      <p>Add a self-hosted Jira, Jira Cloud, or separate organizational Mattermost connection.</p>
      <PrimeButton
        label="Add your first integration"
        icon="pi pi-plus"
        @click="openCreate"
      />
    </section>
    <div
      v-else
      class="integrations-grid"
    >
      <IntegrationCard
        v-for="item in items"
        :key="item.id"
        :value="item"
        :busy="busyID === item.id"
        :testing="testingID === item.id"
        @edit="openEdit"
        @test="runTest($event)"
        @toggle="toggle"
        @remove="remove"
      />
    </div>
    <IntegrationForm
      v-model:visible="dialogOpen"
      :value="selected"
      :saving="saving"
      :testing="testingID === 'draft'"
      :test-result="testResult"
      :error="formError"
      @save="save"
      @test="runTest(null, $event)"
    />
  </SettingsLayout>
</template>

<style scoped>
.integrations-heading { display:flex;align-items:flex-end;justify-content:space-between;gap:18px;margin-bottom:18px }
.integrations-heading .page-heading { margin-bottom:0 }
.integrations-grid { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));align-items:start;gap:16px }
.integrations-empty { display:grid;place-items:center;gap:10px;min-height:360px;padding:28px;border:1px dashed var(--border);border-radius:14px;background:var(--surface);text-align:center }
.integrations-empty>i { color:var(--primary);font-size:2rem }
.integrations-empty h2,.integrations-empty p { margin:0 }
.integrations-empty p { color:var(--muted) }
@media(max-width:900px) {
  .integrations-grid { grid-template-columns:1fr }
}
@media(max-width:640px) {
  .integrations-heading { align-items:stretch;flex-direction:column }
  .integrations-heading>.p-button { align-self:flex-start }
}
</style>
