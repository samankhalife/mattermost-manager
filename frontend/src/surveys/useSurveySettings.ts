import { onMounted, reactive, ref } from "vue";
import { useOperationToast } from "../composables/useOperationToast";
import { surveysApi } from "./api";
import type { SurveyOptions, SurveySettings, SurveyType } from "./types";

const defaultSettings = (): SurveySettings => ({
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
  feature_flags: {
    central_end: false,
    confirmation: false,
    auto_csat: false,
    reminders: false,
    campaign_creation: true,
    campaign_launch: false,
    vote_update: true,
    export: false,
    scheduling: false,
  },
});

const defaultOptions = (): SurveyOptions => ({
  templates: [],
  teams: [],
  channels: [],
  users: [],
  locales: ["fa", "en"],
  timezones: ["Asia/Tehran", "UTC"],
});

export function useSurveySettings(type: SurveyType, savedMessage: string) {
  const toast = useOperationToast();
  const loading = ref(true);
  const saving = ref(false);
  const options = ref<SurveyOptions>(defaultOptions());
  const form = reactive<SurveySettings>(defaultSettings());

  function applySettings(settings: SurveySettings) {
    const featureFlags = {
      ...form.feature_flags,
      ...settings.feature_flags,
    };
    Object.assign(form, settings, {
      callback_base_url: settings.callback_base_url || settings.callback_url || "",
      feature_flags: featureFlags,
    });
  }

  async function load() {
    loading.value = true;
    try {
      const [settings, optionResponse] = await Promise.all([
        surveysApi.settings(),
        surveysApi.options(type),
      ]);
      applySettings(settings);
      options.value = optionResponse.data;
    } catch (cause) {
      toast.error(
        cause instanceof Error ? cause.message : "Survey settings unavailable.",
        "Unable to load survey settings",
      );
    } finally {
      loading.value = false;
    }
  }

  async function save() {
    saving.value = true;
    try {
      // The API stores one settings document, so each domain submits the full
      // loaded document to preserve values managed by the other settings page.
      applySettings(await surveysApi.updateSettings(form));
      toast.success(savedMessage, "Survey settings saved");
    } catch (cause) {
      toast.error(
        cause instanceof Error ? cause.message : "Unable to save survey settings.",
        "Unable to save survey settings",
      );
    } finally {
      saving.value = false;
    }
  }

  onMounted(load);

  return { loading, saving, options, form, save };
}
