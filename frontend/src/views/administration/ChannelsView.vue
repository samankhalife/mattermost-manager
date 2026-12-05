<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import Select from "primevue/select";
import Dialog from "primevue/dialog";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import { apiFetch } from "../../api/client";
import {
  ChannelActionCoordinator,
  buildChannelPayload,
  channelActions,
  channelInternalNote,
  channelSyncError,
  channelStatus,
  emptyChannelForm,
  channelStatusLabel,
  channelVisibilityLabel,
  confirmedRemoteCreation,
  type ChannelMutationResult,
  type ChannelVisibility,
  type ChannelSyncStatus,
} from "../../channels/management";
import { useOperationToast } from "../../composables/useOperationToast";
import Button from "../../components/Button.vue";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";

type Channel = {
  id: number;
  name: string;
  display_name: string;
  mattermost_team_id: number;
  team_display_name: string;
  internal_note?: string;
  purpose?: string;
  header?: string;
  visibility: ChannelVisibility;
  is_active: boolean;
  mattermost_channel_id?: string;
  sync_status?: ChannelSyncStatus;
  last_sync_error?: string;
  sync_error?: string;
  last_seen_at?: string;
};
type TeamOption = { id: number; display_name: string; name: string };
type Meta = {
  page: number;
  per_page: number;
  count: number;
  total: number;
  total_pages: number;
  from: number;
  to: number;
  has_more: boolean;
};
const toast = useOperationToast();
const actionCoordinator = new ChannelActionCoordinator();
const items = ref<Channel[]>([]),
  teams = ref<TeamOption[]>([]),
  loading = ref(true),
  error = ref(""),
  notice = ref(""),
  search = ref(""),
  syncStatus = ref(""),
  visibility = ref<ChannelVisibility | "">(""),
  editing = ref<number | null>(null),
  open = ref(false),
  saving = ref(false),
  syncing = ref(false),
  actionKey = ref(""),
  deleteTarget = ref<Channel | null>(null),
  deleting = ref(false),
  page = ref(1),
  perPage = ref(25),
  meta = ref<Meta>({
    page: 1,
    per_page: 25,
    count: 0,
    total: 0,
    total_pages: 0,
    from: 0,
    to: 0,
    has_more: false,
  });
const form = reactive(emptyChannelForm());
let timer: ReturnType<typeof setTimeout> | undefined,
  sequence = 0;
async function load() {
  const current = ++sequence;
  loading.value = true;
  error.value = "";
  try {
    const p = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value.trim()) p.set("search", search.value.trim());
    if (visibility.value) p.set("visibility", visibility.value);
    if (syncStatus.value) p.set("sync_status", syncStatus.value);
    const [channels, teamData] = await Promise.all([
      apiFetch<{ data: Channel[]; meta: Meta }>(`/api/v1/channels?${p}`),
      apiFetch<{ data: TeamOption[] }>("/api/v1/teams?page=1&per_page=200"),
    ]);
    if (current !== sequence) return;
    items.value = channels.data ?? [];
    meta.value = channels.meta;
    teams.value = teamData.data ?? [];
  } catch (cause) {
    if (current === sequence)
      error.value =
        cause instanceof Error ? cause.message : "Channels unavailable.";
  } finally {
    if (current === sequence) loading.value = false;
  }
}
async function syncFromMattermost() {
  syncing.value = true;
  try {
    const response = await apiFetch<{ data: { synced_at: string } }>(
      "/api/v1/mattermost/reconcile",
      { method: "POST" },
    );
    toast.success(
      `Mattermost catalog synchronized. Last sync: ${new Date(response.data.synced_at).toLocaleString()}`,
    );
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error
        ? cause.message
        : "Unable to synchronize with Mattermost.",
    );
  } finally {
    syncing.value = false;
  }
}
function reset() {
  editing.value = null;
  Object.assign(form, emptyChannelForm());
}
function close(force = false) {
  if (force || !saving.value) {
    open.value = false;
    reset();
  }
}
function create() {
  reset();
  open.value = true;
}
function edit(item: Channel) {
  editing.value = item.id;
  Object.assign(form, {
    team_id: item.mattermost_team_id,
    name: item.name,
    display_name: item.display_name,
    internal_note: channelInternalNote(item),
    header: item.header ?? "",
    visibility: item.visibility,
  });
  open.value = true;
}
async function save() {
  saving.value = true;
  error.value = "";
  try {
    const mode = editing.value !== null;
    const response = await apiFetch<{ data?: ChannelMutationResult }>(
      mode ? `/api/v1/channels/${editing.value}` : "/api/v1/channels",
      {
        method: mode ? "PATCH" : "POST",
        body: JSON.stringify(buildChannelPayload(form)),
      },
    );
    if (mode) toast.success("Channel updated.");
    else if (confirmedRemoteCreation(response.data)) toast.success("Channel created in Mattermost.");
    else
      toast.warn(
        channelSyncError(response.data ?? {}) ||
          response.data?.message ||
          "Channel creation was not confirmed in Mattermost. Review its status and retry creation.",
      );
    close(true);
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to save channel.",
    );
  } finally {
    saving.value = false;
  }
}
async function action(id: number, name: string) {
  const key = `${id}:${name}`;
  const result = await actionCoordinator.run(id, name, async () => {
    actionKey.value = key;
    try {
      const path = name === "retry-create" ? "retry-create" : name;
      await apiFetch(`/api/v1/channels/${id}/${path}`, { method: "POST" });
      toast.success(
        name === "sync"
          ? "Channel synchronized."
          : name === "retry-create"
            ? "Channel creation retried."
            : name === "archive"
              ? "Channel archived."
              : "Channel restored.",
      );
      await load();
    } catch (cause) {
      toast.error(cause instanceof Error ? cause.message : "Operation failed.");
    } finally {
      if (actionKey.value === key) actionKey.value = "";
    }
  });
  return result;
}
async function confirmDeleteFailed() {
  if (!deleteTarget.value || deleting.value) return;
  deleting.value = true;
  try {
    await apiFetch(`/api/v1/channels/${deleteTarget.value.id}/failed-creation`, {
      method: "DELETE",
    });
    toast.success("Failed channel record deleted.", "Channel deleted");
    deleteTarget.value = null;
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to delete failed channel.",
      "Delete failed",
    );
  } finally {
    deleting.value = false;
  }
}
function resetLoad() {
  page.value = 1;
  void load();
}
function changePage(value: number) {
  page.value = value;
  void load();
}
function changePerPage(value: number) {
  perPage.value = value;
  resetLoad();
}

