<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave, useRoute, useRouter } from "vue-router";
import Card from "primevue/card";
import Dialog from "primevue/dialog";
import InputNumber from "primevue/inputnumber";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import MultiSelect from "primevue/multiselect";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import SurveyMattermostPreview from "../../components/surveys/SurveyMattermostPreview.vue";
import SurveyScoreOptions from "../../components/surveys/SurveyScoreOptions.vue";
import { surveysApi } from "../../surveys/api";
import { useOperationToast } from "../../composables/useOperationToast";
import type {
  SurveyAudiencePreview,
  SurveyCampaign,
  SurveyOptions,
  SurveyTemplate,
} from "../../surveys/types";
import { validateTemplate } from "../../surveys/validators";

const route = useRoute();
const router = useRouter();
const toast = useOperationToast();
const campaignID = computed(() => Number(route.params.id || 0));
const editing = computed(() => campaignID.value > 0);
const step = ref(1);
const saving = ref(false);
const loading = ref(editing.value);
const error = ref("");
const previewLoading = ref(false);
const confirmOpen = ref(false);
const dirty = ref(false);
const options = ref<SurveyOptions>({
  templates: [],
  teams: [],
  channels: [],
  users: [],
  locales: ["fa", "en"],
  timezones: ["Asia/Tehran", "UTC"],
});
const templates = ref<SurveyTemplate[]>([]);
const preview = ref<SurveyAudiencePreview>();
const form = reactive({
  name: "",
  template_version_id: null as number | null,
  locale: "fa",
  title: "",
  message: "به‌طور کلی از خدمات پشتیبانی این ماه چقدر رضایت داشتید؟",
  option_labels: ["⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"],
  thank_you_text: "از ثبت نظر شما متشکریم.",
  target_mode: "selected_channels",
  team_ids: [] as Array<string | number>,
  channel_ids: [] as Array<string | number>,
  send_mode: "now",
  scheduled_at: "",
  timezone: "Asia/Tehran",
  expiry_days: 7,
  reminder_enabled: true,
  reminder_delay_hours: 24,
  max_reminders: 1,
  allow_response_change: true,
  rate_limit: 30,
  batch_size: 20,
});
const steps = ["Content", "Audience", "Schedule & Policy", "Review & Launch"];
const targetModes = [
  {
    label: "Selected Channels",
    value: "selected_channels",
    icon: "pi pi-hashtag",
  },
  {
    label: "Channels in Teams",
    value: "selected_teams",
    icon: "pi pi-sitemap",
  },
  {
    label: "All Active Channels",
    value: "all_active_channels",
    icon: "pi pi-globe",
  },
];
const contentErrors = computed(() =>
  validateTemplate({
    name: form.name,
    message: form.message,
    option_labels: form.option_labels,
  }),
);
const contentValid = computed(
  () =>
    Object.keys(contentErrors.value).length === 0 &&
    Boolean(form.template_version_id),
);
const audienceValid = computed(() =>
  Boolean(preview.value?.channels ?? preview.value?.eligible_channels),
);
const policyValid = computed(
  () =>
    form.expiry_days > 0 &&
    (!form.reminder_enabled ||
      form.reminder_delay_hours < form.expiry_days * 24) &&
    form.rate_limit > 0 &&
    form.batch_size > 0 &&
    (form.send_mode !== "schedule" || Boolean(form.scheduled_at)),
);
const canContinue = computed(() =>
  step.value === 1
    ? contentValid.value
    : step.value === 2
      ? audienceValid.value
      : step.value === 3
        ? policyValid.value
        : true,
);
const audienceRules = computed(() => ({
  channel_ids: form.channel_ids.map(String),
  team_ids: form.team_ids.map(String),
  expiry_days: form.expiry_days,
  reminder_enabled: form.reminder_enabled,
  reminder_delay_hours: form.reminder_delay_hours,
  max_reminders: form.max_reminders,
  allow_response_change: form.allow_response_change,
  rate_limit: form.rate_limit,
  batch_size: form.batch_size,
  title: form.title,
  question: form.message,
  option_labels: form.option_labels,
  thank_you_text: form.thank_you_text,
}));
const campaignPayload = computed(() => ({
  name: form.name.trim(),
  template_version_id: Number(form.template_version_id),
  target_mode: form.target_mode,
  locale: form.locale,
  audience_rules: audienceRules.value,
  scheduled_at:
    form.send_mode === "schedule" && form.scheduled_at
      ? new Date(form.scheduled_at).toISOString()
      : null,
  expires_at: new Date(Date.now() + form.expiry_days * 86400000).toISOString(),
}));

