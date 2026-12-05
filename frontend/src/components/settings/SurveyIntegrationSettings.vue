<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import Dialog from "primevue/dialog";
import Select from "primevue/select";
import Tag from "primevue/tag";
import Card from "../Card.vue";
import Loading from "../Loading.vue";
import { useAuthStore } from "../../auth/store";
import { useOperationToast } from "../../composables/useOperationToast";
import { surveysApi } from "../../surveys/api";
import type { SurveySettings } from "../../surveys/types";

const auth = useAuthStore();
const toast = useOperationToast();
const canManage = computed(() => auth.canManage("surveys.settings.manage"));
const loading = ref(true);
const saving = ref<"bot" | "callback" | "">("");
const testing = ref<"bot" | "survey" | "">("");
const error = ref("");
const testDialogOpen = ref(false);
const testTargetsLoading = ref(false);
const testTeamID = ref<number>();
const testChannelID = ref<number>();
const testTeams = ref<Array<{ id: number; name: string }>>([]);
const testChannels = ref<Array<{ id: number; name: string; channel_name: string }>>([]);
let testTargetSequence = 0;
const form = reactive<SurveySettings>({
  central_end_enabled: false,
  close_confirmation_enabled: false,
  automatic_csat_enabled: false,
  send_delay_seconds: 0,
  conversation_expiry_hours: 72,
  campaign_expiry_days: 7,
  cooldown_hours: 24,
  allow_response_change: true,
  low_score_threshold: 2,
  satisfied_score_threshold: 4,
  delivery_rate_per_minute: 30,
  batch_size: 20,
  default_locale: "fa",
  monthly_timezone: "Asia/Tehran",
  expected_bot_username: "",
  callback_base_url: "",
});
const botReady = computed(() => Boolean(form.resolved_bot_user_id));
const resolvedBotUsername = computed(
  () =>
    form.resolved_bot_username ||
    (botReady.value ? form.expected_bot_username : "") ||
    "",
);
const callbackBaseURL = computed(() =>
  (form.callback_base_url || form.callback_url || "").replace(/\/$/, ""),
);
const callbackEndpoint = computed(() =>
  callbackBaseURL.value
    ? `${callbackBaseURL.value}/api/mattermost/surveys/respond`
    : "Not configured",
);
const callbackReady = computed(() => {
  try {
    const url = new URL(callbackBaseURL.value);
    return (
      url.protocol === "https:" &&
      !["localhost", "127.0.0.1"].includes(url.hostname)
    );
  } catch {
    return false;
  }
});
function statusSeverity(ready: boolean): "success" | "warn" {
  return ready ? "success" : "warn";
}
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const settings = await surveysApi.settings();
    Object.assign(form, settings);
    form.callback_base_url =
      settings.callback_base_url || settings.callback_url || "";
  } catch (cause) {
    error.value =
      cause instanceof Error
        ? cause.message
        : "Survey integration settings unavailable.";
  } finally {
    loading.value = false;
  }
}
async function save(section: "bot" | "callback") {
  if (!canManage.value) return;
  saving.value = section;
  error.value = "";
  try {
    Object.assign(form, await surveysApi.updateSettings(form));
    toast.success(
      section === "bot"
        ? "System Bot settings saved."
        : "Callback settings saved.",
    );
  } catch (cause) {
    error.value =
      cause instanceof Error
        ? cause.message
        : "Unable to save survey integration settings.";
    toast.error(error.value);
  } finally {
    saving.value = "";
  }
}
async function testBot() {
  testing.value = "bot";
  error.value = "";
  try {
    const result = await surveysApi.testBot();
    form.resolved_bot_username = result.username;
    form.resolved_bot_user_id = result.user_id;
    toast.success("Bot identity validated.");
    await load();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Test failed.";
    toast.error(error.value);
  } finally {
    testing.value = "";
  }
}
function resetTestTarget() {
  testTeamID.value = undefined;
  testChannelID.value = undefined;
  testChannels.value = [];
}
async function openTestSurvey() {
  resetTestTarget();
  testDialogOpen.value = true;
  testTargetsLoading.value = true;
  try {
    const response = await surveysApi.testSurveyTargets();
    testTeams.value = response.data.teams ?? [];
  } catch (cause) {
    toast.error(cause instanceof Error ? cause.message : "Test survey destinations are unavailable.");
  } finally {
    testTargetsLoading.value = false;
  }
}
async function loadTestChannels(teamID?: number) {
  testChannelID.value = undefined;
  testChannels.value = [];
  if (!teamID) return;
  const sequence = ++testTargetSequence;
  testTargetsLoading.value = true;
  try {
    const response = await surveysApi.testSurveyTargets(teamID);
    if (sequence !== testTargetSequence || testTeamID.value !== teamID) return;
    testChannels.value = response.data.channels ?? [];
  } catch (cause) {
    if (sequence === testTargetSequence)
      toast.error(cause instanceof Error ? cause.message : "Team channels are unavailable.");
  } finally {
    if (sequence === testTargetSequence) testTargetsLoading.value = false;
  }
}
async function sendTestSurvey() {
  if (!testTeamID.value || !testChannelID.value || testing.value) return;
  testing.value = "survey";
  try {
    await surveysApi.testSurvey({ team_id: testTeamID.value, channel_id: testChannelID.value });
    toast.success("Test survey queued.", "Test survey sent");
    testDialogOpen.value = false;
    resetTestTarget();
  } catch (cause) {
    toast.error(cause instanceof Error ? cause.message : "Test survey failed.");
  } finally {
    testing.value = "";
  }
}
onMounted(load);
</script>

