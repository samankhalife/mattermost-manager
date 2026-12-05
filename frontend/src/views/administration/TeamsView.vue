<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import Select from "primevue/select";
import MultiSelect from "primevue/multiselect";
import ToggleSwitch from "primevue/toggleswitch";
import Dialog from "primevue/dialog";
import Menu from "primevue/menu";
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import type { MenuItem } from "primevue/menuitem";
import { apiFetch } from "../../api/client";
import {
  buildChannelPayload,
  channelSyncError,
  confirmedRemoteCreation,
  type ChannelMutationResult,
  type ChannelVisibility,
} from "../../channels/management";
import { useOperationToast } from "../../composables/useOperationToast";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
type Role = { id: number; name: string };
type Agent = { id: number; name: string; email: string; username?: string };
type ProductOption = { id: number; name: string; is_active?: boolean };
type Team = {
  id: number;
  name: string;
  display_name: string;
  description?: string;
  type: string;
  is_active: boolean;
  mattermost_team_id: string;
  tags?: Role[];
  panel_email?: string;
  account_id?: string;
  default_locale: "fa" | "en";
  product_ids?: number[];
  products?: ProductOption[];
  channels_count: number;
  members_count: number;
  sync_status?: "active" | "archived" | "stale" | "missing" | "inaccessible";
  last_seen_at?: string;
  created_at: string;
};
type ChannelForm = {
  team_id: number;
  name: string;
  display_name: string;
  internal_note: string;
  header: string;
  visibility: ChannelVisibility;
};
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
type MattermostSyncResult = {
  synced_at: string;
  teams: {
    created: number;
    updated: number;
    archived?: number;
    stale?: number;
  };
  channels: {
    created: number;
    updated: number;
    archived?: number;
    stale?: number;
  };
  ingestion: { stale?: number; disabled?: number };
};
const toast = useOperationToast();
const items = ref<Team[]>([]),
  roles = ref<Role[]>([]),
  agents = ref<Agent[]>([]),
  products = ref<ProductOption[]>([]),
  loading = ref(true),
  syncing = ref(false),
  error = ref(""),
  notice = ref(""),
  search = ref(""),
  editing = ref<number | null>(null),
  teamOpen = ref(false),
  addOpen = ref(false),
  removeOpen = ref(false),
  channelOpen = ref(false),
  saving = ref(false),
  adding = ref(false),
  removing = ref(false),
  channelSaving = ref(false),
  selectedTeam = ref<Team | null>(null),
  actionMenu = ref<InstanceType<typeof Menu> | null>(null),
  actionMenuItems = ref<MenuItem[]>([]),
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
const form = reactive({
  name: "",
  display_name: "",
  description: "",
  type: "O",
  is_active: true,
  panel_email: "",
  account_id: "",
  default_locale: "fa" as "fa" | "en",
  product_ids: [] as number[],
});
const addForm = reactive({
  role_ids: [] as number[],
  agent_ids: [] as number[],
});
const removeForm = reactive({ agent_ids: [] as number[] });
const channelForm = reactive<ChannelForm>({
  team_id: 0,
  name: "",
  display_name: "",
  internal_note: "",
  header: "",
  visibility: "public",
});
let timer: ReturnType<typeof setTimeout> | undefined,
  sequence = 0;