function applyTemplate(versionID: number | null) {
  const template = templates.value.find(
    (item) => item.version_id === versionID,
  );
  if (!template) return;
  form.template_version_id = template.version_id;
  form.locale = template.locale || form.locale;
  form.title = template.title || form.title;
  form.message = template.message || form.message;
  form.option_labels = [...(template.option_labels || form.option_labels)];
  form.thank_you_text = template.thank_you_text || form.thank_you_text;
}
async function loadOptions() {
  const [templateResponse, teamResponse, channelResponse] = await Promise.all([
    surveysApi.templates("general"),
    surveysApi.options("teams"),
    surveysApi.options("channels"),
  ]);
  templates.value = templateResponse.data || [];
  options.value = {
    ...options.value,
    templates: templates.value
      .filter(
        (template) => template.is_active && template.survey_type === "general",
      )
      .map((template) => ({
        label: `${template.name} (${template.locale.toUpperCase()})`,
        value: template.version_id,
      })),
    teams: ((teamResponse as any).data ?? []).map((item: any) => ({
      label: item.TeamName ?? item.team_name ?? item.name,
      value: item.TeamID ?? item.team_id ?? item.id,
    })),
    channels: ((channelResponse as any).data ?? []).map((item: any) => ({
      label: `${item.ChannelName ?? item.channel_name ?? item.name} (${item.TeamName ?? item.team_name ?? ""})`,
      value: item.ChannelID ?? item.channel_id ?? item.id,
    })),
  };
}
function hydrate(campaign: SurveyCampaign) {
  const value = campaign as SurveyCampaign & {
    template_version_id?: number;
    audience_rules?: Record<string, any>;
    locale?: string;
  };
  form.name = value.name;
  form.template_version_id = value.template_version_id || value.template_id;
  form.target_mode = value.target_mode;
  form.locale = value.locale || "fa";
  form.scheduled_at = value.scheduled_at ? value.scheduled_at.slice(0, 16) : "";
  form.send_mode = value.scheduled_at ? "schedule" : "now";
  const rules = value.audience_rules || {};
  form.channel_ids = rules.channel_ids || [];
  form.team_ids = rules.team_ids || [];
  form.title = rules.title || "";
  form.message = rules.question || form.message;
  form.option_labels = rules.option_labels || form.option_labels;
  form.thank_you_text = rules.thank_you_text || form.thank_you_text;
  form.expiry_days = rules.expiry_days || form.expiry_days;
  form.reminder_enabled = rules.reminder_enabled ?? form.reminder_enabled;
  form.reminder_delay_hours =
    rules.reminder_delay_hours || form.reminder_delay_hours;
  form.max_reminders = rules.max_reminders ?? form.max_reminders;
  form.allow_response_change =
    rules.allow_response_change ?? form.allow_response_change;
  form.rate_limit = rules.rate_limit || form.rate_limit;
  form.batch_size = rules.batch_size || form.batch_size;
}
async function audience() {
  previewLoading.value = true;
  error.value = "";
  try {
    preview.value = await surveysApi.previewAudience({
      target_mode: form.target_mode,
      audience_rules: audienceRules.value,
    });
  } catch (cause) {
    preview.value = undefined;
    error.value =
      cause instanceof Error ? cause.message : "Unable to preview audience";
    toast.error(error.value);
  } finally {
    previewLoading.value = false;
  }
}
async function persist() {
  const campaign = editing.value
    ? await surveysApi.updateCampaign(campaignID.value, campaignPayload.value)
    : await surveysApi.createCampaign(campaignPayload.value);
  dirty.value = false;
  return campaign;
}
async function saveDraft() {
  saving.value = true;
  error.value = "";
  try {
    const campaign = await persist();
    toast.success("Campaign draft saved.");
    void router.push(`/surveys/campaigns/${campaign.id}`);
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to save campaign";
    toast.error(error.value);
  } finally {
    saving.value = false;
  }
}
async function sendTest() {
  saving.value = true;
  error.value = "";
  try {
    const campaign = await persist();
    await surveysApi.action(campaign.id, "test");
    dirty.value = false;
    toast.success("Test survey queued.");
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to send test";
    toast.error(error.value);
  } finally {
    saving.value = false;
  }
}
async function launch() {
  saving.value = true;
  error.value = "";
  try {
    const campaign = await persist();
    if (!preview.value) await audience();
    if (!preview.value)
      throw new Error("Audience preview is required before launch.");
    await surveysApi.action(campaign.id, "snapshot-audience", preview.value);
    await surveysApi.action(campaign.id, "ready");
    await surveysApi.action(
      campaign.id,
      form.send_mode === "schedule" ? "schedule" : "launch",
      { scheduled_at: form.scheduled_at, timezone: form.timezone },
    );
    dirty.value = false;
    confirmOpen.value = false;
    toast.success(
      form.send_mode === "schedule"
        ? "Campaign scheduled."
        : "Campaign launch queued.",
    );
    void router.push(`/surveys/campaigns/${campaign.id}`);
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to launch campaign";
    toast.error(error.value);
  } finally {
    saving.value = false;
  }
}
async function next() {
  if (!canContinue.value) return;
  if (step.value === 1 && form.target_mode === "all_active_channels")
    await audience();
  step.value = Math.min(4, step.value + 1);
}
watch(
  form,
  () => {
    dirty.value = true;
    if (step.value <= 2) preview.value = undefined;
  },
  { deep: true },
);
onBeforeRouteLeave(
  () => !dirty.value || confirm("Discard unsaved campaign changes?"),
);
onMounted(async () => {
  try {
    await loadOptions();
    if (editing.value) {
      const campaign = await surveysApi.campaign(campaignID.value);
      if (!["draft", "ready"].includes(campaign.status)) {
        void router.replace(`/surveys/campaigns/${campaign.id}`);
        return;
      }
      hydrate(campaign);
    }
    dirty.value = false;
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to load campaign";
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">Campaign Surveys</p>
      <h1>{{ editing ? "Edit Campaign" : "Create Campaign" }}</h1>
      <p class="muted">
        Build, preview, target, and schedule a Mattermost satisfaction survey.
      </p>
    </div>
    <div class="survey-wizard-steps" aria-label="Campaign steps">
      <button
        v-for="(label, index) in steps"
        :key="label"
        :class="{ active: step === index + 1, complete: step > index + 1 }"
        :disabled="index + 1 > step && !canContinue"
        @click="step = index + 1"
      >
        <span>{{ index + 1 }}</span
        ><strong>{{ label }}</strong>
      </button>
    </div>
    <div v-if="loading" class="survey-wizard-loading">Loading campaign…</div>
    <div v-else class="survey-wizard">
      <Card class="survey-wizard-main"
        ><template #content>
          <section v-if="step === 1" class="survey-step">
            <header>
              <p>Step 1</p>
              <h2>Campaign content</h2>
              <span
                >Choose a template and customize the survey shown in
                Mattermost.</span
              >
            </header>
            <div class="survey-form-grid">
              <label class="span-2"
                ><span>Campaign name *</span>
                <InputText
                  v-model="form.name"
                  fluid
                  placeholder="Monthly satisfaction — October"
                /> </label
              ><label
                ><span>Template *</span
                ><Select
                  :model-value="form.template_version_id"
                  :options="options.templates"
                  option-label="label"
                  option-value="value"
                  filter
                  show-clear
                  fluid
                  placeholder="Choose a template"
                  @update:model-value="
                    (value) => applyTemplate(Number(value) || null)
                  " /></label
              ><label
                ><span>Locale</span
                ><Select
                  v-model="form.locale"
                  :options="options.locales"
                  fluid /></label
              ><label class="span-2"
                ><span>Question *</span
                ><Textarea
                  v-model="form.message"
                  rows="5"
                  auto-resize
                  fluid
                /><small>{{ form.message.length }} characters</small></label
              >
              <SurveyScoreOptions
                class="span-2"
                v-model="form.option_labels"
              /><label class="span-2"
                ><span>Thank-you message</span
                ><Textarea
                  v-model="form.thank_you_text"
                  rows="3"
                  auto-resize
                  fluid
              /></label>
            </div>
            <Message
              v-if="Object.keys(contentErrors).length"
              severity="warn"
              :closable="false"
              >Complete the campaign name, question, template, and all five
              score labels.</Message
            >
          </section>
          <section v-else-if="step === 2" class="survey-step">
            <header>
              <p>Step 2</p>
              <h2>Audience</h2>
              <span
                >Select where the survey will be posted, then preview the final
                audience.</span
              >
            </header>
            <SelectButton
              v-model="form.target_mode"
              :options="targetModes"
              option-label="label"
              option-value="value"
              :allow-empty="false"
              class="survey-target-modes"
            />
            <div class="survey-form-grid">
              <label v-if="form.target_mode === 'selected_teams'" class="span-2"
                ><span>Teams</span>
                <MultiSelect
                  v-model="form.team_ids"
                  :options="options.teams"
                  option-label="label"
                  option-value="value"
                  filter
                  display="chip"
                  fluid
                  placeholder="Select teams"
                /> </label
              ><label
                v-if="form.target_mode === 'selected_channels'"
                class="span-2"
                ><span>Channels</span>
                <MultiSelect
                  v-model="form.channel_ids"
                  :options="options.channels"
                  option-label="label"
                  option-value="value"
                  filter
                  display="chip"
                  fluid
                  placeholder="Select channels"
                />
              </label>
            </div>
            <div class="survey-audience-actions">
              <PrimeButton
                label="Preview Audience"
                icon="pi pi-users"
                :loading="previewLoading"
                @click="audience"
              />
            </div>
            <div v-if="preview" class="survey-audience-summary">
              <div>
                <strong>{{
                  preview.channels ?? preview.eligible_channels ?? 0
                }}</strong
                ><span>Target channels</span>
              </div>
              <div>
                <strong>{{ preview.eligible_users ?? 0 }}</strong
                ><span>Eligible users</span>
              </div>
              <div>
                <strong>{{
                  preview.excluded ?? preview.excluded_users ?? 0
                }}</strong
                ><span>Excluded</span>
              </div>
              <Message
                v-for="warning in preview.warnings || []"
                :key="warning"
                severity="warn"
                :closable="false"
                >{{ warning }}</Message
              >
            </div>
          </section>
          <section v-else-if="step === 3" class="survey-step">
            <header>
              <p>Step 3</p>
              <h2>Schedule & policy</h2>
              <span
                >Control delivery timing, reminders, expiry, and
                throughput.</span
              >
            </header>
            <div class="survey-policy-groups">
              <fieldset>
                <legend>Delivery</legend>
                <div class="survey-form-grid">
                  <label
                    ><span>Delivery</span
                    ><Select
                      v-model="form.send_mode"
                      :options="[
                        { label: 'Send now', value: 'now' },
                        { label: 'Schedule', value: 'schedule' },
                      ]"
                      option-label="label"
                      option-value="value"
                      fluid /></label
                  ><label v-if="form.send_mode === 'schedule'"
                    ><span>Schedule time</span>
                    <InputText
                      v-model="form.scheduled_at"
                      type="datetime-local"
                      fluid
                    /> </label
                  ><label
                    ><span>Timezone</span
                    ><Select
                      v-model="form.timezone"
                      :options="options.timezones"
                      filter
                      fluid /></label
                  ><label
                    ><span>Expiration days</span>
                    <InputNumber
                      v-model="form.expiry_days"
                      :min="1"
                      :max="90"
                      fluid
                    />
                  </label>
                </div>
              </fieldset>
              <fieldset>
                <legend>Reminder</legend>
                <div class="survey-form-grid">
                  <label class="survey-inline"
                    ><span>Enable reminder</span>
                    <ToggleSwitch v-model="form.reminder_enabled" /> </label
                  ><label
                    ><span>Delay hours</span>
                    <InputNumber
                      v-model="form.reminder_delay_hours"
                      :min="1"
                      :disabled="!form.reminder_enabled"
                      fluid
                    /> </label
                  ><label
                    ><span>Maximum reminders</span>
                    <InputNumber
                      v-model="form.max_reminders"
                      :min="0"
                      :max="5"
                      :disabled="!form.reminder_enabled"
                      fluid
                    />
                  </label>
                </div>
              </fieldset>
              <fieldset>
                <legend>Response & delivery controls</legend>
                <div class="survey-form-grid">
                  <label class="survey-inline"
                    ><span>Allow response changes</span>
                    <ToggleSwitch
                      v-model="form.allow_response_change"
                    /> </label
                  ><label
                    ><span>Rate per minute</span>
                    <InputNumber
                      v-model="form.rate_limit"
                      :min="1"
                      :max="1000"
                      fluid
                    /> </label
                  ><label
                    ><span>Batch size</span>
                    <InputNumber
                      v-model="form.batch_size"
                      :min="1"
                      :max="500"
                      fluid
                    />
                  </label>
                </div>
              </fieldset>
            </div>
            <Message v-if="!policyValid" severity="warn" :closable="false"
              >Check schedule, reminder, expiration, rate, and batch
              values.</Message
            >
          </section>
          <section v-else class="survey-step survey-review">
            <header>
              <p>Step 4</p>
              <h2>Review & launch</h2>
              <span
                >Confirm the content, audience snapshot, and delivery
                policy.</span
              >
            </header>
            <div class="survey-review-grid">
              <div>
                <span>Campaign</span><strong>{{ form.name }}</strong>
              </div>
              <div>
                <span>Locale</span><strong>{{ form.locale }}</strong>
              </div>
              <div>
                <span>Target mode</span
                ><strong>{{
                  targetModes.find((item) => item.value === form.target_mode)
                    ?.label
                }}</strong>
              </div>
              <div>
                <span>Target channels</span
                ><strong>{{
                  preview?.channels ?? preview?.eligible_channels ?? 0
                }}</strong>
              </div>
              <div>
                <span>Delivery</span
                ><strong>{{
                  form.send_mode === "schedule"
                    ? form.scheduled_at
                    : "Immediately"
                }}</strong>
              </div>
              <div>
                <span>Expiration</span
                ><strong>{{ form.expiry_days }} days</strong>
              </div>
              <div>
                <span>Reminder</span
                ><strong>{{
                  form.reminder_enabled
                    ? `${form.reminder_delay_hours}h ·
                  ${form.max_reminders} max`
                    : "Disabled"
                }}</strong>
              </div>
              <div>
                <span>Response changes</span
                ><strong>{{
                  form.allow_response_change ? "Allowed" : "Locked"
                }}</strong>
              </div>
            </div>
            <Message severity="warn" :closable="false"
              >Launching posts this survey to the snapshotted channel audience.
              Confirm targets before continuing.</Message
            >
          </section>
          <div class="survey-wizard-actions">
            <PrimeButton
              v-if="step > 1"
              label="Back"
              icon="pi pi-arrow-left"
              severity="secondary"
              outlined
              @click="step--"
            /><span />
            <PrimeButton
              v-if="step < 4"
              label="Continue"
              icon="pi pi-arrow-right"
              icon-pos="right"
              :disabled="!canContinue"
              @click="next"
            /><template v-else>
              <PrimeButton
                label="Save Draft"
                severity="secondary"
                outlined
                :loading="saving"
                @click="saveDraft"
              />
              <PrimeButton
                label="Send Test"
                severity="secondary"
                outlined
                :loading="saving"
                @click="sendTest"
              />
              <PrimeButton
                :label="
                  form.send_mode === 'schedule' ? 'Schedule' : 'Launch Now'
                "
                icon="pi pi-send"
                :loading="saving"
                :disabled="!audienceValid || !policyValid"
                @click="confirmOpen = true"
              />
            </template>
          </div> </template
      ></Card>
      <aside class="survey-wizard-preview">
        <div class="survey-preview-title">
          <div>
            <span>Mattermost Preview</span><small>Updates as you edit</small>
          </div>
          <i class="pi pi-eye" />
        </div>
        <SurveyMattermostPreview
          :message="form.message"
          :options="form.option_labels"
          :locale="form.locale"
        />
      </aside>
    </div>
    <Dialog
      v-model:visible="confirmOpen"
      modal
      :header="
        form.send_mode === 'schedule' ? 'Schedule campaign' : 'Launch campaign'
      "
      :style="{ width: 'min(34rem, calc(100vw - 2rem))' }"
    >
      <div class="survey-launch-confirm">
        <i class="pi pi-send" />
        <div>
          <strong>{{ form.name }}</strong>
          <p>
            This survey will be posted to
            {{
              preview?.channels ?? preview?.eligible_channels ?? 0
            }}
            snapshotted channels.
          </p>
        </div>
      </div>
      <div class="form-actions">
        <PrimeButton
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="saving"
          @click="confirmOpen = false"
        />
        <PrimeButton
          :label="
            form.send_mode === 'schedule'
              ? 'Confirm Schedule'
              : 'Confirm Launch'
          "
          icon="pi pi-check"
          :loading="saving"
          @click="launch"
        />
      </div>
    </Dialog>
  </section>
</template>
