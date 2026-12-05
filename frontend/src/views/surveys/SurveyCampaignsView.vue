<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import InputText from "primevue/inputtext";
import Card from "../../components/Card.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
import SurveyStatusTag from "../../components/surveys/SurveyStatusTag.vue";
import { surveysApi } from "../../surveys/api";
import { useOperationToast } from "../../composables/useOperationToast";
import type { SurveyCampaign } from "../../surveys/types";
const router = useRouter(),
  toast = useOperationToast(),
  rows = ref<SurveyCampaign[]>([]),
  loading = ref(true),
  error = ref(""),
  search = ref(""),
  status = ref("");
async function load() {
  loading.value = true;
  try {
    const q = new URLSearchParams();
    if (search.value) q.set("search", search.value);
    if (status.value) q.set("status", status.value);
    rows.value = (await surveysApi.campaigns(q.toString())).data ?? [];
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Campaigns unavailable";
  } finally {
    loading.value = false;
  }
}
async function action(id: number, name: string) {
  try {
    await surveysApi.action(id, name);
    toast.success(`${name} completed.`);
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Campaign operation failed");
  }
}
async function edit(id: number) {
  void router.push(`/surveys/campaigns/${id}/edit`);
}
async function remove(id: number) {
  if (
    !confirm("Delete this draft campaign? This removes its audience snapshot.")
  )
    return;
  try {
    await surveysApi.deleteCampaign(id);
    toast.success("Campaign deleted.");
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to delete campaign");
  }
}
onMounted(load);
</script>
<template>
  <section>
    <div class="page-heading page-heading--actions survey-index-heading">
      <div>
        <p class="eyebrow">Surveys</p>
        <h1>Campaigns</h1>
        <p class="muted">
          Channel satisfaction campaigns, delivery progress, and scheduling.
        </p>
      </div>
      <PrimeButton
        label="Create Campaign"
        icon="pi pi-plus"
        @click="router.push('/surveys/campaigns/new')"
      />
    </div>
    <Card>
      <div class="survey-toolbar">
        <InputText
          v-model="search"
          placeholder="Search campaigns"
          @keyup.enter="load"
        /><Select
          v-model="status"
          :options="[
            'draft',
            'ready',
            'scheduled',
            'queued',
            'sending',
            'paused',
            'completed',
            'completed_with_errors',
            'cancelled',
          ]"
          show-clear
          placeholder="Any status"
        />
        <PrimeButton label="Apply" @click="load" />
      </div>
      <Loading v-if="loading" />
      <ErrorState v-else-if="error" :message="error" @retry="load" />
      <DataTable v-else :value="rows" striped-rows scrollable>
        <Column field="name" header="Name" />
        <Column field="template_name" header="Template" />
        <Column field="target_count" header="Channels" />
        <Column field="sent_count" header="Sent" />
        <Column field="responded_count" header="Responses" />
        <Column field="coverage" header="Coverage" />
        <Column header="Status"
          ><template #body="{ data }">
            <SurveyStatusTag :status="data.status" />
          </template>
        </Column>
        <Column field="scheduled_at" header="Schedule" />
        <Column header="Actions"
          ><template #body="{ data }">
            <div class="row-actions">
              <PrimeButton
                icon="pi pi-eye"
                size="small"
                text
                rounded
                aria-label="View campaign"
                @click="router.push(`/surveys/campaigns/${data.id}`)"
              />
              <PrimeButton
                v-if="['draft', 'ready'].includes(data.status)"
                icon="pi pi-pencil"
                size="small"
                text
                rounded
                aria-label="Edit campaign"
                @click="edit(data.id)"
              />
              <PrimeButton
                v-if="['draft', 'ready'].includes(data.status)"
                icon="pi pi-trash"
                size="small"
                text
                rounded
                severity="danger"
                aria-label="Delete campaign"
                @click="remove(data.id)"
              />
              <PrimeButton
                v-if="data.status === 'paused'"
                icon="pi pi-play"
                size="small"
                text
                rounded
                aria-label="Resume"
                @click="action(data.id, 'resume')"
              />
              <PrimeButton
                v-if="['sending', 'queued'].includes(data.status)"
                icon="pi pi-pause"
                size="small"
                text
                rounded
                aria-label="Pause"
                @click="action(data.id, 'pause')"
              />
              <PrimeButton
                v-if="data.status === 'completed_with_errors'"
                icon="pi pi-refresh"
                size="small"
                text
                rounded
                aria-label="Retry failed"
                @click="action(data.id, 'retry-failed')"
              />
            </div>
          </template>
        </Column>
      </DataTable>
    </Card>
  </section>
</template>
