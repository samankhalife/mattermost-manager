<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { storeToRefs } from "pinia";
import Dialog from "primevue/dialog";
import Menu from "primevue/menu";
import Message from "primevue/message";
import PrimeButton from "primevue/button";
import SelectButton from "primevue/selectbutton";
import Textarea from "primevue/textarea";
import type { MenuItem } from "primevue/menuitem";
import { apiFetch } from "../../api/client";
import { useAuthStore } from "../../auth/store";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import NotifierConversationView from "../../components/NotifierConversationView.vue";
import NotifierResultsTable from "../../components/NotifierResultsTable.vue";
import { useNotifierRuntimeStore } from "../../notifier/runtime";
import type {
  ConversationSection,
  ConversationTimelineItem,
  NotifierAgent,
  NotifierHistoryEntry,
  NotifierMessage,
  NotifierProduct,
  NotifierRow,
} from "../../notifier/types";

const stateKey = "mattermost-manager:archived:view-state:v1";
type SavedState = {
  viewMode?: "table" | "conversation";
  threadID?: number;
  section?: ConversationSection;
  page?: number;
  perPage?: 25 | 50 | 100;
  search?: string;
  scrollPositions?: Record<string, number>;
};
let saved: SavedState = {};
try {
  saved = JSON.parse(localStorage.getItem(stateKey) || "{}") as SavedState;
} catch {
  saved = {};
}

const auth = useAuthStore();
const canManageNotifier = computed(() =>
  auth.canManage("operations.notifier.manage"),
);
const viewMode = ref<"table" | "conversation">(saved.viewMode ?? "table");
const rows = ref<NotifierRow[]>([]);
const selected = ref(new Set<number>());
const selectedThread = ref<NotifierRow | null>(null);
const initialThreadID = ref(saved.threadID);
const conversationSection = ref<ConversationSection>(saved.section ?? "all");
const conversation = ref<NotifierMessage[]>([]);
const conversationHistory = ref<NotifierHistoryEntry[]>([]);
const conversationLoading = ref(false);
const conversationError = ref("");
const historyLoading = ref(false);
const historyError = ref("");
const conversationView = ref<InstanceType<
  typeof NotifierConversationView
> | null>(null);
const scrollPositions = saved.scrollPositions ?? {};
const products = ref<NotifierProduct[]>([]);
const agents = ref<NotifierAgent[]>([]);
const pendingProductSelections = new Map<
  number,
  { product_id?: number; tag_id?: number }
>();
const loading = ref(true);
const error = ref("");
const search = ref(saved.search ?? "");
const page = ref(saved.page ?? 1);
const perPage = ref<25 | 50 | 100>(saved.perPage ?? 25);
const meta = ref<any>({ total: 0, total_pages: 1, from: 0, to: 0 });
const noteMenu = ref<InstanceType<typeof Menu> | null>(null);
const noteMenuItems = ref<MenuItem[]>([]);
const threadMenu = ref<InstanceType<typeof Menu> | null>(null);
const threadMenuItems = ref<MenuItem[]>([]);
const noteOpen = ref(false);
const noteTarget = ref<NotifierRow | null>(null);
const noteText = ref("");
const noteSaving = ref(false);
const noteError = ref("");
const editNoteOpen = ref(false);
const editNoteTarget = ref<NotifierHistoryEntry | null>(null);
const editNoteText = ref("");
const editNoteSaving = ref(false);
const editNoteError = ref("");
const deleteNoteOpen = ref(false);
const deleteNoteTarget = ref<NotifierHistoryEntry | null>(null);
const deleteNoteSaving = ref(false);
const deleteNoteError = ref("");
const restoreConfirmOpen = ref(false);
const restoreConfirmIDs = ref<number[]>([]);
const restoreConfirmSaving = ref(false);
const restoreConfirmError = ref("");
const runtime = useNotifierRuntimeStore();
const { eventSequence, catchUpSequence } = storeToRefs(runtime);
let timer: number | undefined;
let refreshTimer: number | undefined;

