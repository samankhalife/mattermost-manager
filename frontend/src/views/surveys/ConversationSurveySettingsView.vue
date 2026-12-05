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
  "conversation_csat",
  "Conversation survey settings saved.",
);

const templateSelected = computed(() => Boolean(form.conversation_template_id));
const botConfigured = computed(() => {
  const status = form.bot_status?.toLowerCase() || "";
  return Boolean(
    form.resolved_bot_user_id ||
      form.resolved_bot_username ||
      ["ready", "configured", "connected", "ok"].includes(status),
  );
});
const callbackConfigured = computed(() => {
  const status = form.callback_status?.toLowerCase() || "";
  return Boolean(
    (form.callback_base_url || form.callback_url) &&
      !["error", "invalid", "missing", "unconfigured"].includes(status),
  );
});
const deliveryConfigured = computed(
  () => botConfigured.value && callbackConfigured.value,
);
const overallReady = computed(
  () => templateSelected.value && deliveryConfigured.value,
);
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Conversation Surveys</p>
      <h1>Conversation Survey Settings</h1>
      <p class="muted">
        Configure conversation lifecycle, automatic CSAT delivery, and response
        behavior for closed conversations.
      </p>
    </div>
    <Loading v-if="loading" />
    <div v-else class="survey-settings-layout">
      <div class="survey-settings-summary">
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-check-circle" /></span>
          <div>
            <small>Overall status</small>
            <strong>{{ overallReady ? "Ready" : "Needs attention" }}</strong>
            <Tag
              :value="overallReady ? 'Ready' : 'Needs attention'"
              :severity="overallReady ? 'success' : 'warn'"
            />
          </div>
        </div>
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-file-edit" /></span>
          <div>
            <small>Template</small>
            <strong>{{ templateSelected ? "Selected" : "Missing" }}</strong>
            <Tag
              :value="templateSelected ? 'Selected' : 'Missing'"
              :severity="templateSelected ? 'success' : 'warn'"
            />
          </div>
        </div>
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-send" /></span>
          <div>
            <small>Delivery integration</small>
            <strong>{{ deliveryConfigured ? "Ready" : "Not configured" }}</strong>
            <Tag
              :value="deliveryConfigured ? 'Ready' : 'Not configured'"
              :severity="deliveryConfigured ? 'success' : 'warn'"
            />
          </div>
        </div>
        <div class="survey-settings-summary-item">
          <span><i class="pi pi-comments" /></span>
          <div>
            <small>Automatic delivery</small>
            <strong>{{ form.automatic_csat_enabled ? "Enabled" : "Disabled" }}</strong>
            <Tag
              :value="form.automatic_csat_enabled ? 'Enabled' : 'Disabled'"
              :severity="form.automatic_csat_enabled ? 'success' : 'secondary'"
            />
          </div>
        </div>
      </div>

      <div class="survey-settings-columns">
        <div class="survey-settings-column">
          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-comments" /></span>
              <div>
                <h2>Conversation lifecycle</h2>
                <p>Control how conversations are closed before CSAT delivery.</p>
              </div>
            </header>
            <label class="survey-settings-toggle">
              <div>
                <strong>Central conversation close</strong>
                <small>Enable the central workflow used to close eligible conversations.</small>
              </div>
              <ToggleSwitch v-model="form.central_end_enabled" />
            </label>
            <label class="survey-settings-toggle">
              <div>
                <strong>Close confirmation</strong>
                <small>Require confirmation before the conversation is closed.</small>
              </div>
              <ToggleSwitch
                v-model="form.close_confirmation_enabled"
                :disabled="!form.central_end_enabled"
              />
            </label>
          </Card>

          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-send" /></span>
              <div>
                <h2>Automatic Conversation CSAT</h2>
                <p>Configure surveys sent after eligible conversations close.</p>
              </div>
            </header>
            <label class="survey-settings-toggle">
              <div>
                <strong>Automatic delivery</strong>
                <small>Send the selected CSAT survey after a conversation closes.</small>
              </div>
              <ToggleSwitch v-model="form.automatic_csat_enabled" />
            </label>
            <label class="field">
              <span>Conversation template</span>
              <Select
                v-model="form.conversation_template_id"
                :options="options.templates"
                option-label="label"
                option-value="value"
                placeholder="Select a conversation template"
                show-clear
                fluid
              />
            </label>
            <div class="survey-settings-field-grid">
              <label class="field">
                <span>Send delay</span>
                <InputNumber
                  v-model="form.send_delay_seconds"
                  suffix=" seconds"
                  :min="0"
                  fluid
                />
              </label>
              <label class="field">
                <span>Expiration</span>
                <InputNumber
                  v-model="form.conversation_expiry_hours"
                  suffix=" hours"
                  :min="1"
                  fluid
                />
              </label>
              <label class="field">
                <span>Cooldown</span>
                <InputNumber
                  v-model="form.cooldown_hours"
                  suffix=" hours"
                  :min="0"
                  fluid
                />
                <small class="muted">
                  Minimum time before the same customer can receive another survey.
                </small>
              </label>
            </div>
          </Card>
        </div>

        <div class="survey-settings-column">
          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-star" /></span>
              <div>
                <h2>Response behavior</h2>
                <p>Control whether customers can revise submitted ratings.</p>
              </div>
            </header>
            <label class="survey-settings-toggle">
              <div>
                <strong>Rating changes</strong>
                <small>Allow users to revise a score after it is submitted.</small>
              </div>
              <ToggleSwitch v-model="form.allow_response_change" />
            </label>
          </Card>

          <Card class="survey-settings-card">
            <header class="survey-settings-card-heading">
              <span><i class="pi pi-link" /></span>
              <div>
                <h2>Delivery readiness</h2>
                <p>Conversation surveys require both the bot and callback integration.</p>
              </div>
            </header>
            <dl class="survey-settings-definition">
              <div>
                <dt>System bot</dt>
                <dd>{{ botConfigured ? "Configured" : "Not configured" }}</dd>
              </div>
              <div>
                <dt>Callback</dt>
                <dd>{{ callbackConfigured ? "Configured" : "Not configured" }}</dd>
              </div>
              <div>
                <dt>Template</dt>
                <dd>{{ templateSelected ? "Selected" : "Missing" }}</dd>
              </div>
            </dl>
            <p v-if="!deliveryConfigured" class="survey-settings-note">
              <i class="pi pi-info-circle" /> Configure the Survey Delivery
              Integration in Mattermost settings before enabling production delivery.
            </p>
          </Card>
        </div>
      </div>

      <div class="survey-settings-actions">
        <div>
          <strong>Review conversation behavior before saving</strong>
          <span>Changes affect future conversation closes and automatic CSAT delivery.</span>
        </div>
        <PrimeButton
          class="settings-save-action"
          label="Save Conversation Settings"
          icon="pi pi-save"
          :loading="saving"
          @click="save"
        />
      </div>
    </div>
  </section>
</template>
