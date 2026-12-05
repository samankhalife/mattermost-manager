<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import PrimeButton from "primevue/button";
import PrimeTab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import Tag from "primevue/tag";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
import SurveyStatusTag from "../../components/surveys/SurveyStatusTag.vue";
import { useOperationToast } from "../../composables/useOperationToast";
import { surveysApi } from "../../surveys/api";
import { campaignActions } from "../../surveys/validators";
import type {
  SurveyAuditEvent,
  SurveyCampaign,
  SurveyDelivery,
} from "../../surveys/types";

const route = useRoute();
const router = useRouter();
const toast = useOperationToast();
const id = Number(route.params.id);
const campaign = ref<SurveyCampaign>();
const deliveries = ref<SurveyDelivery[]>([]);
const audit = ref<SurveyAuditEvent[]>([]);
const tab = ref("overview");
const loading = ref(true);
const actionKey = ref("");
const error = ref("");
const editable = computed(() =>
  Boolean(campaign.value && ["draft", "ready"].includes(campaign.value.status)),
);
function targetLabel(value: string) {
  return (
    (
      {
        selected_channels: "Selected channels",
        selected_teams: "Channels in selected teams",
        all_active_channels: "All active channels",
      } as Record<string, string>
    )[value] ?? value.replaceAll("_", " ")
  );
}
function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : "—";
}
async function load() {
  loading.value = true;
  try {
    campaign.value = await surveysApi.campaign(id);
    const [d, a] = await Promise.all([
      surveysApi.deliveries(id),
      surveysApi.audit(id),
    ]);
    deliveries.value = d.data ?? [];
    audit.value = a.data ?? [];
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Campaign unavailable";
  } finally {
    loading.value = false;
  }
}
async function action(name: string) {
  actionKey.value = name;
  try {
    await surveysApi.action(id, name);
    toast.success(`${name.replaceAll("-", " ")} completed.`);
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Campaign operation failed",
    );
  } finally {
    actionKey.value = "";
  }
}
async function remove() {
  if (
    !confirm(
      "Delete this draft campaign? This permanently removes its audience snapshot.",
    )
  )
    return;
  actionKey.value = "delete";
  try {
    await surveysApi.deleteCampaign(id);
    toast.success("Campaign deleted.");
    void router.push("/surveys/campaigns");
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to delete campaign",
    );
  } finally {
    actionKey.value = "";
  }
}
onMounted(load);
</script>

