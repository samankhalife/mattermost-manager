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
import { useRoute } from "vue-router";
import Badge from "primevue/badge";
import Checkbox from "primevue/checkbox";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Dialog from "primevue/dialog";
import Menu from "primevue/menu";
import Message from "primevue/message";
import Select from "primevue/select";
import SelectButton from "primevue/selectbutton";
import PrimeButton from "primevue/button";
import PrimeTab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import Textarea from "primevue/textarea";
import ToggleSwitch from "primevue/toggleswitch";
import type { MenuItem } from "primevue/menuitem";
import { apiFetch } from "../../api/client";
import { useAuthStore } from "../../auth/store";
import Card from "../../components/Card.vue";
import EntityListFooter from "../../components/EntityListFooter.vue";
import ErrorState from "../../components/ErrorState.vue";
import Loading from "../../components/Loading.vue";
import NotifierConversationView from "../../components/NotifierConversationView.vue";
import { readNotifierDrilldown } from "../../analytics/drilldown";
import { ConfirmationActionCoordinator } from "../../notifier/context";
import {
  buildMergeSelection,
  defaultMergeTarget,
} from "../../notifier/merge";
import { useNotifierRuntimeStore } from "../../notifier/runtime";
import type {
  ConversationSection,
  ConversationTimelineItem,
  NotifierAgent,
  NotifierHistoryEntry as HistoryEntry,
  NotifierMessage,
  NotifierProduct,
  NotifierRow as Row,
} from "../../notifier/types";

type NotifierMeta = {
  total: number;
  total_pages: number;
  from: number;
  to: number;
  counts: Record<string, number>;
};

type Tab = "normal" | "waiting" | "archived" | "incident";
const route = useRoute();
const initialDrilldown = readNotifierDrilldown(route.query);
const tabOptions = [
  {
    label: "Active",
    value: "normal",
    icon: "pi pi-play-circle",
    severity: "success",
  },
  { label: "Waiting", value: "waiting", icon: "pi pi-clock", severity: "warn" },
  {
    label: "Incident",
    value: "incident",
    icon: "pi pi-exclamation-triangle",
    severity: "danger",
  },
] as const;
const viewMode = ref<"table" | "conversation">("table");
const selectedThread = ref<Row | null>(null);
const conversation = ref<NotifierMessage[]>([]);
const conversationLoading = ref(false);
const conversationError = ref("");
const conversationSection = ref<ConversationSection>("all");
const conversationHistory = ref<HistoryEntry[]>([]);
const conversationHistoryLoading = ref(false);
const conversationHistoryError = ref("");
const conversationView = ref<InstanceType<
  typeof NotifierConversationView
> | null>(null);
const notifierViewStateKey = "mattermost-manager:notifier:view-state:v1";
const savedViewState = JSON.parse(
  localStorage.getItem(notifierViewStateKey) || "{}",
) as {
  viewMode?: "table" | "conversation";
  threadID?: number;
  section?: ConversationSection;
  tab?: Tab;
  page?: number;
  perPage?: 25 | 50 | 100;
  search?: string;
  scrollPositions?: Record<string, number>;
};
let initialThreadID = initialDrilldown.threadID ?? savedViewState.threadID;
const scrollPositions = savedViewState.scrollPositions ?? {};
if (savedViewState.viewMode) viewMode.value = savedViewState.viewMode;
if (savedViewState.section) conversationSection.value = savedViewState.section;
const auth = useAuthStore();
const canManageNotifier = computed(() =>
  auth.canManage("operations.notifier.manage"),
);
const rows = ref<Row[]>([]);
const agents = ref<NotifierAgent[]>([]);
const selected = ref(new Set<number>());
const threadMenu = ref<InstanceType<typeof Menu> | null>(null);
const threadMenuItems = ref<MenuItem[]>([]);
const loading = ref(true);
const error = ref("");
const search = ref(savedViewState.search ?? "");
const tab = ref<Tab>((initialDrilldown.section ?? savedViewState.tab ?? "normal") as Tab);
const page = ref(savedViewState.page ?? 1);
const perPage = ref<25 | 50 | 100>(savedViewState.perPage ?? 25);
const meta = ref<NotifierMeta>({
  total: 0,
  total_pages: 1,
  from: 0,
  to: 0,
  counts: { normal: 0, archived: 0, incident: 0 },
});
const actionMenu = ref<InstanceType<typeof Menu> | null>(null);
const actionMenuItems = ref<MenuItem[]>([]);
const noteMenu = ref<InstanceType<typeof Menu> | null>(null);
const noteMenuItems = ref<MenuItem[]>([]);
const notesOpen = ref(false);
const notesTarget = ref<Row | null>(null);
const commentOpen = ref(false);
const commentTarget = ref<Row | null>(null);
const commentText = ref("");
const commentSaving = ref(false);
const commentError = ref("");
const editNoteOpen = ref(false);
const editNoteTarget = ref<HistoryEntry | null>(null);
const editNoteText = ref("");
const editNoteSaving = ref(false);
const editNoteError = ref("");
const deleteNoteOpen = ref(false);
const deleteNoteTarget = ref<HistoryEntry | null>(null);
const deleteNoteSaving = ref(false);
const deleteNoteError = ref("");
const showColumns = ref(false);
const assignOpen = ref(false);
const assignAgent = ref<number | null>(null);
const assignTargets = ref<number[]>([]);
const mergeOpen = ref(false);
const mergeTargetID = ref<number | null>(null);
const mergeSaving = ref(false);
const mergeError = ref("");
const confirmOpen = ref(false);
const confirmTitle = ref("");
const confirmMessage = ref("");
const confirmSaving = ref(false);
const confirmationCoordinator = new ConfirmationActionCoordinator();
const products = ref<NotifierProduct[]>([]);
const notifierRuntime = useNotifierRuntimeStore();
const { eventSequence, catchUpSequence, muted } = storeToRefs(notifierRuntime);
let refreshTimer: number | undefined;
const pendingProductSelections = new Map<
  number,
  { product_id?: number; tag_id?: number }