<template>
  <Loading v-if="loading" />
  <section v-else class="survey-integration-settings">
    <Message v-if="error" severity="error" :closable="false">{{
      error
    }}</Message>
    <Message v-if="!canManage" severity="info" :closable="false"
      >You have read-only access to Survey Bot integration settings.</Message
    >
    <Card class="survey-settings-card survey-settings-diagnostic-card"
      ><header class="survey-settings-card-heading">
        <span><i class="pi pi-user" /></span>
        <div>
          <h2>System Bot</h2>
          <p>Validate the Mattermost identity used to publish surveys.</p>
        </div>
        <Tag
          :value="botReady ? 'Ready' : 'Not validated'"
          :severity="statusSeverity(botReady)"
        />
      </header>
      <label class="field survey-settings-edit-field"
        ><span>Bot username</span
        ><InputText
          v-model="form.expected_bot_username"
          fluid
          placeholder="system-bot"
          :disabled="!canManage"
        /><small
          >Enter the Mattermost username used to publish survey messages.</small
        ></label
      >
      <dl class="survey-settings-definition">
        <div>
          <dt>Resolved username</dt>
          <dd>{{ resolvedBotUsername || "—" }}</dd>
        </div>
        <div>
          <dt>User ID</dt>
          <dd>{{ form.resolved_bot_user_id || "—" }}</dd>
        </div>
        <div>
          <dt>Token</dt>
          <dd>Configured in Mattermost Settings</dd>
        </div>
      </dl>
      <div class="survey-settings-card-actions">
        <div class="survey-settings-secondary-actions">
          <PrimeButton
            label="Validate Bot"
            icon="pi pi-check-circle"
            severity="secondary"
            outlined
            :loading="testing === 'bot'"
            :disabled="!canManage"
            @click="testBot"
          /><PrimeButton
            label="Send Test Survey"
            icon="pi pi-send"
            severity="secondary"
            outlined
            :disabled="!canManage || !botReady || !callbackBaseURL"
            @click="openTestSurvey"
          />
        </div>
        <PrimeButton
          label="Save Bot"
          icon="pi pi-save"
          severity="success"
          :loading="saving === 'bot'"
          :disabled="!canManage"
          @click="save('bot')"
        /></div
    ></Card>
    <Card class="survey-settings-card survey-settings-diagnostic-card"
      ><header class="survey-settings-card-heading">
        <span><i class="pi pi-link" /></span>
        <div>
          <h2>Callback</h2>
          <p>Interactive survey responses require a public HTTPS endpoint.</p>
        </div>
        <Tag
          :value="callbackReady ? 'Ready' : 'Not configured'"
          :severity="statusSeverity(callbackReady)"
        />
      </header>
      <label class="field survey-settings-edit-field"
        ><span>Callback Base URL</span
        ><InputText
          v-model="form.callback_base_url"
          type="url"
          fluid
          placeholder="http://host.docker.internal:8081"
          :disabled="!canManage"
        /><small
          >Enter the Manager API base URL reachable from Mattermost. For local
          Docker use http://host.docker.internal:8081.</small
        ></label
      >
      <dl class="survey-settings-definition">
        <div>
          <dt>Response endpoint</dt>
          <dd>{{ callbackEndpoint }}</dd>
        </div>
        <div>
          <dt>Status</dt>
          <dd>
            {{
              callbackReady
                ? "Public HTTPS URL configured"
                : "Not reachable from Mattermost"
            }}
          </dd>
        </div>
      </dl>
      <Message v-if="!callbackReady" severity="warn" :closable="false"
        >Live response buttons require a public HTTPS callback URL. Local
        preview can still be used.</Message
      >
      <div v-if="canManage" class="survey-settings-card-actions">
        <PrimeButton
          label="Save Callback"
          icon="pi pi-save"
          severity="success"
          :loading="saving === 'callback'"
          @click="save('callback')"
        /></div
    ></Card>
    <Dialog
      v-model:visible="testDialogOpen"
      modal
      header="Send Test Survey"
      :style="{ width: 'min(620px, calc(100vw - 32px))' }"
      :closable="testing !== 'survey'"
      @hide="resetTestTarget"
    >
      <div class="survey-settings-field-grid">
        <label class="field">
          <span>Team</span>
          <Select
            v-model="testTeamID"
            :options="testTeams"
            option-label="name"
            option-value="id"
            filter
            fluid
            placeholder="Select team"
            :loading="testTargetsLoading && !testTeamID"
            :disabled="testing === 'survey'"
            @change="loadTestChannels(testTeamID)"
          />
        </label>
        <label class="field">
          <span>Channel</span>
          <Select
            v-model="testChannelID"
            :options="testChannels"
            option-label="name"
            option-value="id"
            filter
            fluid
            placeholder="Select channel"
            :loading="testTargetsLoading && Boolean(testTeamID)"
            :disabled="!testTeamID || testing === 'survey'"
          >
            <template #option="{ option }">
              <div><strong>{{ option.name }}</strong><small class="muted"> #{{ option.channel_name }}</small></div>
            </template>
          </Select>
          <small v-if="testTeamID && !testTargetsLoading && !testChannels.length" class="muted">No active channels are available for this team.</small>
        </label>
      </div>
      <template #footer>
        <PrimeButton
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="testing === 'survey'"
          @click="testDialogOpen = false"
        />
        <PrimeButton
          label="Send Test Survey"
          icon="pi pi-send"
          :loading="testing === 'survey'"
          :disabled="!testTeamID || !testChannelID"
          @click="sendTestSurvey"
        />
      </template>
    </Dialog>
  </section>
</template>