<template>
  <section>
    <Loading v-if="loading && !campaign" />
    <ErrorState v-else-if="error && !campaign" :message="error" @retry="load" />
    <template v-else-if="campaign">
      <div class="page-heading page-heading--actions survey-campaign-heading">
        <div>
          <p class="eyebrow">Surveys</p>
          <div class="survey-campaign-title">
            <h1>{{ campaign.name }}</h1>
            <SurveyStatusTag :status="campaign.status" />
          </div>
          <p class="muted">
            Monitor delivery progress, responses, and campaign history.
          </p>
        </div>
        <div class="survey-detail-actions">
          <PrimeButton
            label="Back"
            icon="pi pi-arrow-left"
            severity="secondary"
            outlined
            @click="router.push('/surveys/campaigns')"
          />
          <PrimeButton
            v-if="editable"
            label="Edit"
            icon="pi pi-pencil"
            severity="secondary"
            outlined
            @click="router.push(`/surveys/campaigns/${id}/edit`)"
          />
          <PrimeButton
            v-if="editable"
            label="Delete"
            icon="pi pi-trash"
            severity="danger"
            outlined
            :loading="actionKey === 'delete'"
            @click="remove"
          />
          <PrimeButton
            v-if="campaignActions(campaign.status).canPause"
            label="Pause"
            icon="pi pi-pause"
            outlined
            :loading="actionKey === 'pause'"
            @click="action('pause')"
          />
          <PrimeButton
            v-if="campaignActions(campaign.status).canResume"
            label="Resume"
            icon="pi pi-play"
            :loading="actionKey === 'resume'"
            @click="action('resume')"
          />
          <PrimeButton
            v-if="campaignActions(campaign.status).canCancel"
            label="Cancel"
            severity="danger"
            outlined
            :loading="actionKey === 'cancel'"
            @click="action('cancel')"
          />
          <PrimeButton
            v-if="campaignActions(campaign.status).canRetry"
            label="Retry Failed"
            icon="pi pi-refresh"
            :loading="actionKey === 'retry-failed'"
            @click="action('retry-failed')"
          />
        </div>
      </div>
      <div class="survey-metrics survey-campaign-metrics">
        <div>
          <i class="pi pi-hashtag" /><strong>{{
            campaign.target_count ?? 0
          }}</strong
          ><span>Target channels</span>
        </div>
        <div>
          <i class="pi pi-send" /><strong>{{ campaign.sent_count }}</strong
          ><span>Sent</span>
        </div>
        <div>
          <i class="pi pi-star" /><strong>{{ campaign.responded_count }}</strong
          ><span>Responses</span>
        </div>
        <div>
          <i class="pi pi-chart-pie" /><strong
            >{{ campaign.coverage ?? 0 }}%</strong
          ><span>Coverage</span>
        </div>
        <div>
          <i class="pi pi-chart-line" /><strong>{{
            campaign.average_score ?? "—"
          }}</strong
          ><span>Average score</span>
        </div>
        <div :class="{ 'survey-metric-danger': campaign.failed_count }">
          <i class="pi pi-exclamation-circle" /><strong>{{
            campaign.failed_count
          }}</strong
          ><span>Failed</span>
        </div>
      </div>
      <Tabs v-model:value="tab" class="analytics-tabs survey-campaign-tabs">
        <TabList>
          <PrimeTab value="overview">Overview</PrimeTab>
          <PrimeTab value="deliveries">Deliveries</PrimeTab>
          <PrimeTab value="responses">Responses</PrimeTab>
          <PrimeTab value="audit">Audit</PrimeTab>
        </TabList>
      </Tabs>
      <section
        v-if="tab === 'overview'"
        class="survey-panel survey-campaign-overview"
      >
        <header>
          <h2>Campaign snapshot</h2>
          <p>Configuration captured when this campaign was created.</p>
        </header>
        <div class="survey-campaign-snapshot">
          <div>
            <span>Template</span
            ><strong>{{
              campaign.template_name || `Version ${campaign.template_id}`
            }}</strong>
          </div>
          <div>
            <span>Target</span
            ><strong>{{ targetLabel(campaign.target_mode) }}</strong>
          </div>
          <div>
            <span>Created</span
            ><strong>{{ formatDate(campaign.created_at) }}</strong>
          </div>
          <div>
            <span>Scheduled</span
            ><strong>{{ formatDate(campaign.scheduled_at) }}</strong>
          </div>
          <div>
            <span>Expires</span
            ><strong>{{ formatDate(campaign.expires_at) }}</strong>
          </div>
          <div>
            <span>Status</span>
            <SurveyStatusTag :status="campaign.status" />
          </div>
        </div>
      </section>
      <section
        v-else-if="tab === 'deliveries'"
        class="survey-panel survey-campaign-table-panel"
      >
        <header>
          <h2>Deliveries</h2>
          <p>Per-channel Mattermost delivery state.</p>
        </header>
        <DataTable
          :value="deliveries"
          class="customers-table"
          striped-rows
          scrollable
          empty-message="No delivery targets have been created."
        >
          <Column field="team" header="Team" />
          <Column field="channel" header="Channel" />
          <Column header="Status"
            ><template #body="{ data }">
              <Tag
                :value="data.status"
                :severity="
                  data.status === 'sent'
                    ? 'success'
                    : data.status === 'failed'
                      ? 'danger'
                      : 'secondary'
                "
              />
            </template>
          </Column>
          <Column field="attempts" header="Attempts" />
          <Column field="responses" header="Responses" />
          <Column header="Sent at"
            ><template #body="{ data }">{{
              formatDate(data.sent_at)
            }}</template></Column
          >
          <Column header="Last error"
            ><template #body="{ data }"
              ><span :class="{ 'form-error': data.last_error }">{{
                data.last_error || "—"
              }}</span></template
            >
          </Column>
        </DataTable>
      </section>
      <section
        v-else-if="tab === 'responses'"
        class="survey-panel survey-campaign-empty"
      >
        <i class="pi pi-star" />
        <h2>Campaign responses</h2>
        <p>
          Open Survey Responses to inspect, filter, or export individual ratings
          for this campaign.
        </p>
        <PrimeButton
          label="Open Responses"
          icon="pi pi-arrow-right"
          icon-pos="right"
          @click="router.push(`/surveys/responses?campaign_id=${id}`)"
        />
      </section>
      <section v-else class="survey-panel">
        <header>
          <h2>Audit history</h2>
          <p>Status and configuration changes recorded for this campaign.</p>
        </header>
        <div v-if="audit.length" class="survey-audit">
          <article v-for="event in audit" :key="event.id">
            <span class="survey-audit-icon"><i class="pi pi-history" /></span>
            <div>
              <strong>{{ event.action.replaceAll("_", " ") }}</strong
              ><span
                >{{ event.actor || "System" }} ·
                {{ formatDate(event.created_at) }}</span
              >
              <p v-if="event.details">{{ event.details }}</p>
            </div>
          </article>
        </div>
        <div v-else class="survey-campaign-empty">
          <i class="pi pi-history" />
          <p>No audit events recorded.</p>
        </div>
      </section>
    </template>
  </section>
</template>
