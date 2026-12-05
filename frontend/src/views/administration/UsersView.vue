<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import InputText from "primevue/inputtext";
import Textarea from "primevue/textarea";
import Dialog from "primevue/dialog";
import PrimeButton from "primevue/button";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import Loading from "../../components/Loading.vue";
import ErrorState from "../../components/ErrorState.vue";
import { apiFetch } from "../../api/client";
import { useAuthStore } from "../../auth/store";
import { useOperationToast } from "../../composables/useOperationToast";

type User = { mattermost_user_id: string; username: string; email: string };
type DirectoryMeta = {
  page: number;
  per_page: number;
  count: number;
  total: number;
  total_pages: number;
  from: number;
  to: number;
  has_more: boolean;
};
type DirectoryResponse = { data: User[]; meta: DirectoryMeta };
type UserInput = {
  username: string;
  email: string;
  first_name: string;
  last_name: string;
  password: string;
};
type BulkResult = {
  selected: number;
  created: number;
  skipped: number;
  failed: number;
};
type ParsedRow = UserInput & { row: number; error: string };

const perPageOptions = [25, 50, 100];
const auth = useAuthStore();
const toast = useOperationToast();
const canManage = computed(() => auth.canManage("catalog.users.manage"));
const items = ref<User[]>([]);
const loading = ref(true);
const error = ref("");
const search = ref("");
const page = ref(1);
const perPage = ref(25);
const meta = ref<DirectoryMeta>({
  page: 1,
  per_page: 25,
  count: 0,
  total: 0,
  total_pages: 0,
  from: 0,
  to: 0,
  has_more: false,
});
const createOpen = ref(false);
const creating = ref(false);
const importOpen = ref(false);
const importing = ref(false);
const csvText = ref("");
const resetOpen = ref(false);
const resetting = ref(false);
const emailOpen = ref(false);
const updatingEmail = ref(false);
const selectedUser = ref<User | null>(null);
const createForm = reactive<UserInput & { confirm_password: string }>({
  username: "",
  email: "",
  first_name: "",
  last_name: "",
  password: "",
  confirm_password: "",
});
const passwordForm = reactive({ new_password: "", confirm_password: "" });
const emailForm = reactive({ email: "" });
let searchTimer: ReturnType<typeof setTimeout> | undefined;
let requestSequence = 0;

const parsedRows = computed<ParsedRow[]>(() => parseCSV(csvText.value));
const validRows = computed(() => parsedRows.value.filter((row) => !row.error));
const invalidRows = computed(() => parsedRows.value.filter((row) => row.error));

