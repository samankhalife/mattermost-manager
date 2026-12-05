<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import ColorPicker from "primevue/colorpicker";
import MultiSelect from "primevue/multiselect";
import Dialog from "primevue/dialog";
import PrimeButton from "primevue/button";
import { apiFetch } from "../../api/client";
import { useOperationToast } from "../../composables/useOperationToast";
import Card from "../../components/Card.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
import { defaultRoleColor, roleColorPresets } from "../../roles/colors";

type Permission = {
  id: number;
  name: string;
  slug: string;
  description?: string;
};
type Role = {
  id: number;
  name: string;
  description?: string;
  color?: string;
  count: number;
  permissions_count: number;
  permission_ids: number[];
};
const toast = useOperationToast();
const items = ref<Role[]>([]),
  permissions = ref<Permission[]>([]),
  loading = ref(true),
  error = ref(""),
  notice = ref(""),
  search = ref(""),
  editing = ref<number | null>(null),
  open = ref(false),
  saving = ref(false);
const form = reactive({
  name: "",
  description: "",
  color: defaultRoleColor,
  permission_ids: [] as number[],
});
const filtered = computed(() =>
  items.value.filter(
    (item) =>
      !search.value ||
      `${item.name} ${item.description ?? ""}`
        .toLowerCase()
        .includes(search.value.toLowerCase()),
  ),
);
const dialogTitle = computed(() =>
  editing.value ? "Edit role" : "Create role",
);
const colorHex = computed({
  get: () => form.color.replace(/^#/, ""),
  set: (value) => {
    form.color = `#${String(value).replace(/^#/, "")}`;
  },
});
async function load() {
  loading.value = true;
  try {
    const [roles, perms] = await Promise.all([
      apiFetch<{ data: Role[] }>("/api/v1/roles"),
      apiFetch<{ data: Permission[] }>("/api/v1/permissions-managed"),
    ]);
    items.value = roles.data ?? [];
    permissions.value = perms.data ?? [];
    error.value = "";
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "Roles unavailable.";
  } finally {
    loading.value = false;
  }
}
function reset() {
  editing.value = null;
  Object.assign(form, {
    name: "",
    description: "",
    color: defaultRoleColor,
    permission_ids: [],
  });
}
function close() {
  if (!saving.value) {
    open.value = false;
    reset();
  }
}
function create() {
  reset();
  open.value = true;
}
function edit(item: Role) {
  editing.value = item.id;
  Object.assign(form, {
    name: item.name,
    description: item.description ?? "",
    color: item.color ?? defaultRoleColor,
    permission_ids: [...(item.permission_ids ?? [])],
  });
  open.value = true;
}
async function save() {
  saving.value = true;
  error.value = "";
  try {
    const isEdit = editing.value !== null;
    await apiFetch(
      isEdit ? `/api/v1/roles/${editing.value}` : "/api/v1/roles",
      { method: isEdit ? "PATCH" : "POST", body: JSON.stringify(form) },
    );
    toast.success(isEdit ? "Role updated." : "Role created.");
    open.value = false;
    reset();
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to save role.",
    );
  } finally {
    saving.value = false;
  }
}
async function remove(item: Role) {
  if (!confirm("Delete this role?")) return;
  try {
    await apiFetch(`/api/v1/roles/${item.id}`, { method: "DELETE" });
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to delete role.",
    );
  }
}
onMounted(load);
</script>

<template>
  <section>
    <div class="entity-page-header">
      <div class="page-heading">
        <p class="eyebrow">Management</p>
        <h1>Roles</h1>
      </div>
      <PrimeButton label="Create role" severity="success" @click="create" />
    </div>
    <Card class="customers-card">
      <div class="customers-toolbar">
        <span class="customers-search pi pi-search" />
        <InputText
          v-model="search"
          class="customers-search-input"
          placeholder="Search roles"
        />
      </div>
      <p v-if="notice" class="form-notice roles-notice">{{ notice }}</p>
      <Loading v-if="loading && !items.length" />
      <ErrorState
        v-else-if="error && !items.length"
        :message="error"
        @retry="load"
      />
      <template v-else>
        <p v-if="error && !open" class="form-error customers-inline-error">
          {{ error }}
        </p>
        <DataTable
          :value="filtered"
          data-key="id"
          class="customers-table roles-table"
          striped-rows
          :loading="loading"
          empty-message="No roles found."
        >
          <Column header="Color"
            ><template #body="{ data }"
              ><span
                class="tag-color"
                :style="{ backgroundColor: data.color || '#64748b' }"
            /></template>
          </Column>
          <Column field="name" header="Name" />
          <Column header="Description"
            ><template #body="{ data }">{{
              data.description || "—"
            }}</template></Column
          >
          <Column field="count" header="Count" />
          <Column field="permissions_count" header="Permissions" />
          <Column header="Actions"
            ><template #body="{ data }">
              <div class="row-actions">
                <PrimeButton
                  label="Edit role"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="edit(data)"
                />
                <PrimeButton
                  label="Delete"
                  severity="danger"
                  outlined
                  size="small"
                  @click="remove(data)"
                />
              </div>
            </template>
          </Column>
        </DataTable>
      </template>
    </Card>

    <Dialog
      v-model:visible="open"
      modal
      :header="dialogTitle"
      class="role-dialog"
      :style="{ width: 'min(760px, calc(100vw - 32px))' }"
      :closable="!saving"
      @hide="reset"
    >
      <form class="role-form" @submit.prevent="save">
        <label class="field"
          ><span>Name</span>
          <InputText v-model="form.name" autofocus required fluid />
        </label>
        <label class="field"
          ><span>Description</span
          ><Textarea v-model="form.description" rows="4" fluid
        /></label>
        <label class="field"
          ><span>Color</span>
          <div class="role-color-presets">
            <button
              v-for="preset in roleColorPresets"
              :key="preset.value"
              type="button"
              :class="{ active: form.color.toUpperCase() === preset.value }"
              :aria-label="`Use ${preset.label} color ${preset.value}`"
              :title="`${preset.label} · ${preset.value}`"
              @click="form.color = preset.value"
            >
              <span :style="{ backgroundColor: preset.value }" />
            </button>
          </div>
          <div class="role-color-field">
            <ColorPicker v-model="colorHex" format="hex" />
            <InputText
              v-model="form.color"
              class="ltr"
              pattern="#[0-9A-Fa-f]{6}"
              required
              fluid
            />
          </div>
        </label>
        <label class="field"
          ><span>Permissions</span>
          <MultiSelect
            v-model="form.permission_ids"
            :options="permissions"
            option-label="name"
            option-value="id"
            display="chip"
            filter
            show-toggle-all
            fluid
            placeholder="Select permissions"
            class="role-permission-select"
          >
            <template #option="{ option }">
              <div class="role-permission-option">
                <strong>{{ option.name }}</strong>
                <code>{{ option.slug }}</code>
                <small v-if="option.description">{{
                  option.description
                }}</small>
              </div>
            </template>
          </MultiSelect>
        </label>
        <p v-if="error" class="form-error">{{ error }}</p>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="saving"
            @click="close"
          />
          <PrimeButton type="submit" label="Save role" :loading="saving" />
        </div>
      </form>
    </Dialog>
  </section>
</template>
