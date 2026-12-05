<script setup lang="ts">
import { computed } from "vue";
import InputNumber from "primevue/inputnumber";
import Select from "primevue/select";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import Card from "../../components/Card.vue";
import Loading from "../../components/Loading.vue";
import { useSurveySettings } from "../../surveys/useSurveySettings";

const { loading, saving, options, form, save } = useSurveySettings(
  "general",
  "Campaign survey settings saved.",
);

const featureLabels: Record<string, string> = {
  campaign_creation: "Campaign creation",
  campaign_launch: "Campaign launch",
  scheduling: "Campaign scheduling",
  export: "Response export",
};
const featureKeys = computed(() =>
  Object.keys(featureLabels).filter((key) => key in (form.feature_flags || {})),
);
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Campaign Surveys</p>
      <h1>Campaign Survey Settings</h1>
      <p class="muted">
        Configure campaign templates, delivery limits, localization, scheduling,
        and rollout controls.
      </p>
    </div>
    <Loading v-if="loading" />
    <div v-else class="survey-settings-layout">
      <div class="survey-settings-summary">
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-megaphone" /></span>
          <div>
            <small>Delivery rate</small>
            <strong>{{ form.delivery_rate_per_minute }} / minute</strong>
            <Tag value="Campaigns" severity="info" />
          </div>
        </div>
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-box" /></span>
          <div>
            <small>Batch size</small>
            <strong>{{ form.batch_size }} recipients</strong>
            <Tag :value="`${form.campaign_expiry_days} day expiry`" severity="secondary" />
          </div>
        </div>
      </div>
      <div class="survey-settings-columns">
        <div class="survey-settings-column">
          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-megaphone" /></span>
              <div>
                <h2>Campaign defaults</h2>
                <p>Set the baseline policy for general survey campaigns.</p>
              </div>
            </header>
            <label class="field">
              <span>General template</span>
              <Select
                v-model="form.general_template_id"
                :options="options.templates"
                option-label="label"
                option-value="value"
                fluid
              />
            </label>
            <div class="survey-settings-field-grid">
              <label class="field">
                <span>Expiration</span>
                <InputNumber v-model="form.campaign_expiry_days" suffix=" days" :min="1" fluid />
              </label>
              <label class="field">
                <span>Rate / minute</span>
                <InputNumber v-model="form.delivery_rate_per_minute" :min="1" fluid />
              </label>
              <label class="field">
                <span>Batch size</span>
                <InputNumber v-model="form.batch_size" :min="1" fluid />
              </label>
              <label class="field">
                <span>Timezone</span>
                <Select v-model="form.monthly_timezone" :options="options.timezones" filter fluid />
              </label>
            </div>
          </Card>
        </div>
        <div class="survey-settings-column">
          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-globe" /></span>
              <div>
                <h2>Localization & audience policy</h2>
                <p>Choose the fallback locale used when no audience preference is available.</p>
              </div>
            </header>
            <label class="field">
              <span>Default locale</span>
              <Select v-model="form.default_locale" :options="options.locales" fluid />
            </label>
            <p class="survey-settings-note">
              <i class="pi pi-info-circle" /> User, Team, and Channel exclusions are
              applied by the Survey API before campaign audience snapshots are created.
            </p>
          </Card>
        </div>
      </div>
      <Card class="survey-settings-card survey-settings-flags-card">
        <header class="survey-settings-card-heading">
          <span><i class="pi pi-flag" /></span>
          <div>
            <h2>Campaign feature flags</h2>
            <p>Control staged campaign authoring, delivery, scheduling, and exports.</p>
          </div>
        </header>
        <div class="survey-settings-flag-groups">
          <section>
            <header>
              <h3>Campaign operations</h3>
              <p>Enable campaign capabilities independently from conversation CSAT.</p>
            </header>
            <div>
              <label v-for="key in featureKeys" :key="key" class="survey-settings-flag">
                <span>{{ featureLabels[key] }}</span>
                <ToggleSwitch v-model="form.feature_flags![key]" />
              </label>
            </div>
          </section>
        </div>
      </Card>
      <div class="survey-settings-actions">
        <div>
          <strong>Review campaign behavior before saving</strong>
          <span>Changes affect future campaigns, schedules, and response exports.</span>
        </div>
        <PrimeButton class="settings-save-action" label="Save Campaign Settings" icon="pi pi-save" :loading="saving" @click="save" />
      </div>
    </div>
  </section>
</template>