>();
const key = "mattermost-manager:notifier:columns:v2";
const saved = JSON.parse(localStorage.getItem(key) || "{}");
const columns = ref({
  message: saved.message !== false,
  acknowledged: saved.acknowledged !== false,
  assigned: saved.assigned !== false,
  product: saved.product !== false,
});
const allSelected = computed(
  () => rows.value.length > 0 && selected.value.size === rows.value.length,
);
const selectedRows = computed(() =>
  [...selected.value]
    .map((id) => rows.value.find((row) => row.id === id))
    .filter((row): row is Row => Boolean(row)),
);
const mergeTargetOptions = computed(() =>
  selectedRows.value.map((row) => ({
    label: `${row.sender_name || row.sender_username || "Unknown sender"} · #${row.channel_name || "channel"} · ${relative(row.posted_at)}`,
    value: row.id,
  })),
);
const mergeTarget = computed(() =>
  selectedRows.value.find((row) => row.id === mergeTargetID.value),
);
const bulkStatusActions = computed(() => {
  switch (tab.value) {
    case "normal":
      return [
        { label: "Waiting", action: "waiting" },
        { label: "Incident", action: "incident" },
      ];
    case "waiting":
      return [
        { label: "Active", action: "active" },
        { label: "Incident", action: "incident" },
      ];
    case "incident":
      return [
        { label: "Active", action: "active" },
        { label: "Waiting", action: "waiting" },
      ];
    default:
      return [];
  }
});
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
        is_agent: Boolean(agent),
        agent_color: agent?.role_color,
        is_root: message.is_root,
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
function relative(v?: string) {
  if (!v) return "—";
  const s = Math.max(
    1,
    Math.floor((Date.now() - new Date(v).getTime()) / 1000),
  );
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}
async function loadDrilldownThread(id: number) {
  const response = await apiFetch<{
    data: {
      thread: {
        sender_name?: string;
        sender_username?: string;
        team_name?: string;
        channel_name?: string;
        message?: string;
        posted_at?: string;
        thread_url?: string;
      };
      operational: {
        new_messages_count?: number;
        comments_count?: number;
        is_read?: boolean;
        is_archived?: boolean;
        is_incident?: boolean;
        workflow_status?: Row["workflow_status"];
        assigned_to?: string;
        assigned_to_agent_id?: number;
        assigned_at?: string;
        acknowledged_by?: string;
        acknowledged_at?: string;
        product?: string;
        product_id?: number;
        tag?: string;
        tag_id?: number;
      };
    };
  }>(`/api/v1/notifier/${id}/context`);
  const thread = response.data.thread ?? {};
  const operational = response.data.operational ?? {};
  const row: Row = {
    id,
    sender_name: thread.sender_name,
    sender_username: thread.sender_username,
    team_name: thread.team_name,
    channel_name: thread.channel_name,
    message: thread.message || "",
    posted_at: thread.posted_at,
    thread_url: thread.thread_url,
    new_messages_count: Number(operational.new_messages_count || 0),
    comments_count: Number(operational.comments_count || 0),
    is_read: operational.is_read === true,
    is_archived: operational.is_archived === true,
    is_incident: operational.is_incident === true,
    workflow_status: operational.workflow_status,
    assigned_to: operational.assigned_to,
    assigned_to_agent_id: operational.assigned_to_agent_id,
    assigned_at: operational.assigned_at,
    acknowledged_by: operational.acknowledged_by,
    acknowledged_at: operational.acknowledged_at,
    product: operational.product,
    product_id: operational.product_id,
    tag: operational.tag,
    tag_id: operational.tag_id,
  };
  if (row.is_archived) {
    localStorage.setItem(
      "mattermost-manager:archived:view-state:v1",
      JSON.stringify({ viewMode: "conversation", threadID: id, section: "all", page: 1, perPage: 25, search: "", scrollPositions: {} }),
    );
    window.location.assign("/archived");
    return;
  }
  viewMode.value = "conversation";
  selectedThread.value = row;
  await selectThread(row, false);
}
async function loadConversation(row: Row) {
  conversationLoading.value = true;
  conversationError.value = "";
  try {
    const r = await apiFetch<{ data: { messages: NotifierMessage[] } }>(
      `/api/v1/notifier/${row.id}/conversation`,
    );
    if (selectedThread.value?.id === row.id)
      conversation.value = r.data.messages ?? [];
  } catch (e) {
    if (selectedThread.value?.id === row.id) {
      conversationError.value =
        e instanceof Error ? e.message : "Conversation unavailable";
      conversation.value = [];
    }
  } finally {
    if (selectedThread.value?.id === row.id) conversationLoading.value = false;
  }
}
async function loadConversationHistory(row: Row) {
  conversationHistoryLoading.value = true;
  conversationHistoryError.value = "";
  try {
    const response = await apiFetch<{ data: HistoryEntry[] }>(
      `/api/v1/notifier/${row.id}/history`,
    );
    if (selectedThread.value?.id === row.id)
      conversationHistory.value = response.data ?? [];
  } catch (e) {
    if (selectedThread.value?.id === row.id) {
      conversationHistoryError.value =
        e instanceof Error ? e.message : "Unable to load notes";
      conversationHistory.value = [];
    }
  } finally {
    if (selectedThread.value?.id === row.id)
      conversationHistoryLoading.value = false;
  }
}
async function load(background = false) {
  const selectedID = selectedThread.value?.id ?? initialThreadID;
  initialThreadID = undefined;
  if (!background) loading.value = true;
  try {
    const q = new URLSearchParams({
      section: tab.value,
      page: String(page.value),
      per_page: String(perPage.value),
    });
    if (search.value) q.set("search", search.value);
    if (initialDrilldown.assignedTo) q.set("assigned_to", initialDrilldown.assignedTo);
    if (initialDrilldown.teamID) q.set("team_id", initialDrilldown.teamID);
    if (initialDrilldown.channelID) q.set("channel_id", initialDrilldown.channelID);
    const r = await apiFetch<{ data: Row[]; meta: NotifierMeta }>(
      `/api/v1/notifier/advanced?${q}`,
    );
    rows.value = r.data ?? [];
    meta.value = r.meta;
    if (
      !rows.value.length &&
      page.value > 1 &&
      meta.value.total_pages < page.value
    ) {
      page.value = Math.max(1, meta.value.total_pages || 1);
      await load();
      return;
    }
    if (!background) selected.value = new Set();
    error.value = "";
    void Promise.allSettled([loadAgents(), loadProducts()]);
    const current = selectedID
      ? rows.value.find((row) => row.id === selectedID)
      : undefined;
    if (current) {
      selectedThread.value = current;
      if (!conversation.value.length) {
        await Promise.all([
          loadConversation(current),
          loadConversationHistory(current),
        ]);
        await nextTick();
        const scrollKey = `${current.id}:${conversationSection.value}`;
        const savedScrollTop = scrollPositions[scrollKey];
        if (
          conversationView.value?.scrollElement &&
          typeof savedScrollTop === "number"
        )
          conversationView.value.scrollElement.scrollTop = savedScrollTop;
      }
    } else if (viewMode.value === "conversation") {
      selectedThread.value = null;
      conversation.value = [];
      conversationHistory.value = [];
      if (rows.value[0]) await selectThread(rows.value[0], false);
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Notifier unavailable";
  } finally {
    if (!background) loading.value = false;
  }
}
async function selectThread(row: Row, resetSection = true) {
  selectedThread.value = row;
  if (resetSection) conversationSection.value = "all";
  conversation.value = [];
  conversationHistory.value = [];
  conversationError.value = "";
  conversationHistoryError.value = "";
  await Promise.all([loadConversation(row), loadConversationHistory(row)]);
}
function setView(value: "table" | "conversation") {
  viewMode.value = value;
  if (value === "conversation" && !selectedThread.value && rows.value[0])
    void selectThread(rows.value[0]);
}
async function openInConversation(row: Row) {
  viewMode.value = "conversation";
  await selectThread(row);
  await nextTick();
  conversationView.value?.scrollElement?.scrollTo({ top: 0 });
}
function scheduleRefresh() {
  if (refreshTimer) clearTimeout(refreshTimer);
  refreshTimer = window.setTimeout(async () => {
    await load(true);
    if (selectedThread.value)
      await Promise.all([
        loadConversation(selectedThread.value),
        loadConversationHistory(selectedThread.value),
        conversationView.value?.refreshContext(),
      ]);
  }, 180);
}
async function loadAgents() {
  if (agents.value.length) return;
  const r = await apiFetch<{ data: NotifierAgent[] }>(
    "/api/v1/notifier/agents",
  );
  agents.value = r.data ?? [];
}
function closeMenus() {
  actionMenu.value?.hide();
  showColumns.value = false;
}
function onOutsideClick(event: PointerEvent) {
  const target = event.target as HTMLElement;
  if (!target.closest(".column-picker")) showColumns.value = false;
}
function toggle(id: number) {
  const n = new Set(selected.value);
  if (n.has(id)) n.delete(id);
  else n.add(id);
  selected.value = n;
}
function toggleAll() {
  selected.value = allSelected.value
    ? new Set()
    : new Set(rows.value.map((x) => x.id));
}
function changeTab(v: Tab) {
  tab.value = v;
  page.value = 1;
  selectedThread.value = null;
  conversation.value = [];
  conversationHistory.value = [];
  conversationSection.value = "all";
  closeMenus();
  void load();
}
function saveColumns() {
  localStorage.setItem(key, JSON.stringify(columns.value));
}
async function updateCell(row: Row, payload: Record<string, unknown>) {
  const previous = { ...row };
  Object.assign(row, payload);
  try {
    await apiFetch(`/api/v1/notifier/${row.id}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    });
    await load(true);
    if (selectedThread.value?.id === row.id)
      await conversationView.value?.refreshContext();
  } catch (e) {
    Object.assign(row, previous);
    error.value =
      e instanceof Error ? e.message : "Unable to update notification";
  }
}
function selectProduct(row: Row, value?: number) {
  if (!pendingProductSelections.has(row.id))
    pendingProductSelections.set(row.id, {
      product_id: row.product_id,
      tag_id: row.tag_id,
    });
  row.product_id = value;
  row.tag_id = undefined;
}
async function selectTag(row: Row, value?: number) {
  if (!row.product_id || !value) return;
  const previous = pendingProductSelections.get(row.id) ?? {
    product_id: row.product_id,
    tag_id: row.tag_id,
  };
  row.tag_id = value;
  try {
    await apiFetch(`/api/v1/notifier/${row.id}`, {
      method: "PATCH",
      body: JSON.stringify({ product_id: row.product_id, tag_id: value }),
    });
    pendingProductSelections.delete(row.id);
    const product = products.value.find((item) => item.id === row.product_id);
    row.product = product?.name;
    row.tag = product?.tags?.find((item) => item.id === value)?.name;
    await load(true);
    if (selectedThread.value?.id === row.id)
      await conversationView.value?.refreshContext();
  } catch (e) {
    row.product_id = previous.product_id;
    row.tag_id = previous.tag_id;
    pendingProductSelections.delete(row.id);
    error.value =
      e instanceof Error ? e.message : "Unable to update product and tag";
  }
}
function requestBulkStatus(actionName: string, label: string) {
  const ids = [...selected.value];
  requestConfirmation(
    `Set threads to ${label}`,
    `Move ${ids.length} selected thread${ids.length === 1 ? "" : "s"} to ${label}?`,
    () => action(ids, actionName),
  );
}
async function action(ids: number[], name: string, agentID?: number) {
  await apiFetch("/api/v1/notifier/bulk", {
    method: "POST",
    body: JSON.stringify({ ids, action: name, agent_id: agentID }),
  });
  assignOpen.value = false;
  await load();
  if (selectedThread.value && ids.includes(selectedThread.value.id))
    await conversationView.value?.refreshContext();
}
function openMerge() {
  const ids = [...selected.value];
  if (ids.length < 2) return;
  mergeTargetID.value = defaultMergeTarget(ids, rows.value);
  mergeError.value = "";
  mergeOpen.value = true;
}
function resetMerge() {
  if (mergeSaving.value) return;
  mergeTargetID.value = null;
  mergeError.value = "";
}
async function submitMerge() {
  const merge = buildMergeSelection([...selected.value], mergeTargetID.value);
  if (!merge) {
    mergeError.value = "Select at least two threads and choose the thread to keep.";
    return;
  }
  mergeSaving.value = true;
  mergeError.value = "";
  try {
    await apiFetch(`/api/v1/notifier/${merge.targetID}/merge`, {
      method: "POST",
      body: JSON.stringify({ source_ids: merge.sourceIDs }),
    });
    mergeOpen.value = false;
    selected.value = new Set();
    conversation.value = [];
    conversationHistory.value = [];
    await load();
    const target = rows.value.find((row) => row.id === merge.targetID);
    if (target) {
      viewMode.value = "conversation";
      await selectThread(target);
    }
  } catch (cause) {
    mergeError.value =
      cause instanceof Error ? cause.message : "Unable to merge threads.";
  } finally {
    mergeSaving.value = false;
  }
}
function openNotes(row: Row) {
  notesTarget.value = row;
  notesOpen.value = true;
}
function resetNotes() {
  notesTarget.value = null;
}
function openComment(row: Row) {
  commentTarget.value = row;
  commentText.value = "";
  commentError.value = "";
  commentOpen.value = true;
}
function resetComment() {
  if (commentSaving.value) return;
  commentTarget.value = null;
  commentText.value = "";
  commentError.value = "";
}
async function submitComment() {
  const comment = commentText.value.trim();
  if (!comment) {
    commentError.value = "Note is required.";
    return;
  }
  if (!commentTarget.value) return;
  const targetID = commentTarget.value.id;
  commentSaving.value = true;
  commentError.value = "";
  try {
    await apiFetch(`/api/v1/notifier/${targetID}/comments`, {
      method: "POST",
      body: JSON.stringify({ comment }),
    });
    commentOpen.value = false;
    await load();
    if (selectedThread.value?.id === targetID) {
      await Promise.all([
        loadConversationHistory(selectedThread.value),
        conversationView.value?.refreshContext(),
      ]);
    }
  } catch (e) {
    commentError.value = e instanceof Error ? e.message : "Unable to add note.";
  } finally {
    commentSaving.value = false;
  }
}
function openEditNote(entry: HistoryEntry) {
  if (!entry.can_edit || entry.id < 1) return;
  editNoteTarget.value = entry;
  editNoteText.value = entry.notes || "";
  editNoteError.value = "";
  editNoteOpen.value = true;
}
function resetEditNote() {
  if (editNoteSaving.value) return;
  editNoteTarget.value = null;
  editNoteText.value = "";
  editNoteError.value = "";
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
    await Promise.all([
      load(),
      loadConversationHistory(row),
      loadConversation(row),
    ]);
  } catch (e) {
    editNoteError.value =
      e instanceof Error ? e.message : "Unable to edit note.";
  } finally {
    editNoteSaving.value = false;
  }
}
function openDeleteNote(entry: HistoryEntry) {
  if (!entry.can_delete || entry.id < 1) return;
  deleteNoteTarget.value = entry;
  deleteNoteError.value = "";
  deleteNoteOpen.value = true;
}
function resetDeleteNote() {
  if (deleteNoteSaving.value) return;
  deleteNoteTarget.value = null;
  deleteNoteError.value = "";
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
    await Promise.all([
      load(),
      loadConversationHistory(row),
      loadConversation(row),
    ]);
  } catch (e) {
    deleteNoteError.value =
      e instanceof Error ? e.message : "Unable to delete note.";
  } finally {
    deleteNoteSaving.value = false;
  }
}
function showNoteMenu(event: MouseEvent, entry: HistoryEntry) {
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
async function openHistory(row: Row) {
  viewMode.value = "conversation";
  conversationSection.value = "history";
  await selectThread(row, false);
}
function requestConfirmation(title: string, message: string, task: () => Promise<void>) {
  if (!confirmationCoordinator.request(task)) return;
  confirmTitle.value = title;
  confirmMessage.value = message;
  confirmOpen.value = true;
}
function cancelConfirmation() {
  if (!confirmationCoordinator.cancel()) return;
  confirmOpen.value = false;
}
async function runConfirmedAction() {
  if (confirmSaving.value) return;
  confirmSaving.value = true;
  try {
    const result = await confirmationCoordinator.confirm();
    if (result.executed) confirmOpen.value = false;
  } finally {
    confirmSaving.value = false;
  }
}
async function archiveThread(row: Row) {
  const oldIndex = rows.value.findIndex((item) => item.id === row.id);
  try {
    await action([row.id], "archive");
    if (selectedThread.value?.id === row.id) {
      selectedThread.value = null;
      conversation.value = [];
      conversationHistory.value = [];
      if (rows.value.length)
        await selectThread(
          rows.value[Math.min(Math.max(oldIndex, 0), rows.value.length - 1)],
          false,
        );
    }
  } catch (cause) {
    error.value =
      cause instanceof Error ? cause.message : "Unable to archive thread";
  }
}
function showThreadMenu(event: MouseEvent, row: Row) {
  const items: MenuItem[] = [];
  if (canManageNotifier.value) {
    items.push(
      {
        label: "Assign to Me",
        icon: "pi pi-user-plus",
        command: () => void assignToMe(row),
      },
      {
        label: "Assign / Reassign",
        icon: "pi pi-users",
        command: () => openAssign([row.id]),
      },
      {
        label: "Unassign",
        icon: "pi pi-user-minus",
        disabled: !row.assigned_to_agent_id,
        command: () => requestConfirmation("Unassign thread", "Remove the current assignee from this thread?", () => action([row.id], "unassign")),
      },
      {
        label: "Mark as Read",
        icon: "pi pi-check-circle",
        disabled: row.is_read && !row.new_messages_count,
        command: () => void markRead(row),
      },
      { separator: true },
      {
        label: "Set Active",
        icon: "pi pi-play-circle",
        disabled: row.workflow_status === "active" && !row.is_incident,
        command: () => void action([row.id], "active"),
      },
      {
        label: "Set Waiting",
        icon: "pi pi-clock",
        disabled: row.workflow_status === "waiting",
        command: () => void action([row.id], "waiting"),
      },
      row.is_incident
        ? {
            label: "Remove Incident Flag",
            icon: "pi pi-minus-circle",
            command: () => requestConfirmation("Remove incident flag", "Remove the incident flag from this thread?", () => action([row.id], "unincident")),
          }
        : {
            label: "Flag as Incident",
            icon: "pi pi-exclamation-triangle",
            command: () => requestConfirmation("Flag as incident", "Flag this thread as an incident?", () => action([row.id], "incident")),
          },
    );
  }
  items.push(
    { separator: true },
    {
      label: "Add Note",
      icon: "pi pi-file-edit",
      command: () => openComment(row),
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
        label: "Archive Thread",
        icon: "pi pi-inbox",
        command: () => requestConfirmation("Archive thread", "Archive this thread and remove it from the active queue?", () => archiveThread(row)),
      },
    );
  threadMenuItems.value = items;
  threadMenu.value?.toggle(event);
}
function showActionMenu(event: MouseEvent, row: Row) {
  actionMenuItems.value = [
    {
      label: "Add Note",
      icon: "pi pi-file-edit",
      command: () => openComment(row),
    },
    {
      label: "View Notes",
      icon: "pi pi-file-edit",
      command: () => openNotes(row),
    },
    {
      label: "View History",
      icon: "pi pi-history",
      command: () => void openHistory(row),
    },
  ];
  actionMenu.value?.toggle(event);
}
async function loadProducts() {
  if (products.value.length) return;
  const r = await apiFetch<{ data: NotifierProduct[] }>(
    "/api/v1/products-managed?page=1&per_page=200",
  );
  products.value = (r.data ?? []).filter((p) => p.is_active);
}
async function markRead(row: Row, complete?: (error?: unknown) => void) {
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
async function assignToMe(row: Row, complete?: (error?: unknown) => void) {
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
function openAssign(ids: number[]) {
  assignTargets.value = ids;
  assignOpen.value = true;
  void loadAgents();
}
function editClassification(row: Row) {
  viewMode.value = "table";
  selectedThread.value = row;
  void loadProducts();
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
watch(columns, saveColumns, { deep: true });
watch(eventSequence, scheduleRefresh);
watch(catchUpSequence, scheduleRefresh);
function persistViewState() {
  localStorage.setItem(
    notifierViewStateKey,
    JSON.stringify({
      viewMode: viewMode.value,
      threadID: selectedThread.value?.id,
      section: conversationSection.value,
      tab: tab.value,
      page: page.value,
      perPage: perPage.value,
      search: search.value,
      scrollPositions,
    }),
  );
}
watch(
  [
    viewMode,
    conversationSection,
    tab,
    page,
    perPage,
    search,
    () => selectedThread.value?.id,
  ],
  persistViewState,
);
function saveConversationScroll() {
  if (selectedThread.value && conversationView.value?.scrollElement)
    scrollPositions[`${selectedThread.value.id}:${conversationSection.value}`] =
      conversationView.value?.scrollElement?.scrollTop;
  persistViewState();
}
onMounted(async () => {
  await load();
  if (initialDrilldown.threadID && selectedThread.value?.id !== initialDrilldown.threadID) {
    try {
      await loadDrilldownThread(initialDrilldown.threadID);
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : "Unable to open analytics conversation";
    }
  }
  document.addEventListener("pointerdown", onOutsideClick);
});
onBeforeUnmount(() => {
  saveConversationScroll();
  document.removeEventListener("pointerdown", onOutsideClick);
  if (refreshTimer) clearTimeout(refreshTimer);
});
</script>
<template>
  <section>
    <div class="notifier-header-controls">
      <Tabs
        :value="tab"
        class="notifier-tabs prime-notifier-tabs"
        @update:value="(value) => changeTab(value as Tab)"
      >
        <TabList>
          <PrimeTab
            v-for="option in tabOptions"
            :key="option.value"
            :value="option.value"
            :class="`notifier-status-tab notifier-status-tab--${option.value}`"
          >
            <i :class="option.icon" aria-hidden="true" />
            <span>{{ option.label }}</span>
            <Badge
              :value="meta.counts?.[option.value] || 0"
              :severity="option.severity"
            />
          </PrimeTab>
        </TabList>
      </Tabs>
      <div class="notifier-display-controls">
        <div class="notifier-sound-controls">
          <label for="notifier-sound">Notification sound</label>
          <ToggleSwitch
            input-id="notifier-sound"
            :model-value="!muted"
            aria-label="Bell notification"
            @update:model-value="(value) => (muted = !value)"
          />
          <PrimeButton
            icon="pi pi-volume-up"
            aria-label="Test bell notification"
            title="Test bell notification"
            size="small"
            severity="secondary"
            text
            rounded
            @click="notifierRuntime.testSound"
          />
        </div>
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
            ><button @click="openAssign([...selected])">Assign To</button
            ><button
              v-for="statusAction in bulkStatusActions"
              :key="statusAction.action"
              @click="requestBulkStatus(statusAction.action, statusAction.label)"
            >{{ statusAction.label }}</button
            ><button :disabled="selected.size < 2" @click="openMerge">Merge</button
            ><button @click="requestConfirmation('Archive threads', `Archive ${selected.size} selected thread${selected.size === 1 ? '' : 's'}?`, () => action([...selected], 'archive'))">Archive</button>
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
          <div class="column-picker">
            <button @click="showColumns = !showColumns">Columns</button>
            <div v-if="showColumns" class="column-popover">
              <strong>Columns</strong
              ><label>
                <Checkbox v-model="columns.message" binary /> Message </label
              ><label>
                <Checkbox v-model="columns.acknowledged" binary /> Acknowledged
                By </label
              ><label>
                <Checkbox v-model="columns.assigned" binary /> Assigned To </label
              ><label>
                <Checkbox v-model="columns.product" binary /> Product / Tag
              </label>
            </div>
          </div>
        </div>
        <Loading v-if="loading" />
        <ErrorState v-else-if="error" :message="error" @retry="load" />
        <div v-else class="notifier-table-wrap">
          <DataTable
            :value="rows"
            data-key="id"
            class="notifier-edit-table"
            striped-rows
            scrollable
            resizable-columns
            column-resize-mode="expand"
            state-storage="local"
            state-key="mattermost-manager-notifier-table-v4"
            :table-style="{ width: '100%', tableLayout: 'fixed' }"
          >
            <Column header="" class="notifier-col-select" style="width: 2.75rem"
              ><template #header>
                <Checkbox
                  :model-value="allSelected"
                  binary
                  :indeterminate="selected.size > 0 && !allSelected"
                  @update:model-value="toggleAll"
                /> </template
              ><template #body="{ data }">
                <Checkbox
                  :model-value="selected.has(data.id)"
                  binary
                  @update:model-value="toggle(data.id)"
                />
              </template>
            </Column>
            <Column
              header="Sender"
              class="notifier-col-sender"
              style="width: 8.5rem"
              ><template #body="{ data }"
                ><strong>{{
                  data.sender_name || data.sender_username || "—"
                }}</strong
                ><small>{{ data.team_name || "—" }}</small></template
              >
            </Column>
            <Column
              v-if="columns.message"
              field="message"
              header="Message"
              class="notifier-col-message"
              style="width: 22rem"
            >
              <template #body="{ data }"
                ><span class="notifier-message-preview" :title="data.message">{{
                  data.message
                }}</span></template
              >
            </Column>
            <Column header="New" class="notifier-col-new" style="width: 4rem"
              ><template #body="{ data }"
                ><span
                  class="new-count"
                  :class="{
                    'new-count--active': Number(data.new_messages_count) > 0,
                  }"
                  >{{
                    Number(data.new_messages_count) > 0
                      ? data.new_messages_count
                      : "—"
                  }}</span
                ></template
              ></Column
            >
            <Column
              header="Channel"
              class="notifier-col-channel"
              style="width: 7rem"
              ><template #body="{ data }"
                ><span class="channel-hash">#</span>
                {{ data.channel_name || "—" }}</template
              >
            </Column>
            <Column header="Time" class="notifier-col-time" style="width: 5rem"
              ><template #body="{ data }">{{
                relative(data.posted_at)
              }}</template></Column
            >
            <Column
              header="Status"
              class="notifier-col-status"
              style="width: 8.5rem"
              ><template #body="{ data }"
                ><Select
                  :model-value="
                    data.workflow_status ||
                    (data.is_incident ? 'incident' : 'active')
                  "
                  :options="[
                    { label: 'Active', value: 'active' },
                    { label: 'Waiting', value: 'waiting' },
                    { label: 'Incident', value: 'incident' },
                  ]"
                  option-label="label"
                  option-value="value"
                  class="notifier-cell-select"
                  @update:model-value="
                    (value) => updateCell(data, { status: value })
                  "
              /></template>
            </Column>
            <Column
              v-if="columns.acknowledged"
              header="Acknowledged By"
              class="notifier-col-acknowledged"
              style="width: 9rem"
            >
              <template #body="{ data }"
                ><strong>{{ data.acknowledged_by || "—" }}</strong
                ><small>{{ relative(data.acknowledged_at) }}</small></template
              >
            </Column>
            <Column
              v-if="columns.assigned"
              header="Assigned To"
              class="notifier-col-assigned"
              style="width: 9rem"
              ><template #body="{ data }"
                ><Select
                  :model-value="data.assigned_to_agent_id"
                  :options="agents"
                  option-label="name"
                  option-value="id"
                  show-clear
                  placeholder="Waiting"
                  class="notifier-cell-select"
                  @show="loadAgents"
                  @update:model-value="
                    (value) =>
                      updateCell(data, { assigned_to_agent_id: value ?? 0 })
                  "
              /></template>
            </Column>
            <Column
              v-if="columns.product"
              header="Product / Tag"
              class="notifier-col-product"
              style="width: 10rem"
              ><template #body="{ data }">
                <div class="notifier-product-edit">
                  <Select
                    :model-value="data.product_id"
                    :options="products"
                    option-label="name"
                    option-value="id"
                    placeholder="Product"
                    @show="loadProducts"
                    @update:model-value="(value) => selectProduct(data, value)"
                  /><Select
                    :model-value="data.tag_id"
                    :options="
                      (
                        products.find((p) => p.id === data.product_id)?.tags ??
                        []
                      ).filter((t: any) => t.is_active)
                    "
                    option-label="name"
                    option-value="id"
                    placeholder="Tag"
                    :disabled="!data.product_id"
                    @update:model-value="(value) => selectTag(data, value)"
                  />
                </div>
              </template>
            </Column>
            <Column
              header="Actions"
              class="notifier-col-actions"
              style="width: 16rem; min-width: 16rem"
            >
              <template #body="{ data }">
                <div class="notifier-primary-actions">
                  <PrimeButton
                    class="action-assign"
                    icon="pi pi-user-plus"
                    size="small"
                    rounded
                    aria-label="Assign to Me"
                    v-tooltip.top="'Assign to Me'"
                    @click="assignToMe(data)"
                  />
                  <PrimeButton
                    class="action-acknowledge"
                    icon="pi pi-check-circle"
                    size="small"
                    rounded
                    aria-label="Read"
                    v-tooltip.top="'Read'"
                    :disabled="data.is_read && !data.new_messages_count"
                    @click="markRead(data)"
                  />
                  <PrimeButton
                    v-if="data.thread_url"
                    as="a"
                    class="action-thread"
                    icon="pi pi-comments"
                    size="small"
                    aria-label="Open Thread"
                    v-tooltip.top="'Open Mattermost Thread'"
                    :href="data.thread_url"
                    target="_blank"
                    rel="noopener noreferrer"
                  />
                  <PrimeButton
                    class="action-conversation"
                    icon="pi pi-comment"
                    size="small"
                    rounded
                    aria-label="Open in Conversation"
                    v-tooltip.top="'Open in Conversation'"
                    @click="openInConversation(data)"
                  />
                  <PrimeButton
                    class="action-archive"
                    icon="pi pi-inbox"
                    severity="secondary"
                    variant="outlined"
                    size="small"
                    rounded
                    aria-label="Archive"
                    v-tooltip.top="'Archive'"
                    @click="archiveThread(data)"
                  />
                  <div class="action-cell">
                    <PrimeButton
                      class="action-more"
                      icon="pi pi-ellipsis-v"
                      severity="secondary"
                      variant="outlined"
                      size="small"
                      rounded
                      aria-label="More options"
                      aria-haspopup="menu"
                      v-tooltip.top="'More options'"
                      @click="showActionMenu($event, data)"
                    />
                  </div>
                </div>
              </template>
            </Column>
          </DataTable>
          <Menu
            ref="actionMenu"
            :model="actionMenuItems"
            popup
            append-to="body"
          />
        </div>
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
      :page="page"
      :per-page="perPage"
      :total="meta.total"
      :total-pages="meta.total_pages"
      :from="meta.from"
      :to="meta.to"
      :list-loading="loading"
      :selected-thread="selectedThread"
      :section="conversationSection"
      :timeline="conversationTimeline"
      :notes="conversationNotes"
      :history="conversationHistory"
      :conversation-loading="conversationLoading"
      :conversation-error="conversationError"
      :history-loading="conversationHistoryLoading"
      :history-error="conversationHistoryError"
      @select-thread="selectThread"
      @page="changePage"
      @per-page="changePerPage"
      @update-section="(value) => (conversationSection = value)"
      @add-note="openComment"
      @note-actions="showNoteMenu"
      @thread-actions="showThreadMenu"
      @manage-thread="showThreadMenu"
      @edit-classification="editClassification"
      @assign-to-me="assignToMe"
      @mark-read="markRead"
      @retry-conversation="loadConversation"
      @retry-history="loadConversationHistory"
      @scroll="saveConversationScroll"
    />
    <Menu ref="threadMenu" :model="threadMenuItems" popup append-to="body" />
    <Dialog
      v-model:visible="mergeOpen"
      modal
      header="Merge threads"
      :style="{ width: 'min(38rem, calc(100vw - 2rem))' }"
      :closable="!mergeSaving"
      @hide="resetMerge"
    >
      <form class="role-form notifier-merge-form" @submit.prevent="submitMerge">
        <Message severity="warn" :closable="false">
          {{ selected.size - 1 }} source thread{{ selected.size === 2 ? "" : "s" }} will be combined into one surviving thread. The backend verifies that every thread belongs to the same user.
        </Message>
        <label class="field">
          <span>Thread to keep</span>
          <Select
            v-model="mergeTargetID"
            :options="mergeTargetOptions"
            option-label="label"
            option-value="value"
            fluid
            :disabled="mergeSaving"
            aria-label="Thread to keep"
            @update:model-value="mergeError = ''"
          />
          <small v-if="mergeTarget" class="muted">
            Thread #{{ mergeTarget.id }} remains available; the other selected threads are removed from the active queue.
          </small>
        </label>
        <Message v-if="mergeError" severity="error" :closable="false">{{ mergeError }}</Message>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="mergeSaving"
            @click="mergeOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Merge Threads"
            icon="pi pi-clone"
            severity="warn"
            :loading="mergeSaving"
            :disabled="selected.size < 2 || !mergeTargetID"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="confirmOpen"
      modal
      :header="confirmTitle"
      :style="{ width: 'min(32rem, calc(100vw - 2rem))' }"
      :closable="!confirmSaving"
    >
      <div class="role-form">
        <p>{{ confirmMessage }}</p>
        <div class="form-actions">
          <PrimeButton label="Cancel" severity="secondary" outlined :disabled="confirmSaving" @click="cancelConfirmation" />
          <PrimeButton label="Confirm" severity="danger" :loading="confirmSaving" @click="runConfirmedAction" />
        </div>
      </div>
    </Dialog>
    <Dialog
      v-model:visible="notesOpen"
      modal
      header="Notification Notes"
      :style="{ width: 'min(35rem, calc(100vw - 2rem))' }"
      @hide="resetNotes"
    >
      <div v-if="notesTarget" class="role-form">
        <div class="field">
          <span>Notification</span>
          <small class="muted"
            >{{
              notesTarget.sender_name ||
              notesTarget.sender_username ||
              "Unknown sender"
            }}
            · #{{ notesTarget.channel_name || "channel" }}</small
          >
        </div>
        <Message
          v-if="!notesTarget.notes?.trim()"
          severity="secondary"
          :closable="false"
        >
          No notes are available for this notification.
        </Message>
        <div v-else class="field">
          <span>Notes</span>
          <p style="margin: 0; white-space: pre-wrap; overflow-wrap: anywhere">
            {{ notesTarget.notes }}
          </p>
        </div>
        <div class="form-actions">
          <PrimeButton
            label="Close"
            severity="secondary"
            outlined
            @click="notesOpen = false"
          />
        </div>
      </div>
    </Dialog>
    <Dialog
      v-model:visible="commentOpen"
      modal
      header="Add Note"
      :style="{ width: 'min(35rem, calc(100vw - 2rem))' }"
      :closable="!commentSaving"
      @hide="resetComment"
    >
      <form class="role-form" @submit.prevent="submitComment">
        <div v-if="commentTarget" class="field">
          <span>Notification</span>
          <small class="muted"
            >{{
              commentTarget.sender_name ||
              commentTarget.sender_username ||
              "Unknownsender"
            }}
            · #{{ commentTarget.channel_name || "channel" }}</small
          >
        </div>
        <label class="field">
          <span>Comment</span>
          <Textarea
            v-model="commentText"
            rows="5"
            auto-resize
            fluid
            autofocus
            placeholder="Write an internal note…"
            aria-label="Note"
            :disabled="commentSaving"
            @input="commentError = ''"
          />
          <small class="muted"
            >{{ commentText.trim().length }} characters</small
          >
        </label>
        <Message v-if="commentError" severity="error" :closable="false">{{
          commentError
        }}</Message>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="commentSaving"
            @click="commentOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Add Note"
            icon="pi pi-file-edit"
            :loading="commentSaving"
            :disabled="!commentText.trim()"
          />
        </div>
      </form>
    </Dialog>
    <Menu ref="noteMenu" :model="noteMenuItems" popup append-to="body" />
    <Dialog
      v-model:visible="editNoteOpen"
      modal
      header="Edit Note"
      :style="{ width: 'min(35rem, calc(100vw - 2rem))' }"
      :closable="!editNoteSaving"
      @hide="resetEditNote"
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
            aria-label="Edit note"
            :disabled="editNoteSaving"
            @input="editNoteError = ''"
        /></label>
        <Message v-if="editNoteError" severity="error" :closable="false">{{
          editNoteError
        }}</Message>
        <div class="form-actions">
          <PrimeButton
            type="button"
            label="Cancel"
            severity="secondary"
            outlined
            :disabled="editNoteSaving"
            @click="editNoteOpen = false"
          />
          <PrimeButton
            type="submit"
            label="Save Note"
            icon="pi pi-check"
            :loading="editNoteSaving"
            :disabled="!editNoteText.trim()"
          />
        </div>
      </form>
    </Dialog>
    <Dialog
      v-model:visible="deleteNoteOpen"
      modal
      header="Delete Note"
      :style="{ width: 'min(32rem, calc(100vw - 2rem))' }"
      :closable="!deleteNoteSaving"
      @hide="resetDeleteNote"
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
    <div v-if="assignOpen" class="dialog-backdrop">
      <div class="dialog">
        <h2>Assign notifications</h2>
        <select v-model="assignAgent">
          <option :value="null">Select agent</option>
          <option v-for="agent in agents" :key="agent.id" :value="agent.id">
            {{ agent.name }} — {{ agent.email }}
          </option>
        </select>
        <div class="form-actions">
          <button @click="assignOpen = false">Cancel</button
          ><button
            :disabled="!assignAgent"
            @click="action(assignTargets, 'assign', assignAgent || undefined)"
          >
            Assign
          </button>
        </div>
      </div>
    </div>
  </section>
</template>
