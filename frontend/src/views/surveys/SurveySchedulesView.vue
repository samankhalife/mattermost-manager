<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Dialog from "primevue/dialog";
import InputText from "primevue/inputtext";
import InputNumber from "primevue/inputnumber";
import Select from "primevue/select";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeButton from "primevue/button";
import { surveysApi } from "../../surveys/api";
import type { SurveyOptions, SurveySchedule } from "../../surveys/types";
const rows = ref<SurveySchedule[]>([]),
  open = ref(false),
  options = ref<SurveyOptions>({
    templates: [],
    teams: [],
    channels: [],
    users: [],
    locales: [],
    timezones: ["Asia/Tehran", "UTC"],
  });
const form = reactive({
  name: "Monthly Survey",
  template_id: null as number | null,
  target_mode: "all_active_channels",
  day_of_month: 1,
  local_time: "09:00",
  timezone: "Asia/Tehran",
  is_active: true,
});
async function load() {
  rows.value = (await surveysApi.schedules()).data ?? [];
  options.value = (await surveysApi.options()).data;
}
async function save() {
  await surveysApi.createSchedule(form);
  open.value = false;
  await load();
}
async function remove(id: number) {
  await surveysApi.deleteSchedule(id);
  await load();
}
onMounted(load);
</script>
<template>
  <section>
    <div class="page-heading page-heading--actions survey-index-heading">
      <div>
        <p class="eyebrow">Surveys</p>
        <h1>Schedules</h1>
        <p class="muted">
          Recurring monthly campaigns create a new immutable campaign for each
          run.
        </p>
      </div>
      <PrimeButton
        label="New Schedule"
        icon="pi pi-calendar-plus"
        @click="open = true"
      />
    </div>
    <DataTable :value="rows" striped-rows>
      <Column field="name" header="Name" />
      <Column field="day_of_month" header="Day" />
      <Column field="local_time" header="Time" />
      <Column field="timezone" header="Timezone" />
      <Column field="next_run_at" header="Next Run" />
      <Column header="Active"
        ><template #body="{ data }">{{
          data.is_active ? "Yes" : "No"
        }}</template>
      </Column>
      <Column header="Actions"
        ><template #body="{ data }">
          <PrimeButton
            icon="pi pi-play"
            text
            @click="surveysApi.runSchedule(data.id)"
          />
          <PrimeButton
            icon="pi pi-trash"
            text
            severity="danger"
            @click="remove(data.id)"
          />
        </template>
      </Column>
    </DataTable>
    <Dialog v-model:visible="open" modal header="New Monthly Schedule">
      <form class="role-form" @submit.prevent="save">
        <label
          ><span>Name</span>
          <InputText v-model="form.name" /> </label
        ><label
          ><span>Template</span
          ><Select
            v-model="form.template_id"
            :options="options.templates"
            option-label="label"
            option-value="value" /></label
        ><label
          ><span>Target mode</span
          ><Select
            v-model="form.target_mode"
            :options="[
              'all_active_channels',
              'selected_teams',
              'selected_channels',
            ]" /></label
        ><label
          ><span>Day of month</span>
          <InputNumber v-model="form.day_of_month" :min="1" :max="28" /> </label
        ><label
          ><span>Local time</span>
          <InputText v-model="form.local_time" type="time" /> </label
        ><label
          ><span>Timezone</span
          ><Select
            v-model="form.timezone"
            :options="options.timezones"
            filter /></label
        ><label class="survey-inline"
          ><span>Active</span>
          <ToggleSwitch v-model="form.is_active" />
        </label>
        <PrimeButton type="submit" label="Save Schedule" />
      </form>
    </Dialog>
  </section>
</template>
