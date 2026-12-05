<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeButton from "primevue/button";
import Message from "primevue/message";
import Card from "primevue/card";
import Loading from "../../../components/Loading.vue";
import { incidentsApi } from "../../../incidents/api";
import type { IncidentSource } from "../../../incidents/types";
const rows = ref<IncidentSource[]>([]),
  loading = ref(true),
  saving = ref(false),
  error = ref(""),
  notice = ref("");
const form = reactive({
  name: "ArvanCloud Status",
  base_url: "https://www.arvancloudstatus.ir",
  source_type: "cachet_html",
  enabled: true,
  sync_interval_seconds: 300,
  request_timeout_seconds: 10,
  include_resolved: true,
});
async function load() {
  loading.value = true;
  try {
    rows.value = (await incidentsApi.sources()).data ?? [];
    if (rows.value[0]) Object.assign(form, rows.value[0]);
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Sources unavailable";
  } finally {
    loading.value = false;
  }
}
async function save() {
  saving.value = true;
  try {
    if (rows.value[0]) await incidentsApi.updateSource(rows.value[0].id, form);
    else await incidentsApi.createSource(form);
    notice.value = "Incident source saved.";
    await load();
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to save source";
  } finally {
    saving.value = false;
  }
}
onMounted(load);
</script>
<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Broadcasts / Incident Sources</p>
      <h1>Incident sources</h1>
      <p class="muted">
        Configure the public status page used to synchronize external incidents.
      </p>
    </div>
    <Loading v-if="loading" />
    <div v-else class="incident-source-layout">
      <Message v-if="error" severity="error">{{ error }}</Message>
      <Message v-if="notice" severity="success">{{ notice }}</Message>
      <Card class="incident-broadcast-card"
        ><template #title>
          <h2>Source configuration</h2> </template
        ><template #content>
          <div class="incident-broadcast-form">
            <label class="field"
              ><span>Name</span>
              <InputText v-model="form.name" fluid /> </label
            ><label class="field"
              ><span>Base URL</span>
              <InputText v-model="form.base_url" type="url" fluid /> </label
            ><label class="field"
              ><span>Adapter</span
              ><Select
                v-model="form.source_type"
                :options="[
                  { label: 'Auto detect', value: 'auto' },
                  { label: 'Cachet HTML', value: 'cachet_html' },
                ]"
                option-label="label"
                option-value="value"
                fluid
            /></label>
            <div class="incident-broadcast-grid">
              <label class="field"
                ><span>Sync interval seconds</span>
                <InputNumber
                  v-model="form.sync_interval_seconds"
                  :min="60"
                  fluid
                /> </label
              ><label class="field"
                ><span>Request timeout seconds</span>
                <InputNumber
                  v-model="form.request_timeout_seconds"
                  :min="1"
                  fluid
                />
              </label>
            </div>
            <label class="survey-settings-toggle"
              ><span>Include resolved incidents</span>
              <ToggleSwitch v-model="form.include_resolved" /> </label
            ><label class="survey-settings-toggle"
              ><span>Enabled</span>
              <ToggleSwitch v-model="form.enabled" />
            </label>
            <PrimeButton
              label="Save source"
              icon="pi pi-save"
              :loading="saving"
              @click="save"
            />
          </div>
        </template>
      </Card>
    </div>
  </section>
</template>