const conversationNotes = computed(() => {
  const entries = conversationHistory.value.filter(
    (entry) =>
      entry.action === "commented" &&
      !entry.deleted_at &&
      Boolean(entry.notes?.trim()),
  );
  const hasCommentHistory = conversationHistory.value.some(
    (entry) => entry.action === "commented",
  );
  if (
    entries.length ||
    hasCommentHistory ||
    !selectedThread.value?.notes?.trim()
  )
    return entries;
  return [
    {
      id: -selectedThread.value.id,
      action: "note",
      notes: selectedThread.value.notes,
      created_at:
        selectedThread.value.acknowledged_at ||
        selectedThread.value.posted_at ||
        "",
    },
  ];
});
const conversationTimeline = computed<ConversationTimelineItem[]>(() =>
  [
    ...conversation.value.map((message) => {
      const agent = agents.value.find(
        (item) => item.mattermost_user_id === message.user_id,
      );
      return {
        id: `message-${message.id}`,
        kind: "message" as const,
        author: message.username || "Unknown",
        text: message.message,
        timestamp: message.create_at,
        user_id: message.user_id,
        is_root: message.is_root,
        is_agent: Boolean(agent),
        agent_color: agent?.role_color,
      };
    }),
    ...conversationNotes.value.map((entry) => ({
      id: `note-${entry.id}`,
      sourceNote: entry.id > 0 ? entry : undefined,
      kind: "note" as const,
      author: entry.agent_name || "System",
      text: entry.notes || "",
      timestamp: new Date(entry.created_at).getTime(),
      action: entry.action,
      product: entry.product_name,
      tag: entry.tag_name,
      edited_at: entry.edited_at,
    })),
  ].sort((a, b) => a.timestamp - b.timestamp),
);

