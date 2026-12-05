<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import Card from "primevue/card";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import { surveysApi } from "../../surveys/api";
import type { SurveyTemplate, SurveyType } from "../../surveys/types";

const props = defineProps<{ surveyType: SurveyType }>();
const router = useRouter();
const rows = ref<SurveyTemplate[]>([]);
const loading = ref(true);
const error = ref("");
const isConversation = computed(() => props.surveyType === "conversation_csat");
const basePath = computed(() =>
  isConversation.value
    ? "/surveys/conversation/templates"
    : "/surveys/campaigns/templates",
);

function formatDate(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString();
}
async function load() {
  loading.value = true;
  try {
    rows.value = (await surveysApi.templates(props.surveyType)).data ?? [];
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Templates unavailable";
  } finally {
    loading.value = false;
  }
}
async function action(id: number, name: string) {
  await surveysApi.templateAction(id, name);
  await load();
}
onMounted(load);
</script>

<template>
  <section>
    <div class="page-heading page-heading--actions survey-templates-heading">
      <div>
        <p class="eyebrow">
          {{ isConversation ? "Conversation Surveys" : "Campaign Surveys" }}
        </p>
        <h1>{{ isConversation ? "Conversation Templates" : "Campaign Templates" }}</h1>
        <p class="muted">
          {{
            isConversation
              ? "Versioned CSAT content sent after conversations close."
              : "Versioned content used by general survey campaigns."
          }}
        </p>
      </div>
      <PrimeButton
        label="New Template"
        icon="pi pi-plus"
        @click="router.push(`${basePath}/new`)"
      />
    </div>

    <Card class="customers-card survey-templates-card">
      <template #content>
        <Loading v-if="loading" />
        <ErrorState v-else-if="error" :message="error" @retry="load" />
        <div v-else class="survey-templates-table-wrap">
          <DataTable
            :value="rows"
            class="customers-table survey-templates-table"
            striped-rows
          >
            <Column header="Template">
              <template #body="{ data }">
                <div class="survey-template-primary-cell">
                  <strong>{{ data.name }}</strong>
                  <small>{{ isConversation ? "Conversation CSAT" : "Campaign Survey" }}</small>
                </div>
              </template>
            </Column>
            <Column header="Locale">
              <template #body="{ data }">
                <span class="survey-template-locale ltr">{{
                  data.locale?.toUpperCase() || "—"
                }}</span>
              </template>
            </Column>
            <Column header="Version">
              <template #body="{ data }">
                <span class="survey-template-version ltr">v{{ data.version_number }}</span>
              </template>
            </Column>
            <Column header="Question">
              <template #body="{ data }">
                <span
                  class="survey-template-question"
                  dir="auto"
                  :title="data.message || ''"
                >
                  {{ data.message || "—" }}
                </span>
              </template>
            </Column>
            <Column header="Status">
              <template #body="{ data }">
                <Tag
                  :value="data.is_active ? 'Active' : 'Inactive'"
                  :severity="data.is_active ? 'success' : 'secondary'"
                />
              </template>
            </Column>
            <Column header="Updated" class="survey-template-updated-column">
              <template #body="{ data }">
                <time class="ltr" :datetime="data.updated_at || undefined">{{
                  formatDate(data.updated_at)
                }}</time>
              </template>
            </Column>
            <Column header="Actions" class="survey-template-actions-column">
              <template #body="{ data }">
                <div class="row-actions survey-template-actions">
                  <PrimeButton
                    icon="pi pi-pencil"
                    size="small"
                    text
                    rounded
                    aria-label="Edit template"
                    v-tooltip.top="'Edit'"
                    @click="router.push(`${basePath}/${data.id}`)"
                  />
                  <PrimeButton
                    :icon="data.is_active ? 'pi pi-ban' : 'pi pi-check'"
                    size="small"
                    text
                    rounded
                    :aria-label="data.is_active ? 'Deactivate template' : 'Activate template'"
                    v-tooltip.top="data.is_active ? 'Deactivate' : 'Activate'"
                    @click="action(data.id, data.is_active ? 'deactivate' : 'activate')"
                  />
                  <PrimeButton
                    icon="pi pi-copy"
                    size="small"
                    text
                    rounded
                    aria-label="Duplicate template"
                    v-tooltip.top="'Duplicate'"
                    @click="action(data.id, 'duplicate')"
                  />
                </div>
              </template>
            </Column>
            <template #empty>
              <span class="muted">
                No {{ isConversation ? "conversation" : "campaign" }} templates found.
              </span>
            </template>
          </DataTable>
        </div>
      </template>
    </Card>
  </section>
</template>
