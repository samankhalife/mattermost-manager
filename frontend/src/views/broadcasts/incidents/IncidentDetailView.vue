<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import Card from "primevue/card";
import Dialog from "primevue/dialog";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import Textarea from "primevue/textarea";
import ErrorState from "../../../components/ErrorState.vue";
import Loading from "../../../components/Loading.vue";
import { incidentsApi } from "../../../incidents/api";
import type {
  ExternalIncident,
  IncidentPublication,
  IncidentUpdate,
} from "../../../incidents/types";

const route = useRoute();
const router = useRouter();
const incident = ref<ExternalIncident>();
const updates = ref<IncidentUpdate[]>([]);
const publication = ref<IncidentPublication | null>(null);
const loading = ref(true);
const error = ref("");
const actionError = ref("");
const publishing = ref<number | null>(null);
const editorOpen = ref(false);
const editorMode = ref<"synced" | "custom">("synced");
const editorMessage = ref("");
const selectedUpdate = ref<IncidentUpdate | null>(null);
const customCommandKey = ref("");
let refreshTimer: number | undefined;

const targets = computed(() => publication.value?.targets ?? []);
const publishedTargets = computed(() =>
  targets.value.filter(
    (target) => target.status === "sent" && Boolean(target.root_post_id),
  ),
);
const hasPublishedThread = computed(() => publishedTargets.value.length > 0);
const publicationStatusLabel = computed(() => {
  switch (publication.value?.status) {
    case "queued":
      return "Queued";
    case "sending":
      return "Publishing";
    case "completed":
      return "Published";
    case "completed_with_errors":
      return "Published with errors";
    case "failed":
      return "Failed";
    default:
      return publication.value?.status || "Not published";
  }
});
const publicationStatusSeverity = computed(() => {
  switch (publication.value?.status) {
    case "completed":
      return "success";
    case "completed_with_errors":
      return "warn";
    case "failed":
      return "danger";
    default:
      return "info";
  }
});
const initialUpdateID = computed(() => {
  const ordered = [...updates.value].sort((left, right) => {
    const timeDifference =
      new Date(left.published_at).getTime() -
      new Date(right.published_at).getTime();
    return timeDifference || left.id - right.id;
  });
  return ordered[0]?.id;
});

function severity(status: string) {
  return status === "resolved"
    ? "success"
    : status === "monitoring"
      ? "info"
      : status === "identified"
        ? "warn"
        : "danger";
}
function updateState(id: number) {
  return publication.value?.updates?.find(
    (item) => item.incident_update_id === id,
  );
}
async function load(background = false) {
  if (!background) loading.value = true;
  try {
    const id = Number(route.params.id);
    const [detail, timeline, pub] = await Promise.all([
      incidentsApi.detail(id),
      incidentsApi.updates(id),
      incidentsApi.publication(id).catch(() => ({ data: null })),
    ]);
    incident.value = detail;
    updates.value = timeline.data ?? [];
    publication.value = pub.data;
    error.value = "";
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Incident unavailable";
  } finally {
    if (!background) loading.value = false;
  }
}
function openUpdateEditor(update: IncidentUpdate) {
  selectedUpdate.value = update;
  editorMode.value = "synced";
  editorMessage.value = updateMessage(update);
  editorOpen.value = true;
}
function openCustomEditor() {
  selectedUpdate.value = null;
  editorMode.value = "custom";
  customCommandKey.value = crypto.randomUUID();
  editorMessage.value = "### New Update\n\n";
  editorOpen.value = true;
}
async function confirmPublish() {
  if (
    !incident.value ||
    publishing.value !== null ||
    !hasPublishedThread.value ||
    !editorMessage.value.trim()
  ) return;
  const update = selectedUpdate.value;
  publishing.value = update?.id ?? -1;
  actionError.value = "";
  try {
    if (editorMode.value === "custom") {
      await incidentsApi.publishCustomUpdate(incident.value.id, {
        command_key: customCommandKey.value,
        message: editorMessage.value.trim(),
      });
    } else if (update) {
      await incidentsApi.publishUpdate(incident.value.id, {
        incident_update_id: update.id,
        message: editorMessage.value.trim(),
      });
    }
    editorOpen.value = false;
    await load(true);
  } catch (cause) {
    actionError.value =
      cause instanceof Error
        ? cause.message
        : "Unable to publish incident update";
  } finally {
    publishing.value = null;
  }
}
function updateMessage(update: IncidentUpdate) {
  return `### New Update\n\n**Status:** ${update.status}\n\n${update.message}\n\n**Updated:** ${new Date(update.published_at).toLocaleString()}${incident.value?.source_url ? `\n\n**Source:** ${incident.value.source_url}` : ""}`;
}
onMounted(() => {
  void load();
  refreshTimer = window.setInterval(() => void load(true), 10_000);
});
onBeforeUnmount(() => {
  if (refreshTimer) clearInterval(refreshTimer);
});
</script>