async function loadConversation(row: NotifierRow) {
  conversationLoading.value = true;
  conversationError.value = "";
  try {
    const response = await apiFetch<{ data: { messages: NotifierMessage[] } }>(
      `/api/v1/notifier/${row.id}/conversation`,
    );
    if (selectedThread.value?.id === row.id)
      conversation.value = response.data.messages ?? [];
  } catch (cause) {
    if (selectedThread.value?.id === row.id) {
      conversationError.value =
        cause instanceof Error ? cause.message : "Conversation unavailable";
      conversation.value = [];
    }
  } finally {
    if (selectedThread.value?.id === row.id) conversationLoading.value = false;
  }
}
async function loadHistory(row: NotifierRow) {
  historyLoading.value = true;
  historyError.value = "";
  try {
    const response = await apiFetch<{ data: NotifierHistoryEntry[] }>(
      `/api/v1/notifier/${row.id}/history`,
    );
    if (selectedThread.value?.id === row.id)
      conversationHistory.value = response.data ?? [];
  } catch (cause) {
    if (selectedThread.value?.id === row.id) {
      historyError.value =
        cause instanceof Error ? cause.message : "Unable to load notes";
      conversationHistory.value = [];
    }
  } finally {
    if (selectedThread.value?.id === row.id) historyLoading.value = false;
  }
}
async function selectThread(row: NotifierRow, resetSection = true) {
  selectedThread.value = row;
  if (resetSection) conversationSection.value = "all";
  conversation.value = [];
  conversationHistory.value = [];
  await Promise.all([loadConversation(row), loadHistory(row)]);
}
async function load(background = false) {
  if (background && selected.value.size) return;
  if (!background) loading.value = true;
  const selectedID = selectedThread.value?.id ?? initialThreadID.value;
  initialThreadID.value = undefined;
  try {
    const query = new URLSearchParams({
      section: "archived",
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value) query.set("search", search.value);
    const response = await apiFetch<{ data: NotifierRow[]; meta: any }>(
      `/api/v1/notifier/advanced?${query}`,
    );
    rows.value = response.data ?? [];
    meta.value = response.meta;
    if (!background) selected.value = new Set();
    error.value = "";
    if (selectedID) {
      const current = rows.value.find((row) => row.id === selectedID);
      if (current) {
        selectedThread.value = current;
        if (viewMode.value === "conversation" && !conversation.value.length) {
          await Promise.all([loadConversation(current), loadHistory(current)]);
          await nextTick();
          const top =
            scrollPositions[`${current.id}:${conversationSection.value}`];
          if (conversationView.value?.scrollElement && typeof top === "number")
            conversationView.value.scrollElement.scrollTop = top;
        }
      } else if (selectedThread.value?.id === selectedID) {
        selectedThread.value = null;
        conversation.value = [];
        conversationHistory.value = [];
      }
    }
    if (
      viewMode.value === "conversation" &&
      !selectedThread.value &&
      rows.value[0]
    )
      await selectThread(rows.value[0], false);
  } catch (cause) {
    if (!background)
      error.value =
        cause instanceof Error ? cause.message : "Archived threads unavailable";
  } finally {
    if (!background) loading.value = false;
  }
}
async function loadProducts() {
  if (products.value.length) return;
  const response = await apiFetch<{ data: NotifierProduct[] }>(
    "/api/v1/products-managed?page=1&per_page=200",
  );
  products.value = (response.data ?? []).filter((product) => product.is_active);
}
async function loadAgents() {
  if (agents.value.length) return;
  const response = await apiFetch<{ data: NotifierAgent[] }>(
    "/api/v1/notifier/agents",
  );
  agents.value = response.data ?? [];
}
function selectProduct(row: NotifierRow, productID?: number) {
  if (!pendingProductSelections.has(row.id))
    pendingProductSelections.set(row.id, {
      product_id: row.product_id,
      tag_id: row.tag_id,
    });
  row.product_id = productID;
  row.tag_id = undefined;
}
async function selectTag(row: NotifierRow, tagID?: number) {
  if (!row.product_id || !tagID) return;
  const previous = pendingProductSelections.get(row.id) ?? {
    product_id: row.product_id,
    tag_id: row.tag_id,
  };
  row.tag_id = tagID;
  try {
    await apiFetch(`/api/v1/notifier/${row.id}`, {
      method: "PATCH",
      body: JSON.stringify({ product_id: row.product_id, tag_id: tagID }),
    });
    pendingProductSelections.delete(row.id);
    const product = products.value.find((item) => item.id === row.product_id);
    row.product = product?.name;
    row.tag = product?.tags?.find((item) => item.id === tagID)?.name;
    await load(true);
    if (selectedThread.value?.id === row.id)
      await conversationView.value?.refreshContext();
  } catch (cause) {
    row.product_id = previous.product_id;
    row.tag_id = previous.tag_id;
    pendingProductSelections.delete(row.id);
    error.value =
      cause instanceof Error
        ? cause.message
        : "Unable to update product and tag";
  }
}
function requestRestore(ids: number[]) {
  if (restoreConfirmSaving.value || !ids.length) return;
  restoreConfirmIDs.value = [...ids];
  restoreConfirmError.value = "";
  restoreConfirmOpen.value = true;
}
async function confirmRestore() {
  if (restoreConfirmSaving.value || !restoreConfirmIDs.value.length) return;
  restoreConfirmSaving.value = true;
  restoreConfirmError.value = "";
  try {
    await restore(restoreConfirmIDs.value);
    restoreConfirmOpen.value = false;
    restoreConfirmIDs.value = [];
  } catch (cause) {
    restoreConfirmError.value =
      cause instanceof Error ? cause.message : "Unable to restore threads";
  } finally {
    restoreConfirmSaving.value = false;
  }
}
async function restore(ids: number[]) {
  const restoredSelected =
    selectedThread.value && ids.includes(selectedThread.value.id);
  const oldIndex = restoredSelected
    ? rows.value.findIndex((row) => row.id === selectedThread.value?.id)
    : -1;
  await apiFetch("/api/v1/notifier/bulk", {
    method: "POST",
    body: JSON.stringify({ ids, action: "restore" }),
  });
  selected.value = new Set();
  if (restoredSelected) {
    selectedThread.value = null;
    conversation.value = [];
    conversationHistory.value = [];
  }
  await load();
  if (!rows.value.length && page.value > 1) {
    page.value--;
    await load();
  }
  if (
    viewMode.value === "conversation" &&
    restoredSelected &&
    rows.value.length
  )
    await selectThread(
      rows.value[Math.min(Math.max(oldIndex, 0), rows.value.length - 1)],
      false,
    );
}
function toggle(id: number) {
  const next = new Set(selected.value);
  next.has(id) ? next.delete(id) : next.add(id);
  selected.value = next;
}
function toggleAll() {
  selected.value =
    selected.value.size === rows.value.length
      ? new Set()
      : new Set(rows.value.map((row) => row.id));
}
function setView(value: "table" | "conversation") {
  viewMode.value = value;
  if (value === "conversation" && !selectedThread.value && rows.value[0])
    void selectThread(rows.value[0]);
}
function openConversation(row: NotifierRow) {
  viewMode.value = "conversation";
  void selectThread(row);
}
function openNote(row: NotifierRow) {
  noteTarget.value = row;
  noteText.value = "";
  noteError.value = "";
  noteOpen.value = true;
}
function resetNote() {
  if (noteSaving.value) return;
  noteTarget.value = null;
  noteText.value = "";
  noteError.value = "";
}
async function submitNote() {
  const comment = noteText.value.trim();
  if (!comment) {
    noteError.value = "Note is required.";
    return;
  }
  if (!noteTarget.value) return;
  const row = noteTarget.value;
  noteSaving.value = true;
  noteError.value = "";
  try {
    await apiFetch(`/api/v1/notifier/${row.id}/comments`, {
      method: "POST",
      body: JSON.stringify({ comment }),
    });
    noteOpen.value = false;
    row.comments_count = Number(row.comments_count || 0) + 1;
    await Promise.all([
      load(true),
      selectedThread.value?.id === row.id
        ? loadHistory(row)
        : Promise.resolve(),
      selectedThread.value?.id === row.id
        ? conversationView.value?.refreshContext()
        : Promise.resolve(),
    ]);
  } catch (cause) {
    noteError.value =
      cause instanceof Error ? cause.message : "Unable to add note.";
  } finally {
    noteSaving.value = false;
  }
}
function openEditNote(entry: NotifierHistoryEntry) {
  if (!entry.can_edit || entry.id < 1) return;
  editNoteTarget.value = entry;
  editNoteText.value = entry.notes || "";
  editNoteError.value = "";
  editNoteOpen.value = true;
}
async function submitEditNote() {
  const comment = editNoteText.value.trim();
  if (!comment) {
    editNoteError.value = "Note is required.";
    return;
  }
  if (!selectedThread.value || !editNoteTarget.value) return;
  const row = selectedThread.value;
  editNoteSaving.value = true;
  editNoteError.value = "";
  try {
    await apiFetch(
      `/api/v1/notifier/${row.id}/comments/${editNoteTarget.value.id}`,
      { method: "PATCH", body: JSON.stringify({ comment }) },
    );
    editNoteOpen.value = false;
    await Promise.all([load(true), loadHistory(row), loadConversation(row)]);
  } catch (cause) {
    editNoteError.value =
      cause instanceof Error ? cause.message : "Unable to edit note.";
  } finally {
    editNoteSaving.value = false;
  }
}
function openDeleteNote(entry: NotifierHistoryEntry) {
  if (!entry.can_delete || entry.id < 1) return;
  deleteNoteTarget.value = entry;
  deleteNoteError.value = "";
  deleteNoteOpen.value = true;
}
async function deleteNote() {
  if (!selectedThread.value || !deleteNoteTarget.value) return;
  const row = selectedThread.value;
  deleteNoteSaving.value = true;
  deleteNoteError.value = "";
  try {
    await apiFetch(
      `/api/v1/notifier/${row.id}/comments/${deleteNoteTarget.value.id}`,
      { method: "DELETE" },
    );
    deleteNoteOpen.value = false;
    await Promise.all([load(true), loadHistory(row), loadConversation(row)]);
  } catch (cause) {
    deleteNoteError.value =
      cause instanceof Error ? cause.message : "Unable to delete note.";
  } finally {
    deleteNoteSaving.value = false;
  }
}
function showNoteMenu(event: MouseEvent, entry: NotifierHistoryEntry) {
  const items: MenuItem[] = [];
  if (entry.can_edit)
    items.push({
      label: "Edit Note",
      icon: "pi pi-pencil",
      command: () => openEditNote(entry),
    });
  if (entry.can_delete)
    items.push({
      label: "Delete Note",
      icon: "pi pi-trash",
      class: "note-delete-menu-item",
      command: () => openDeleteNote(entry),
    });
  noteMenuItems.value = items;
  noteMenu.value?.toggle(event);
}
async function assignToMe(row: NotifierRow, complete?: (error?: unknown) => void) {
  try {
    await apiFetch(`/api/v1/notifier/${row.id}/assign-me`, { method: "POST" });
    await load(true);
    complete?.();
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to assign thread";
    complete?.(cause);
  }
}
async function markRead(row: NotifierRow, complete?: (error?: unknown) => void) {
  const previous = {
    is_read: row.is_read,
    new_messages_count: row.new_messages_count,
  };
  row.is_read = true;
  row.new_messages_count = 0;
  try {
    await apiFetch(`/api/v1/notifications/${row.id}/read`, { method: "POST" });
    await load(true);
    complete?.();
  } catch (cause) {
    Object.assign(row, previous);
    error.value =
      cause instanceof Error ? cause.message : "Unable to mark thread as read";
    complete?.(cause);
  }
}
async function openHistory(row: NotifierRow) {
  conversationSection.value = "history";
  await selectThread(row, false);
}
function showThreadMenu(event: MouseEvent, row: NotifierRow) {
  const items: MenuItem[] = [];
  if (canManageNotifier.value)
    items.push(
      {
        label: "Assign to Me",
        icon: "pi pi-user-plus",
        command: () => void assignToMe(row),
      },
      {
        label: "Mark as Read",
        icon: "pi pi-check-circle",
        disabled: row.is_read && !row.new_messages_count,
        command: () => void markRead(row),
      },
    );
  items.push(
    { separator: true },
    {
      label: "Add Note",
      icon: "pi pi-file-edit",
      command: () => openNote(row),
    },
    {
      label: "View History",
      icon: "pi pi-history",
      command: () => void openHistory(row),
    },
  );
  if (row.thread_url)
    items.push({
      label: "Open Mattermost Thread",
      icon: "pi pi-comments",
      url: row.thread_url,
      target: "_blank",
    });
  if (canManageNotifier.value)
    items.push(
      { separator: true },
      {
        label: "Restore Thread",
        icon: "pi pi-replay",
        command: () => requestRestore([row.id]),
      },
    );
  threadMenuItems.value = items;
  threadMenu.value?.toggle(event);
}
function scheduleRefresh() {
  if (refreshTimer) clearTimeout(refreshTimer);
  refreshTimer = window.setTimeout(async () => {
    await load(true);
    if (selectedThread.value)
      await Promise.all([
        loadConversation(selectedThread.value),
        loadHistory(selectedThread.value),
        conversationView.value?.refreshContext(),
      ]);
  }, 180);
}
function changePage(value: number) {
  page.value = value;
  void load();
}
function changePerPage(value: number) {
  perPage.value = value as 25 | 50 | 100;
  page.value = 1;
  void load();
}
function persistState() {
  localStorage.setItem(
    stateKey,
    JSON.stringify({
      viewMode: viewMode.value,
      threadID: selectedThread.value?.id,
      section: conversationSection.value,
      page: page.value,
      perPage: perPage.value,
      search: search.value,
      scrollPositions,
    }),
  );
}
function saveScroll() {
  if (selectedThread.value && conversationView.value?.scrollElement)
    scrollPositions[`${selectedThread.value.id}:${conversationSection.value}`] =
      conversationView.value.scrollElement.scrollTop;
  persistState();
}
watch(
  [
    viewMode,
    conversationSection,
    page,
    perPage,
    search,
    () => selectedThread.value?.id,
  ],
  persistState,
);
watch(eventSequence, scheduleRefresh);
watch(catchUpSequence, scheduleRefresh);
onMounted(() => {
  void Promise.all([load(), loadProducts(), loadAgents()]);
  timer = window.setInterval(() => {
    void load(true);
  }, 10_000);
});
onBeforeUnmount(() => {
  saveScroll();
  if (timer) clearInterval(timer);
  if (refreshTimer) clearTimeout(refreshTimer);
});
</script>

<template>
  <section>
    <div class="notifier-header-controls">
      <div class="page-heading">
        <p class="eyebrow">Operations</p>
        <h1>Archived</h1>
      </div>
      <div class="notifier-display-controls">
        <div class="notifier-view-toggle">
          <SelectButton
            :model-value="viewMode"
            :options="[
              { label: 'Table', value: 'table' },
              { label: 'Conversation', value: 'conversation' },
            ]"
            option-label="label"
            option-value="value"
            :allow-empty="false"
            @update:model-value="setView"
          />
        </div>
      </div>
    </div>
    <template v-if="viewMode === 'table'">
      <Card class="notifier-card">
        <div class="notifier-toolbar">
          <div v-if="selected.size" class="bulk-toolbar">
            <strong>{{ selected.size }} selected</strong
            ><button @click="requestRestore([...selected])">Restore</button>
          </div>
          <div class="notifier-search">
            <span>⌕</span
            ><input
              v-model="search"
              placeholder="Search"
              @keyup.enter="
                page = 1;
                load();
              "
            />
          </div>
        </div>
        <Loading v-if="loading" />
        <ErrorState v-else-if="error" :message="error" @retry="load()" />
        <template v-else>
          <NotifierResultsTable
            :rows="rows"
            :selected="selected"
            state-key="mattermost-manager-archived-table-v1"
            :editable="false"
            product-editable
            :products="products"
            actions-width="11rem"
            @toggle="toggle"
            @toggle-all="toggleAll"
            @load-products="loadProducts"
            @select-product="selectProduct"
            @select-tag="selectTag"
            ><template #actions="{ row }">
              <div class="notifier-primary-actions">
                <PrimeButton
                  icon="pi pi-replay"
                  size="small"
                  rounded
                  aria-label="Restore notification"
                  v-tooltip.top="'Restore'"
                  @click="requestRestore([row.id])"
                />
                <PrimeButton
                  v-if="row.thread_url"
                  as="a"
                  class="action-thread"
                  icon="pi pi-comments"
                  size="small"
                  aria-label="Open Mattermost thread"
                  v-tooltip.top="'Open Mattermost Thread'"
                  :href="row.thread_url"
                  target="_blank"
                  rel="noopener noreferrer"
                />
                <PrimeButton
                  class="action-conversation"
                  icon="pi pi-comment"
                  size="small"
                  rounded
                  aria-label="Open in conversation"
                  v-tooltip.top="'Open in Conversation'"
                  @click="openConversation(row)"
                />
                <PrimeButton
                  icon="pi pi-file-edit"
                  size="small"
                  rounded
                  severity="secondary"
                  aria-label="Add note"
                  v-tooltip.top="'Add Note'"
                  @click="openNote(row)"
                />
              </div> </template
          ></NotifierResultsTable>
          <p v-if="!rows.length" class="empty-state">
            No archived threads found
          </p>
        </template>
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
      </Card>
    </template>
    <NotifierConversationView
      v-else
      ref="conversationView"
      :rows="rows"
      :total="meta.total"
      :selected-thread="selectedThread"
      :section="conversationSection"
      :timeline="conversationTimeline"
      :notes="conversationNotes"
      :history="conversationHistory"
      :conversation-loading="conversationLoading"
      :conversation-error="conversationError"
      :history-loading="historyLoading"
      :history-error="historyError"
      @select-thread="selectThread"
      @update-section="conversationSection = $event"
      @add-note="openNote"
      @note-actions="showNoteMenu"
      @thread-actions="showThreadMenu"
      @manage-thread="showThreadMenu"
      @edit-classification="
        (row) => {
          viewMode = 'table';
          selectedThread = row;
          loadProducts();
        }
      "
      @assign-to-me="assignToMe"
      @mark-read="markRead"
      @retry-conversation="loadConversation"
      @retry-history="loadHistory"
      @scroll="saveScroll"
    >
      <template #header-actions="{ row }">
        <PrimeButton
          label="Restore"
          icon="pi pi-replay"
          severity="secondary"
          outlined
          size="small"
          @click="requestRestore([row.id])"
        />
        <PrimeButton
          v-if="row.thread_url"
          as="a"
          label="Open Thread"
          icon="pi pi-comments"
          severity="secondary"
          outlined
          size="small"
          :href="row.thread_url"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="Open Mattermost thread"
        />
      </template>
    </NotifierConversationView>
    <Menu ref="noteMenu" :model="noteMenuItems" popup append-to="body" />
    <Menu ref="threadMenu" :model="threadMenuItems" popup append-to="body" />
    <Dialog
      v-model:visible="noteOpen"
      modal
      header="Add Note"
      :style="{ width: 'min(35rem, calc(100vw - 2rem))' }"
      :closable="!noteSaving"
      @hide="resetNote"
    >
      <form class="role-form" @submit.prevent="submitNote">
        <label class="field"
          ><span>Note</span
          ><Textarea
            v-model="noteText"
            rows="5"
            auto-resize
            fluid
            autofocus
            aria-label="Note"
            :disabled="noteSaving"
            @input="noteError = ''"
        /></label>
        <Message v-if="noteError" severity="error" :closable="false">{{
          noteError
        }}</Message>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="noteSaving"
            @click="noteOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Add Note"
            icon="pi pi-file-edit"
            :loading="noteSaving"
            :disabled="!noteText.trim()"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="editNoteOpen"
      modal
      header="Edit Note"
      :style="{ width: 'min(35rem, calc(100vw - 2rem))' }"
      :closable="!editNoteSaving"
      @hide="
        () => {
          if (!editNoteSaving) {
            editNoteTarget = null;
            editNoteText = '';
            editNoteError = '';
          }
        }
      "
    >
      <form class="role-form" @submit.prevent="submitEditNote">
        <label class="field"
          ><span>Note</span
          ><Textarea
            v-model="editNoteText"
            rows="5"
            auto-resize
            fluid
            autofocus
            :disabled="editNoteSaving"
        /></label>
        <Message v-if="editNoteError" severity="error" :closable="false">{{
          editNoteError
        }}</Message>
        <div class="form-actions">
          <PrimeButton
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="editNoteSaving"
            @click="editNoteOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Save Note"
            :loading="editNoteSaving"
            :disabled="!editNoteText.trim()"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="restoreConfirmOpen"
      modal
      header="Restore archived threads"
      :style="{ width: 'min(32rem, calc(100vw - 2rem))' }"
      :closable="!restoreConfirmSaving"
      @hide="
        () => {
          if (!restoreConfirmSaving) {
            restoreConfirmIDs = [];
            restoreConfirmError = '';
          }
        }
      "
    >
      <div class="role-form">
        <p>
          Restore {{ restoreConfirmIDs.length }} archived thread{{ restoreConfirmIDs.length === 1 ? '' : 's' }} to the active queue?
        </p>
        <Message v-if="restoreConfirmError" severity="error" :closable="false">{{ restoreConfirmError }}</Message>
        <div class="form-actions">
          <PrimeButton
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="restoreConfirmSaving"
            @click="restoreConfirmOpen = false"
          />
          <PrimeButton
            label="Restore"
            icon="pi pi-replay"
            :loading="restoreConfirmSaving"
            @click="confirmRestore"
          />
        </div>
      </div>
    </Dialog>
    <Dialog
      v-model:visible="deleteNoteOpen"
      modal
      header="Delete Note"
      :style="{ width: 'min(32rem, calc(100vw - 2rem))' }"
      :closable="!deleteNoteSaving"
    >
      <div class="role-form">
        <p>
          Delete this note? This action removes it from the conversation
          history.
        </p>
        <blockquote class="conversation-note-delete-preview">
          {{ deleteNoteTarget?.notes }}
        </blockquote>
        <Message v-if="deleteNoteError" severity="error" :closable="false">{{
          deleteNoteError
        }}</Message>
        <div class="form-actions">
          <PrimeButton
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="deleteNoteSaving"
            @click="deleteNoteOpen = false"
          />
          <PrimeButton
            label="Delete Note"
            icon="pi pi-trash"
            severity="danger"
            :loading="deleteNoteSaving"
            @click="deleteNote"
          />
        </div>
      </div>
    </Dialog>
  </section>
</template>