watch([visibility, syncStatus], resetLoad);
watch(search, () => {
  if (timer) clearTimeout(timer);
  timer = setTimeout(resetLoad, 300);
});
onMounted(() => {
  void load();
});
onBeforeUnmount(() => {
  if (timer) clearTimeout(timer);
});
</script>

<template>
  <section>
    <div class="entity-page-header">
      <div class="page-heading">
        <p class="eyebrow">Management</p>
        <h1>Channels</h1>
      </div>
      <div class="entity-page-actions">
        <PrimeButton
          label="Sync from Mattermost"
          icon="pi pi-sync"
          severity="secondary"
          outlined
          :loading="syncing"
          @click="syncFromMattermost"
        />
        <PrimeButton
          label="Create channel"
          severity="success"
          @click="create"
        />
      </div>
    </div>
    <Card class="customers-card">
      <div
        class="customers-toolbar channels-toolbar agents-toolbar channels-list-toolbar"
      >
        <div class="agents-search-field">
          <span class="pi pi-search" aria-hidden="true" />
          <InputText
            v-model="search"
            class="customers-search-input"
            placeholder="Search channels"
            aria-label="Search channels"
          />
        </div>
        <Select
          v-model="visibility"
          class="agents-filter"
          :options="[
            { label: 'Public', value: 'public' },
            { label: 'Private', value: 'private' },
          ]"
          option-label="label"
          option-value="value"
          placeholder="Visibility"
          show-clear
          aria-label="Channel visibility filter"
        /><Select
          v-model="syncStatus"
          class="agents-filter"
          :options="[
            { label: 'Active', value: 'active' },
            { label: 'Archived', value: 'archived' },
            { label: 'Stale', value: 'stale' },
            { label: 'Creation failed', value: 'create_failed' },
            { label: 'Sync failed', value: 'sync_failed' },
          ]"
          option-label="label"
          option-value="value"
          placeholder="Status"
          show-clear
          aria-label="Channel status filter"
        /><Button variant="secondary" @click="load">Refresh</Button>
      </div>
      <p v-if="notice" class="form-notice">{{ notice }}</p>
      <Loading v-if="loading && !items.length" />
      <ErrorState
        v-else-if="error && !items.length"
        :message="error"
        @retry="load"
      /><template v-else>
        <p v-if="error" class="form-error customers-inline-error">
          {{ error }}
        </p>
        <DataTable
          :value="items"
          data-key="id"
          class="customers-table"
          striped-rows
          :loading="loading"
          empty-message="No channels found."
        >
          <Column header="Channel"
            ><template #body="{ data }"
              ><strong>{{ data.display_name }}</strong
              ><small class="muted">#{{ data.name }}</small></template
            >
          </Column>
          <Column field="team_display_name" header="Team" />
          <Column header="Visibility"
            ><template #body="{ data }">{{
              channelVisibilityLabel(data.visibility)
            }}</template>
          </Column>
          <Column header="Internal note"
            ><template #body="{ data }">{{
              channelInternalNote(data) || "—"
            }}</template></Column
          >
          <Column header="Status"
            ><template #body="{ data }">
              <Tag
                :value="
                  channelStatusLabel(data)
                "
                :severity="
                  channelStatus(data) === 'active'
                    ? 'success'
                    : ['stale', 'missing', 'create_failed', 'sync_failed'].includes(channelStatus(data))
                      ? 'warn'
                      : 'secondary'
                "
              />
            </template>
          </Column>
          <Column header="Actions"
            ><template #body="{ data }">
              <div class="row-actions">
                <button
                  v-if="channelActions(data).includes('edit')"
                  :disabled="Boolean(actionKey)"
                  @click="edit(data)"
                >Edit channel</button>
                <button
                  v-if="channelActions(data).includes('sync')"
                  :disabled="Boolean(actionKey)"
                  @click="action(data.id, 'sync')"
                >{{ actionKey === `${data.id}:sync` ? "Syncing…" : "Sync" }}</button>
                <button
                  v-if="channelActions(data).includes('retry-create')"
                  :disabled="Boolean(actionKey)"
                  @click="action(data.id, 'retry-create')"
                >{{ actionKey === `${data.id}:retry-create` ? "Retrying…" : "Retry creation" }}</button>
                <button
                  v-if="channelActions(data).includes('delete-failed')"
                  class="danger"
                  :disabled="Boolean(actionKey)"
                  @click="deleteTarget = data"
                >Delete</button>
                <button
                  v-if="channelActions(data).includes('archive')"
                  :disabled="Boolean(actionKey)"
                  @click="action(data.id, 'archive')"
                >Archive</button>
                <button
                  v-if="channelActions(data).includes('restore')"
                  :disabled="Boolean(actionKey)"
                  @click="action(data.id, 'restore')"
                >Restore</button>
              </div>
              <small v-if="channelSyncError(data)" class="form-error">{{ channelSyncError(data) }}</small>
            </template>
          </Column>
        </DataTable>
        <EntityListFooter
          :page="page"
          :per-page="perPage"
          :total="meta.total"
          :total-pages="meta.total_pages"
          :from="meta.from"
          :to="meta.to"
          :loading="loading"
          @page="changePage"
          @per-page="changePerPage"
        />
      </template>
    </Card>
    <Dialog
      :visible="Boolean(deleteTarget)"
      modal
      header="Delete failed channel"
      :style="{ width: 'min(520px,calc(100vw - 32px))' }"
      :closable="!deleting"
      @update:visible="(value) => { if (!value && !deleting) deleteTarget = null }"
    >
      <p>
        Delete the local record for
        <strong>{{ deleteTarget?.display_name }}</strong>?
      </p>
      <p class="muted">
        This action is only available because the channel was never created in Mattermost.
      </p>
      <template #footer>
        <PrimeButton
          label="Cancel"
          severity="secondary"
          outlined
          :disabled="deleting"
          @click="deleteTarget = null"
        />
        <PrimeButton
          label="Delete channel"
          icon="pi pi-trash"
          severity="danger"
          :loading="deleting"
          @click="confirmDeleteFailed"
        />
      </template>
    </Dialog>
    <Dialog
      v-model:visible="open"
      modal
      :header="editing ? 'Edit channel' : 'Create channel'"
      :style="{ width: 'min(700px,calc(100vw - 32px))' }"
      :closable="!saving"
      @hide="reset"
    >
      <form class="role-form" @submit.prevent="save">
        <label class="field"
          ><span>Team</span
          ><Select
            v-model="form.team_id"
            :options="teams"
            option-label="display_name"
            option-value="id"
            filter
            placeholder="Select team"
            required
            fluid
            :disabled="editing !== null" /></label
        ><label class="field"
          ><span>Channel name</span>
          <InputText
            v-model="form.name"
            :disabled="editing !== null"
            required
            fluid
          /> </label
        ><label class="field"
          ><span>Display name</span>
          <InputText v-model="form.display_name" required fluid /> </label
        ><label class="field"
          ><span>Channel visibility</span
          ><Select
            v-model="form.visibility"
            :options="[
              { label: 'Public', value: 'public' },
              { label: 'Private', value: 'private' },
            ]"
            option-label="label"
            option-value="value"
            fluid
            :disabled="editing !== null" /></label
        ><small v-if="editing" class="muted"
          >Channel name and visibility cannot be changed after creation.</small
        ><label class="field"
          ><span>Internal note</span
          ><Textarea v-model="form.internal_note" rows="3" fluid />
          <small class="muted">Only visible in Mattermost Manager. Not sent to Mattermost.</small></label
        ><label class="field"
          ><span>Channel header</span><Textarea v-model="form.header" rows="3" fluid
        /></label>
        <p v-if="error" class="form-error">{{ error }}</p>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="saving"
            @click="close()"
          />
          <PrimeButton type="submit" label="Save channel" :loading="saving" />
        </div>
      </form>
    </Dialog>
  </section>
</template>