async function load() {
  const current = ++sequence;
  loading.value = true;
  try {
    const p = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value.trim()) p.set("search", search.value.trim());
    const [teams, roleData, agentData, productData] = await Promise.all([
      apiFetch<{ data: Team[]; meta: Meta }>(`/api/v1/teams?${p}`),
      apiFetch<{ data: Role[] }>("/api/v1/roles"),
      apiFetch<{ data: Agent[] }>("/api/v1/agents-managed?page=1&per_page=200"),
      apiFetch<{ data: ProductOption[] }>(
        "/api/v1/products-managed?page=1&per_page=200",
      ),
    ]);
    if (current !== sequence) return;
    items.value = teams.data ?? [];
    meta.value = teams.meta;
    roles.value = roleData.data ?? [];
    agents.value = agentData.data ?? [];
    products.value = (productData.data ?? []).filter(
      (product) => product.is_active !== false,
    );
    error.value = "";
  } catch (e) {
    if (current === sequence)
      error.value = e instanceof Error ? e.message : "Teams unavailable";
  } finally {
    if (current === sequence) loading.value = false;
  }
}
function reset() {
  editing.value = null;
  Object.assign(form, {
    name: "",
    display_name: "",
    description: "",
    type: "O",
    is_active: true,
    panel_email: "",
    account_id: "",
    default_locale: "fa" as "fa" | "en",
    product_ids: [] as number[],
  });
}
function create() {
  reset();
  teamOpen.value = true;
}
function edit(t: Team) {
  editing.value = t.id;
  Object.assign(form, {
    name: t.name,
    display_name: t.display_name,
    description: t.description ?? "",
    type: t.type,
    is_active: t.is_active,
    panel_email: t.panel_email ?? "",
    account_id: t.account_id ?? "",
    default_locale: t.default_locale || "fa",
    product_ids:
      t.product_ids ?? t.products?.map((product) => product.id) ?? [],
  });
  teamOpen.value = true;
}
async function save() {
  saving.value = true;
  try {
    const mode = editing.value !== null;
    await apiFetch(mode ? `/api/v1/teams/${editing.value}` : "/api/v1/teams", {
      method: mode ? "PATCH" : "POST",
      body: JSON.stringify(form),
    });
    teamOpen.value = false;
    toast.success(mode ? "Team updated." : "Team created.");
    reset();
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to save team");
  } finally {
    saving.value = false;
  }
}
function openAdd(t: Team) {
  selectedTeam.value = t;
  Object.assign(addForm, { role_ids: [], agent_ids: [] });
  addOpen.value = true;
}
async function addAgents() {
  if (!selectedTeam.value) return;
  adding.value = true;
  try {
    const r = await apiFetch<{
      data: { added: number; failed: number; skipped: number };
    }>(`/api/v1/teams/${selectedTeam.value.id}/add-agents`, {
      method: "POST",
      body: JSON.stringify(addForm),
    });
    const detail = `Added ${r.data.added} agents${r.data.failed ? `, ${r.data.failed} failed` : ""}${r.data.skipped ? `, ${r.data.skipped} skipped` : ""}.`;
    (r.data.failed || r.data.skipped ? toast.warn : toast.success)(detail);
    addOpen.value = false;
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to add agents");
  } finally {
    adding.value = false;
  }
}
function openRemove(t: Team) {
  selectedTeam.value = t;
  Object.assign(removeForm, { agent_ids: [] });
  removeOpen.value = true;
}
async function removeAgents() {
  if (!selectedTeam.value || !removeForm.agent_ids.length) return;
  removing.value = true;
  try {
    const r = await apiFetch<{
      data: { removed: number; failed: number; skipped: number };
    }>(`/api/v1/teams/${selectedTeam.value.id}/remove-agents`, {
      method: "POST",
      body: JSON.stringify(removeForm),
    });
    const detail = `Removed ${r.data.removed} agents${r.data.failed ? `, ${r.data.failed} failed` : ""}${r.data.skipped ? `, ${r.data.skipped} skipped` : ""}.`;
    (r.data.failed || r.data.skipped ? toast.warn : toast.success)(detail);
    removeOpen.value = false;
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to remove agents");
  } finally {
    removing.value = false;
  }
}
function openAddChannel(t: Team) {
  selectedTeam.value = t;
  Object.assign(channelForm, {
    team_id: t.id,
    name: "",
    display_name: "",
    internal_note: "",
    header: "",
    visibility: "public",
  });
  channelOpen.value = true;
}
function showActionMenu(event: MouseEvent, team: Team) {
  actionMenuItems.value = [
    {
      label: "Add agents",
      icon: "pi pi-user-plus",
      command: () => openAdd(team),
    },
    {
      label: "Remove agents",
      icon: "pi pi-user-minus",
      command: () => openRemove(team),
    },
    {
      label: "Add channel",
      icon: "pi pi-plus",
      command: () => openAddChannel(team),
    },
  ];
  actionMenu.value?.toggle(event);
}
function closeChannel() {
  if (!channelSaving.value) {
    channelOpen.value = false;
    Object.assign(channelForm, {
      team_id: 0,
      name: "",
      display_name: "",
      internal_note: "",
      header: "",
      visibility: "public",
    });
  }
}
async function addChannel() {
  if (!selectedTeam.value) return;
  channelSaving.value = true;
  try {
    const response = await apiFetch<{ data?: ChannelMutationResult }>(
      "/api/v1/channels",
      {
        method: "POST",
        body: JSON.stringify(buildChannelPayload(channelForm)),
      },
    );
    if (confirmedRemoteCreation(response.data))
      toast.success(`Channel created in Mattermost for ${selectedTeam.value.display_name}.`);
    else
      toast.warn(
        channelSyncError(response.data ?? {}) ||
          response.data?.message ||
          "Channel creation was not confirmed in Mattermost. Review it from Channels.",
      );
    channelOpen.value = false;
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Unable to create channel");
  } finally {
    channelSaving.value = false;
  }
}
function syncStatusSeverity(
  status?: string,
): "success" | "warn" | "danger" | "secondary" {
  if (status === "active") return "success";
  if (status === "stale" || status === "missing") return "warn";
  if (status === "inaccessible") return "danger";
  return "secondary";
}
function syncStatusLabel(t: Team) {
  return (t.sync_status ?? (t.is_active ? "active" : "archived")).replace(
    /_/g,
    " ",
  );
}
async function syncFromMattermost() {
  syncing.value = true;
  try {
    const r = await apiFetch<{ data: MattermostSyncResult }>(
      "/api/v1/mattermost/reconcile",
      { method: "POST" },
    );
    const stale =
      (r.data.teams.stale ?? r.data.teams.archived ?? 0) +
      (r.data.channels.stale ?? r.data.channels.archived ?? 0);
    toast.success(
      `Mattermost synchronized: ${r.data.teams.created} teams and ${r.data.channels.created} channels added${stale ? `; ${stale} records marked stale` : ""}. Last sync: ${new Date(r.data.synced_at).toLocaleString()}`,
    );
    await load();
  } catch (e) {
    toast.error(
      e instanceof Error ? e.message : "Unable to synchronize with Mattermost.",
    );
  } finally {
    syncing.value = false;
  }
}
async function invite(t: Team) {
  try {
    const r = await apiFetch<{ data: { invite_link: string } }>(
      `/api/v1/teams/${t.id}/invite-link`,
      { method: "POST" },
    );
    await navigator.clipboard?.writeText(r.data.invite_link);
    toast.info("Invite link copied to clipboard.");
  } catch (e) {
    toast.error(
      e instanceof Error ? e.message : "Unable to generate invite link",
    );
  }
}
async function statusAction(t: Team, name: string) {
  try {
    await apiFetch(`/api/v1/teams/${t.id}/${name}`, { method: "POST" });
    toast.success(name === "archive" ? "Team archived." : "Team restored.");
    await load();
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Operation failed");
  }
}
function changePage(v: number) {
  page.value = v;
  void load();
}
function changePerPage(v: number) {
  perPage.value = v;
  page.value = 1;
  void load();
}
watch(search, () => {
  if (timer) clearTimeout(timer);
  timer = setTimeout(() => {
    page.value = 1;
    void load();
  }, 300);
});
onMounted(load);
</script>
<template>
  <section>
    <div class="entity-page-header">
      <div class="page-heading">
        <p class="eyebrow">Management</p>
        <h1>Teams</h1>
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
        <PrimeButton label="Create team" severity="success" @click="create" />
      </div>
    </div>
    <Card class="customers-card">
      <div class="customers-toolbar">
        <span class="customers-search pi pi-search" />
        <InputText
          v-model="search"
          class="customers-search-input"
          placeholder="Search teams"
        />
      </div>
      <p v-if="notice" class="form-notice roles-notice">{{ notice }}</p>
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
          empty-message="No teams found."
        >
          <Column header="Team"
            ><template #body="{ data }"
              ><strong>{{ data.display_name }}</strong
              ><small class="muted">{{ data.name }}</small></template
            >
          </Column>
          <Column header="Team type"
            ><template #body="{ data }">{{
              data.type === "I" ? "Invite only" : "Open"
            }}</template></Column
          >
          <Column
            header="Status"
            header-class="teams-status-column"
            body-class="teams-status-column"
            ><template #body="{ data }">
              <div class="teams-status-content">
                <Tag
                  :value="syncStatusLabel(data)"
                  :severity="
                    syncStatusSeverity(
                      data.sync_status ??
                        (data.is_active ? 'active' : 'archived'),
                    )
                  "
                />
                <small v-if="data.last_seen_at" class="muted"
                  >Seen
                  {{ new Date(data.last_seen_at).toLocaleString() }}</small
                >
              </div>
            </template>
          </Column>
          <Column field="channels_count" header="Channels" />
          <Column field="members_count" header="Members" />
          <Column field="mattermost_team_id" header="Mattermost ID" />
          <Column header="Created at"
            ><template #body="{ data }">{{
              new Date(data.created_at).toLocaleString()
            }}</template></Column
          >
          <Column header="Actions"
            ><template #body="{ data }">
              <div class="row-actions">
                <PrimeButton
                  label="Edit"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="edit(data)"
                />
                <PrimeButton
                  label="Invite link"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="invite(data)"
                />
                <PrimeButton
                  v-if="data.is_active"
                  label="Archive"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="statusAction(data, 'archive')"
                />
                <PrimeButton
                  v-else
                  label="Restore"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="statusAction(data, 'restore')"
                />
                <PrimeButton
                  icon="pi pi-ellipsis-v"
                  severity="secondary"
                  outlined
                  rounded
                  size="small"
                  aria-label="More options"
                  aria-haspopup="menu"
                  v-tooltip.top="'More options'"
                  @click="showActionMenu($event, data)"
                />
              </div>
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
    <Menu ref="actionMenu" :model="actionMenuItems" popup append-to="body" />
    <Dialog
      v-model:visible="teamOpen"
      modal
      :header="editing ? 'Edit team' : 'Create team'"
      :style="{ width: 'min(680px,calc(100vw - 32px))' }"
    >
      <form class="role-form" @submit.prevent="save">
        <label class="field"
          ><span>Team name</span>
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
          ><span>Panel email address</span>
          <InputText v-model="form.panel_email" type="email" fluid /> </label
        ><label class="field"
          ><span>Account ID</span>
          <InputText v-model="form.account_id" fluid /> </label
        ><label class="field"
          ><span>Default language</span>
          <Select
            v-model="form.default_locale"
            :options="[
              { label: 'فارسی', value: 'fa' },
              { label: 'English', value: 'en' },
            ]"
            option-label="label"
            option-value="value"
            fluid
          />
          <small class="muted">Used for team-specific surveys and localized messages.</small> </label
        ><label class="field"
          ><span>Products</span>
          <MultiSelect
            v-model="form.product_ids"
            :options="products"
            option-label="name"
            option-value="id"
            display="chip"
            filter
            show-toggle-all
            fluid
            placeholder="Select products"
          /> </label
        ><label class="field"
          ><span>Description</span
          ><Textarea v-model="form.description" rows="4" fluid /></label
        ><label v-if="editing === null" class="field"
          ><span>Team type</span
          ><Select
            v-model="form.type"
            :options="[
              { label: 'Open', value: 'O' },
              { label: 'Invite only', value: 'I' },
            ]"
            option-label="label"
            option-value="value"
            fluid
          /><small v-if="editing" class="muted"
            >Mattermost team type cannot be changed after creation.</small
          ></label
        ><label class="switch-row">
          <ToggleSwitch v-model="form.is_active" /> Active
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            @click="teamOpen = false"
          />
          <PrimeButton type="submit" label="Save team" :loading="saving" />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="channelOpen"
      modal
      :header="`Add channel to ${selectedTeam?.display_name ?? 'team'}`"
      :style="{ width: 'min(700px,calc(100vw - 32px))' }"
      :closable="!channelSaving"
      @hide="closeChannel"
    >
      <form class="role-form" @submit.prevent="addChannel">
        <label class="field"
          ><span>Team</span>
          <InputText
            :model-value="selectedTeam?.display_name ?? ''"
            disabled
            fluid
          /> </label
        ><label class="field"
          ><span>Channel name</span>
          <InputText v-model="channelForm.name" required fluid /> </label
        ><label class="field"
          ><span>Display name</span>
          <InputText
            v-model="channelForm.display_name"
            required
            fluid
          /> </label
        ><label class="field"
          ><span>Channel visibility</span
          ><Select
            v-model="channelForm.visibility"
            :options="[
              { label: 'Public', value: 'public' },
              { label: 'Private', value: 'private' },
            ]"
            option-label="label"
            option-value="value"
            fluid /></label
        ><label class="field"
          ><span>Internal note</span>
          <Textarea v-model="channelForm.internal_note" rows="3" fluid />
          <small class="muted">Only visible in Mattermost Manager. Not sent to Mattermost.</small> </label
        ><label class="field"
          ><span>Channel header</span>
          <Textarea v-model="channelForm.header" rows="3" fluid />
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="channelSaving"
            @click="closeChannel"
          />
          <PrimeButton
            type="submit"
            label="Save channel"
            :loading="channelSaving"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="addOpen"
      modal
      :header="`Add agents to ${selectedTeam?.display_name ?? 'team'}`"
      :style="{ width: 'min(720px,calc(100vw - 32px))' }"
    >
      <form class="role-form" @submit.prevent="addAgents">
        <label class="field"
          ><span>Roles</span>
          <MultiSelect
            v-model="addForm.role_ids"
            :options="roles"
            option-label="name"
            option-value="id"
            display="chip"
            filter
            show-toggle-all
            fluid
            placeholder="Select roles"
          /> </label
        ><label class="field"
          ><span>Individual agents</span>
          <MultiSelect
            v-model="addForm.agent_ids"
            :options="agents"
            option-label="name"
            option-value="id"
            display="chip"
            filter
            fluid
            placeholder="Select agents"
            ><template #option="{ option }">
              <div class="role-permission-option">
                <strong>{{ option.username || option.name }}</strong
                ><small>{{ option.email }}</small>
              </div>
            </template>
          </MultiSelect>
        </label>
        <p class="muted">
          Agents from selected roles and individually selected agents will be
          combined without duplicates.
        </p>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            @click="addOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Add agents"
            :loading="adding"
            :disabled="!addForm.role_ids.length && !addForm.agent_ids.length"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="removeOpen"
      modal
      :header="`Remove agents from ${selectedTeam?.display_name ?? 'team'}`"
      :style="{ width: 'min(720px,calc(100vw - 32px))' }"
      :closable="!removing"
    >
      <form class="role-form" @submit.prevent="removeAgents">
        <label class="field"
          ><span>Agents to remove</span>
          <MultiSelect
            v-model="removeForm.agent_ids"
            :options="agents"
            option-label="name"
            option-value="id"
            display="chip"
            filter
            show-toggle-all
            fluid
            placeholder="Select one or more agents"
            :disabled="removing"
            ><template #option="{ option }">
              <div class="role-permission-option">
                <strong>{{ option.username || option.name }}</strong
                ><small>{{ option.email }}</small>
              </div>
            </template>
          </MultiSelect>
        </label>
        <p class="muted">
          Selected agents will be removed from this Mattermost team. This action
          can affect their access to the team's channels.
        </p>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="removing"
            @click="removeOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Remove selected agents"
            severity="danger"
            :loading="removing"
            :disabled="removing || !removeForm.agent_ids.length"
          />
        </div>
      </form>
    </Dialog>
  </section>
</template>