<template>
  <section>
    <PrimeButton
      label="Back to incidents"
      icon="pi pi-arrow-left"
      severity="secondary"
      text
      @click="router.push('/broadcasts/incident')"
    />
    <Loading v-if="loading" />
    <ErrorState
      v-else-if="error"
      :message="error"
      @retry="load()"
    />
    <template v-else-if="incident">
      <div class="incident-detail-heading">
        <div class="page-heading">
          <p class="eyebrow">
            Broadcasts / Incidents
          </p>
          <h1>{{ incident.title }}</h1>
          <p class="muted">
            {{ incident.external_id }}
          </p>
        </div>
        <div class="incident-detail-heading-actions">
          <PrimeButton
            v-if="!publication"
            label="Broadcast this incident"
            icon="pi pi-send"
            @click="
              router.push({
                path: '/broadcasts/incident/new',
                query: { incident: incident.id },
              })
            "
          />
          <Tag
            v-if="publication"
            :value="publicationStatusLabel"
            :severity="publicationStatusSeverity"
          />
          <Tag
            :value="incident.status"
            :severity="severity(incident.status)"
          />
        </div>
      </div>
      <Message
        v-if="actionError"
        severity="error"
      >
        {{ actionError }}
      </Message>
      <div class="incident-detail-layout">
        <Card class="incident-broadcast-card">
          <template #title>
            <div class="broadcast-history-heading">
              <div>
                <h2>Incident overview</h2>
                <p>Synced from the configured external status source.</p>
              </div>
            </div>
          </template>
          <template #content>
            <dl class="survey-settings-definition">
              <div><dt>Status</dt><dd>{{ incident.status }}</dd></div>
              <div><dt>Severity</dt><dd>{{ incident.severity }}</dd></div>
              <div>
                <dt>Started</dt>
                <dd>{{ incident.started_at ? new Date(incident.started_at).toLocaleString() : "—" }}</dd>
              </div>
              <div>
                <dt>Resolved</dt>
                <dd>{{ incident.resolved_at ? new Date(incident.resolved_at).toLocaleString() : "—" }}</dd>
              </div>
              <div>
                <dt>Thread ID</dt>
                <dd>
                  <template v-if="publishedTargets.length">
                    <code
                      v-for="target in publishedTargets"
                      :key="target.team_id"
                      class="incident-thread-value"
                    >
                      {{ target.root_post_id }}
                    </code>
                  </template>
                  <span v-else>—</span>
                </dd>
              </div>
              <div>
                <dt>Thread link</dt>
                <dd>
                  <template v-if="publishedTargets.length">
                    <a
                      v-for="target in publishedTargets"
                      :key="`${target.team_id}-link`"
                      class="incident-thread-value"
                      :href="target.thread_url"
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {{ target.team_name || `Team ${target.team_id}` }}
                    </a>
                  </template>
                  <span v-else>—</span>
                </dd>
              </div>
            </dl>
            <a
              v-if="incident.source_url"
              :href="incident.source_url"
              target="_blank"
              rel="noopener noreferrer"
            >Open source incident</a>
            <p
              v-if="publication"
              class="muted"
            >
              Publication status: {{ publicationStatusLabel }} · {{ publication.target_count }} Mattermost thread{{ publication.target_count === 1 ? "" : "s" }}.
            </p>
          </template>
        </Card>
        <Card class="incident-broadcast-preview-card">
          <template #title>
            <div class="broadcast-history-heading">
              <h2>Update timeline</h2>
              <PrimeButton
                label="Publish custom update"
                icon="pi pi-pencil"
                size="small"
                outlined
                :disabled="!hasPublishedThread"
                @click="openCustomEditor"
              />
            </div>
          </template>
          <template #content>
            <div class="incident-timeline">
              <article
                v-for="update in updates"
                :key="update.id"
              >
                <header>
                  <Tag
                    :value="update.status"
                    :severity="severity(update.status)"
                  />
                  <time>{{ new Date(update.published_at).toLocaleString() }}</time>
                </header>
                <div class="incident-update-body">
                  <p>{{ update.message }}</p>
                  <PrimeButton
                    v-if="update.id !== initialUpdateID && !updateState(update.id)?.status"
                    v-tooltip.top="
                      hasPublishedThread
                        ? 'Publish this update to the incident threads'
                        : 'Available after at least one incident thread is created'
                    "
                    label="Publish to thread"
                    icon="pi pi-send"
                    size="small"
                    outlined
                    :loading="publishing === update.id"
                    :disabled="!hasPublishedThread"
                    @click="openUpdateEditor(update)"
                  />
                </div>
                <footer>
                  <Tag
                    v-if="updateState(update.id)?.status === 'published'"
                    value="Published"
                    severity="success"
                  />
                  <Tag
                    v-else-if="updateState(update.id)?.status === 'failed'"
                    value="Failed"
                    severity="danger"
                  />
                </footer>
              </article>
            </div>
          </template>
        </Card>
      </div>
    </template>
    <Dialog
      v-model:visible="editorOpen"
      modal
      :header="editorMode === 'custom' ? 'Publish custom update' : 'Preview update'"
      :style="{ width: 'min(760px, 94vw)' }"
    >
      <label class="field">
        <span>Message</span>
        <Textarea
          v-model="editorMessage"
          rows="14"
          fluid
          autofocus
        />
      </label>
      <template #footer>
        <PrimeButton
          label="Cancel"
          severity="secondary"
          text
          :disabled="publishing !== null"
          @click="editorOpen = false"
        />
        <PrimeButton
          label="Publish to thread"
          icon="pi pi-send"
          :loading="publishing !== null"
          :disabled="!editorMessage.trim() || !hasPublishedThread"
          @click="confirmPublish"
        />
      </template>
    </Dialog>
  </section>
</template>
