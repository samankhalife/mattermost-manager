<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import InputText from "primevue/inputtext";
import Select from "primevue/select";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import PrimeButton from "primevue/button";
import Message from "primevue/message";
import SurveyMattermostPreview from "../../components/surveys/SurveyMattermostPreview.vue";
import SurveyScoreOptions from "../../components/surveys/SurveyScoreOptions.vue";
import { surveysApi } from "../../surveys/api";
import type { SurveyType } from "../../surveys/types";
import { surveyVariables, validateTemplate } from "../../surveys/validators";

const props = defineProps<{ surveyType: SurveyType }>();
const route = useRoute();
const router = useRouter();
const id = Number(route.params.id || 0);
const saving = ref(false);
const loadingError = ref("");
const errors = ref<Record<string, string>>({});
const isConversation = computed(() => props.surveyType === "conversation_csat");
const basePath = computed(() =>
  isConversation.value
    ? "/surveys/conversation/templates"
    : "/surveys/campaigns/templates",
);
const form = reactive({
  name: "",
  survey_type: props.surveyType,
  locale: "fa",
  is_active: true,
  title: "",
  message: "میزان رضایت خود را از پاسخ‌گویی کارشناسان ما اعلام کنید.",
  close_confirmation_text: "✅ گفتگو با موفقیت بسته شد.",
  thank_you_text: "🙏 از ثبت نظر شما متشکریم.",
  low_score_text: "متأسفیم که تجربه مطلوبی نداشتید.",
  option_labels: ["⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"],
});
const valid = computed(
  () => !loadingError.value && !Object.keys(validateTemplate(form)).length,
);
function insertVariable(v: string) {
  form.message += ` {{${v}}}`;
}
function variableLabel(v: string) {
  return `{{${v}}}`;
}
async function save() {
  form.survey_type = props.surveyType;
  errors.value = validateTemplate(form);
  if (Object.keys(errors.value).length) return;
  saving.value = true;
  try {
    if (id) await surveysApi.updateTemplate(id, form);
    else await surveysApi.createTemplate(form);
    void router.push(basePath.value);
  } finally {
    saving.value = false;
  }
}
onMounted(async () => {
  if (!id) return;
  try {
    const template = await surveysApi.template(id);
    if (template.survey_type !== props.surveyType) {
      loadingError.value = "This template belongs to the other survey area.";
      return;
    }
    Object.assign(form, template, { survey_type: props.surveyType });
  } catch (cause) {
    loadingError.value =
      cause instanceof Error ? cause.message : "Unable to load template.";
  }
});
</script>
<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">
        {{ isConversation ? "Conversation Surveys" : "Campaign Surveys" }}
      </p>
      <h1>{{ id ? "Edit" : "New" }} {{ isConversation ? "Conversation" : "Campaign" }} Template</h1>
    </div>
    <Message v-if="loadingError" severity="error" :closable="false">{{
      loadingError
    }}</Message>
    <div v-else class="survey-wizard">
      <form class="survey-wizard-main survey-form-grid" @submit.prevent="save">
        <label
          ><span>Name</span> <InputText v-model="form.name" /><small
            v-if="errors.name"
            class="field-error"
            >{{ errors.name }}</small
          > </label
        ><label
          ><span>Locale</span
          ><Select v-model="form.locale" :options="['fa', 'en']" /></label
        ><label class="survey-inline"
          ><span>Active</span> <ToggleSwitch v-model="form.is_active" /> </label
        ><label v-if="isConversation" class="span-2"
          ><span>Close confirmation</span
          ><Textarea v-model="form.close_confirmation_text" rows="2" /></label
        ><label class="span-2"
          ><span>Question</span
          ><Textarea v-model="form.message" rows="4" /><small
            v-if="errors.message || errors.variables"
            class="field-error"
            >{{ errors.message || errors.variables }}</small
          ></label
        >
        <div class="span-2 survey-variables">
          <span>Variables</span
          ><button
            v-for="v in surveyVariables"
            :key="v"
            type="button"
            @click="insertVariable(v)"
          >
            {{ variableLabel(v) }}
          </button>
        </div>
        <SurveyScoreOptions class="span-2" v-model="form.option_labels" /><label
          class="span-2"
          ><span>Thank-you</span
          ><Textarea v-model="form.thank_you_text" rows="2" /></label
        ><label class="span-2"
          ><span>Low-score follow-up</span
          ><Textarea v-model="form.low_score_text" rows="2"
        /></label>
        <div class="form-actions span-2">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            @click="router.push(basePath)"
          />
          <PrimeButton
            type="submit"
            label="Save Version"
            icon="pi pi-save"
            :loading="saving"
            :disabled="!valid"
          />
        </div>
      </form>
      <aside class="survey-wizard-preview">
        <SurveyMattermostPreview
          :message="form.message"
          :options="form.option_labels"
          :locale="form.locale"
        />
      </aside>
    </div>
  </section>
</template>