async function load() {
  const sequence = ++requestSequence;
  loading.value = true;
  try {
    const params = new URLSearchParams({
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value.trim()) params.set("search", search.value.trim());
    const response = await apiFetch<DirectoryResponse>(
      `/api/v1/users?${params}`,
    );
    if (sequence !== requestSequence) return;
    items.value = response.data ?? [];
    meta.value = response.meta ?? meta.value;
    error.value = "";
  } catch (cause) {
    if (sequence !== requestSequence) return;
    error.value =
      cause instanceof Error
        ? cause.message
        : "Mattermost user directory is unavailable.";
  } finally {
    if (sequence === requestSequence) loading.value = false;
  }
}

function clearCreate() {
  Object.assign(createForm, {
    username: "",
    email: "",
    first_name: "",
    last_name: "",
    password: "",
    confirm_password: "",
  });
}
function closeCreate(force = false) {
  if (force || !creating.value) {
    createOpen.value = false;
    clearCreate();
  }
}
function openCreate() {
  clearCreate();
  createOpen.value = true;
}
async function createUser() {
  if (createForm.password !== createForm.confirm_password) {
    toast.error("Passwords do not match.");
    return;
  }
  creating.value = true;
  try {
    const { confirm_password: _, ...payload } = createForm;
    await apiFetch("/api/v1/users", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    toast.success("Mattermost user created.");
    closeCreate(true);
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to create user.",
    );
  } finally {
    creating.value = false;
  }
}

function splitCSVLine(line: string) {
  const values: string[] = [];
  let value = "",
    quoted = false;
  for (let i = 0; i < line.length; i++) {
    const char = line[i];
    if (char === '"' && quoted && line[i + 1] === '"') {
      value += '"';
      i++;
    } else if (char === '"') quoted = !quoted;
    else if (char === "," && !quoted) {
      values.push(value.trim());
      value = "";
    } else value += char;
  }
  values.push(value.trim());
  return values;
}
function parseCSV(source: string): ParsedRow[] {
  const lines = source
    .replace(/^﻿/, "")
    .split(/\r?\n/)
    .filter((line) => line.trim());
  if (!lines.length) return [];
  const headers = splitCSVLine(lines[0]).map((value) => value.toLowerCase());
  const required = ["username", "email", "first_name", "last_name", "password"];
  if (required.some((header) => !headers.includes(header)))
    return [
      {
        row: 1,
        username: "",
        email: "",
        first_name: "",
        last_name: "",
        password: "",
        error: `Header must be: ${required.join(",")}`,
      },
    ];
  return lines.slice(1).map((line, index) => {
    const values = splitCSVLine(line);
    const field = (name: string) => values[headers.indexOf(name)]?.trim() ?? "";
    const item: ParsedRow = {
      row: index + 2,
      username: field("username"),
      email: field("email"),
      first_name: field("first_name"),
      last_name: field("last_name"),
      password: field("password"),
      error: "",
    };
    if (!item.username || !item.email || !item.password)
      item.error = "Username, email, and password are required.";
    else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(item.email))
      item.error = "Email is invalid.";
    else if (item.password.length < 8)
      item.error = "Password must contain at least 8 characters.";
    return item;
  });
}
function closeImport(force = false) {
  if (force || !importing.value) {
    importOpen.value = false;
    csvText.value = "";
  }
}
async function readCSV(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) csvText.value = await file.text();
  input.value = "";
}
function downloadTemplate() {
  const blob = new Blob(
    [
      "username,email,first_name,last_name,password\nalice,alice@example.com,Alice,Example,ChangeMe123!\n",
    ],
    { type: "text/csv;charset=utf-8" },
  );
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = "mattermost-users-template.csv";
  link.click();
  URL.revokeObjectURL(url);
}
async function importUsers() {
  if (
    !validRows.value.length ||
    invalidRows.value.length ||
    validRows.value.length > 100
  )
    return;
  importing.value = true;
  try {
    const users = validRows.value.map(({ row: _, error: __, ...user }) => user);
    const response = await apiFetch<{ data: BulkResult }>(
      "/api/v1/users/bulk",
      { method: "POST", body: JSON.stringify({ users }) },
    );
    const result = response.data;
    const detail = `Created ${result.created} users${result.skipped ? `, ${result.skipped} skipped` : ""}${result.failed ? `, ${result.failed} failed` : ""}.`;
    (result.failed || result.skipped ? toast.warn : toast.success)(detail);
    closeImport(true);
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error ? cause.message : "Unable to import users.",
    );
  } finally {
    importing.value = false;
  }
}

function openEmail(user: User) {
  selectedUser.value = user;
  emailForm.email = user.email;
  emailOpen.value = true;
}
function closeEmail(force = false) {
  if (force || !updatingEmail.value) {
    emailOpen.value = false;
    selectedUser.value = null;
    emailForm.email = "";
  }
}
async function updateEmail() {
  if (!selectedUser.value) return;
  updatingEmail.value = true;
  try {
    await apiFetch(
      `/api/v1/users/${encodeURIComponent(selectedUser.value.mattermost_user_id)}/email`,
      { method: "PATCH", body: JSON.stringify({ email: emailForm.email }) },
    );
    toast.success("Mattermost email updated.");
    closeEmail(true);
    await load();
  } catch (cause) {
    toast.error(
      cause instanceof Error
        ? cause.message
        : "Unable to update Mattermost email.",
    );
  } finally {
    updatingEmail.value = false;
  }
}

function openReset(user: User) {
  selectedUser.value = user;
  Object.assign(passwordForm, { new_password: "", confirm_password: "" });
  resetOpen.value = true;
}
function closeReset(force = false) {
  if (force || !resetting.value) {
    resetOpen.value = false;
    selectedUser.value = null;
    Object.assign(passwordForm, { new_password: "", confirm_password: "" });
  }
}
async function resetPassword() {
  if (!selectedUser.value) return;
  if (passwordForm.new_password !== passwordForm.confirm_password) {
    toast.error("Passwords do not match.");
    return;
  }
  resetting.value = true;
  try {
    await apiFetch(
      `/api/v1/users/${encodeURIComponent(selectedUser.value.mattermost_user_id)}/password`,
      {
        method: "PUT",
        body: JSON.stringify({ new_password: passwordForm.new_password }),
      },
    );
    toast.success("Mattermost password updated.");
    closeReset(true);
  } catch (cause) {
    toast.error(
      cause instanceof Error
        ? cause.message
        : "Unable to reset Mattermost password.",
    );
  } finally {
    resetting.value = false;
  }
}

function changePage(value: number) {
  page.value = value;
  void load();
}
function changePerPage(value: number) {
  perPage.value = value;
  page.value = 1;
  void load();
}
watch(search, () => {
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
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
        <p class="eyebrow">Mattermost directory</p>
        <h1>Users</h1>
      </div>
      <div v-if="canManage" class="entity-page-actions">
        <PrimeButton
          label="Import users"
          severity="secondary"
          outlined
          @click="importOpen = true"
        />
        <PrimeButton label="Add user" severity="success" @click="openCreate" />
      </div>
    </div>
    <Card class="customers-card">
      <div class="customers-toolbar">
        <span class="customers-search pi pi-search" aria-hidden="true" />
        <InputText
          v-model="search"
          class="customers-search-input"
          placeholder="Search username or email"
          aria-label="Search users"
        />
      </div>
      <Loading v-if="loading && !items.length" />
      <ErrorState
        v-else-if="error && !items.length"
        :message="error"
        @retry="load"
      />
      <template v-else>
        <p v-if="error" class="form-error customers-inline-error">
          {{ error }}
        </p>
        <DataTable
          :value="items"
          data-key="mattermost_user_id"
          class="customers-table"
          striped-rows
          responsive-layout="scroll"
          :loading="loading"
          :empty-message="
            search
              ? 'No matching Mattermost users found.'
              : 'No Mattermost users found.'
          "
        >
          <Column field="username" header="Username" />
          <Column field="email" header="Email" />
          <Column v-if="canManage" header="Actions"
            ><template #body="{ data }">
              <div class="row-actions">
                <PrimeButton
                  label="Edit email"
                  severity="secondary"
                  outlined
                  size="small"
                  @click="openEmail(data)"
                />
                <PrimeButton
                  label="Reset password"
                  severity="warn"
                  outlined
                  size="small"
                  @click="openReset(data)"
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
          :per-page-options="perPageOptions"
          @page="changePage"
          @per-page="changePerPage"
        />
      </template>
    </Card>

    <Dialog
      v-model:visible="createOpen"
      modal
      header="Add Mattermost user"
      :style="{ width: 'min(680px,calc(100vw - 32px))' }"
      :closable="!creating"
      @hide="clearCreate"
    >
      <form class="role-form" @submit.prevent="createUser">
        <label class="field"
          ><span>Username</span>
          <InputText
            v-model="createForm.username"
            required
            :disabled="creating"
            fluid
          />
        </label>
        <label class="field"
          ><span>Email</span>
          <InputText
            v-model="createForm.email"
            type="email"
            required
            :disabled="creating"
            fluid
          />
        </label>
        <label class="field"
          ><span>First name</span>
          <InputText
            v-model="createForm.first_name"
            :disabled="creating"
            fluid
          />
        </label>
        <label class="field"
          ><span>Last name</span>
          <InputText
            v-model="createForm.last_name"
            :disabled="creating"
            fluid
          />
        </label>
        <label class="field"
          ><span>Password</span>
          <InputText
            v-model="createForm.password"
            type="password"
            minlength="8"
            required
            :disabled="creating"
            fluid
          />
        </label>
        <label class="field"
          ><span>Confirm password</span>
          <InputText
            v-model="createForm.confirm_password"
            type="password"
            minlength="8"
            required
            :disabled="creating"
            fluid
          />
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="creating"
            @click="closeCreate()"
          />
          <PrimeButton
            type="submit"
            label="Create user"
            :loading="creating"
            :disabled="createForm.password !== createForm.confirm_password"
          />
        </div>
      </form>
    </Dialog>

    <Dialog
      v-model:visible="importOpen"
      modal
      header="Import Mattermost users"
      :style="{ width: 'min(820px,calc(100vw - 32px))' }"
      :closable="!importing"
      @hide="csvText = ''"
    >
      <div class="role-form">
        <p class="muted">
          CSV header:
          <strong>username,email,first_name,last_name,password</strong>. Maximum
          100 users per import.
        </p>
        <div class="form-actions">
          <input
            type="file"
            accept=".csv,text/csv"
            :disabled="importing"
            @change="readCSV"
          />
          <PrimeButton
            type="button"
            label="Download CSV template"
            severity="secondary"
            outlined
            @click="downloadTemplate"
          />
        </div>
        <label class="field"
          ><span>CSV content</span
          ><Textarea
            v-model="csvText"
            rows="10"
            :disabled="importing"
            fluid
            placeholder="Paste CSV content here"
        /></label>
        <p v-if="parsedRows.length" class="muted">
          {{ validRows.length }} valid rows<span v-if="invalidRows.length"
            >, {{ invalidRows.length }} invalid rows</span
          >.
        </p>
        <ul v-if="invalidRows.length" class="form-error">
          <li v-for="row in invalidRows.slice(0, 10)" :key="row.row">
            Row {{ row.row }}: {{ row.error }}
          </li>
        </ul>
        <p v-if="validRows.length > 100" class="form-error">
          Import is limited to 100 users.
        </p>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="importing"
            @click="closeImport()"
          />
          <PrimeButton
            type="button"
            label="Import users"
            :loading="importing"
            :disabled="
              !validRows.length ||
              !!invalidRows.length ||
              validRows.length > 100
            "
            @click="importUsers"
          />
        </div>
      </div>
    </Dialog>

    <Dialog
      v-model:visible="emailOpen"
      modal
      :header="`Edit email for ${selectedUser?.username ?? 'user'}`"
      :style="{ width: 'min(560px,calc(100vw - 32px))' }"
      :closable="!updatingEmail"
      @hide="closeEmail(true)"
    >
      <form class="role-form" @submit.prevent="updateEmail">
        <p class="muted">
          This changes the user's Mattermost email only. LDAP, SAML, or OIDC
          users may have their email restored by the configured identity
          provider.
        </p>
        <label class="field"
          ><span>Email</span>
          <InputText
            v-model="emailForm.email"
            type="email"
            required
            :disabled="updatingEmail"
            fluid
          />
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="updatingEmail"
            @click="closeEmail()"
          />
          <PrimeButton
            type="submit"
            label="Save email"
            :loading="updatingEmail"
            :disabled="
              !emailForm.email.trim() || emailForm.email === selectedUser?.email
            "
          />
        </div>
      </form>
    </Dialog>

    <Dialog
      v-model:visible="resetOpen"
      modal
      :header="`Reset password for ${selectedUser?.username ?? 'user'}`"
      :style="{ width: 'min(560px,calc(100vw - 32px))' }"
      :closable="!resetting"
      @hide="closeReset(true)"
    >
      <form class="role-form" @submit.prevent="resetPassword">
        <p class="muted">
          This changes the user's Mattermost password. LDAP, SAML, or OIDC users
          must reset their password through the configured identity provider if
          Mattermost rejects this operation.
        </p>
        <label class="field"
          ><span>New password</span>
          <InputText
            v-model="passwordForm.new_password"
            type="password"
            minlength="8"
            required
            :disabled="resetting"
            fluid
          />
        </label>
        <label class="field"
          ><span>Confirm password</span>
          <InputText
            v-model="passwordForm.confirm_password"
            type="password"
            minlength="8"
            required
            :disabled="resetting"
            fluid
          />
        </label>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="resetting"
            @click="closeReset()"
          />
          <PrimeButton
            type="submit"
            label="Reset password"
            severity="warn"
            :loading="resetting"
            :disabled="
              passwordForm.new_password !== passwordForm.confirm_password
            "
          />
        </div>
      </form>
    </Dialog>
  </section>
</template>
