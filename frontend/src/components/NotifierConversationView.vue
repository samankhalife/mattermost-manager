<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { apiFetch } from "../api/client";
import { useAuthStore } from "../auth/store";
import { channelVisibilityLabel } from "../channels/management";
import {
  ContextRequestEpoch,
  classifyContextLoadError,
  copyContextValue,
  displayValue,
  normalizeNotifierContext,
  normalizeRecentThreads,
  shouldLoadRecent,
  type ContextLoadIssue,
  type NotifierContext,
  type NotifierContextMeta,
  type RecentNotifierThread,
} from "../notifier/context";
import ErrorState from "./ErrorState.vue";
import Loading from "./Loading.vue";
import NotifierNoteBubble from "./NotifierNoteBubble.vue";
import PrimeButton from "primevue/button";
import Paginator, { type PageState } from "primevue/paginator";
import PrimeTab from "primevue/tab";
import TabList from "primevue/tablist";
import Tabs from "primevue/tabs";
import Tag from "primevue/tag";
import {
  formatShortTime,
  noteFromHistory,
  noteFromTimeline,
  notesWithDateSeparators,
  threadListModel,
  withDateSeparators,
} from "../notifier/conversationPresentation";
import { buildNotifierAuditTimeline } from "../notifier/history";
import {
  clampConversationSidebarWidth,
  loadConversationSidebarWidth,
  saveConversationSidebarWidth,
} from "../notifier/sidebarWidth";
import type {
  ConversationSection,
  ConversationTimelineItem,
  NotifierHistoryEntry,
  NotifierRow,
} from "../notifier/types";

const props = withDefaults(
  defineProps<{
    rows: NotifierRow[];
    page?: number;
    perPage?: number;
    total: number;
    totalPages?: number;
    from?: number;
    to?: number;
    listLoading?: boolean;
    selectedThread: NotifierRow | null;
    section: ConversationSection;
    timeline: ConversationTimelineItem[];
    notes: NotifierHistoryEntry[];
    history: NotifierHistoryEntry[];
    conversationLoading: boolean;
    conversationError: string;
    historyLoading: boolean;
    historyError: string;
  }>(),
  {
    page: 1,
    perPage: 25,
    totalPages: 1,
    from: 0,
    to: 0,
    listLoading: false,
  },
);

const emit = defineEmits<{
  selectThread: [row: NotifierRow];
  updateSection: [section: ConversationSection];
  addNote: [row: NotifierRow];
  noteActions: [event: MouseEvent, entry: NotifierHistoryEntry];
  threadActions: [event: MouseEvent, row: NotifierRow];
  retryConversation: [row: NotifierRow];
  retryHistory: [row: NotifierRow];
  page: [value: number];
  perPage: [value: number];
  scroll: [];
  assignToMe: [row: NotifierRow, complete: (error?: unknown) => void];
  markRead: [row: NotifierRow, complete: (error?: unknown) => void];
  manageThread: [event: MouseEvent, row: NotifierRow];
  editClassification: [row: NotifierRow];
}>();

const sectionModel = computed({
  get: () => props.section,
  set: (value) => emit("updateSection", value),
});
const scrollElement = ref<HTMLElement | null>(null);
const sidebarWidth = ref(loadConversationSidebarWidth());
const resizingSidebar = ref(false);
let resizeStartX = 0;
let resizeStartWidth = 0;
const auth = useAuthStore();
const context = ref<NotifierContext | null>(null);
const contextMeta = ref<NotifierContextMeta | null>(null);
const contextLoading = ref(false);
const contextIssue = ref<ContextLoadIssue | null>(null);
const copiedKey = ref("");
const userThreadsOpen = ref(false);
const teamThreadsOpen = ref(false);
const userThreads = ref<RecentNotifierThread[]>([]);
const teamThreads = ref<RecentNotifierThread[]>([]);
const userThreadsLoading = ref(false);
const teamThreadsLoading = ref(false);
const userThreadsLoaded = ref(false);
const teamThreadsLoaded = ref(false);
const userThreadsError = ref("");
const teamThreadsError = ref("");
const rootMessageExpanded = ref(false);
const contextRequests = new ContextRequestEpoch();
const recentRequests = {
  user: new ContextRequestEpoch(),
  team: new ContextRequestEpoch(),
};
const canViewUser = computed(
  () => contextMeta.value?.can_view_user ?? auth.canView("catalog.users.view"),
);
const canViewTeam = computed(
  () => contextMeta.value?.can_view_team ?? auth.canView("catalog.teams.view"),
);
const contextData = computed(() =>
  props.selectedThread
    ? normalizeNotifierContext(props.selectedThread, context.value)
    : null,
);
const adminPanelURL = computed(() => {
  const accountID = contextData.value?.team?.account_id?.trim();
  return accountID
    ? `https://admin.xxxxxxx.ir/accounts/${encodeURIComponent(accountID)}`
    : "";
});
const ticketsURL = computed(() => {
  const email = contextData.value?.team?.panel_email?.trim();
  return email
    ? `https://ticketing.xxxxxxx.ir/Management/Settings/frmUserPreview.aspx?popup=true&email=${encodeURIComponent(email)}`
    : "";
});
const userDisplayName = computed(() => {
  const user = contextData.value?.user;
  return (
    user?.display_name ||
    [user?.first_name, user?.last_name].filter(Boolean).join(" ") ||
    user?.username ||
    "Unknown user"
  );
});
const conversationDisplay = computed(() => withDateSeparators(props.timeline));
const noteModels = computed(() => props.notes.map(noteFromHistory));
const notesDisplay = computed(() => notesWithDateSeparators(noteModels.value));
const auditTimeline = computed(() =>
  buildNotifierAuditTimeline(props.selectedThread, props.history),
);
const auditSummary = computed(() => {
  const events = auditTimeline.value;
  const actors = new Set(
    events
      .map((event) => event.actor)
      .filter((actor) => actor && actor !== "System"),
  );
  return {
    events: events.length,
    actors: actors.size,
    latest: events.at(-1),
  };
});
function changePage(event: PageState) {
  const nextPage = event.page + 1;
  if (event.rows !== props.perPage) emit("perPage", event.rows);
  else if (nextPage !== props.page) emit("page", nextPage);
}
function applySidebarWidth(value: number) {
  sidebarWidth.value = clampConversationSidebarWidth(value);
}
function stopSidebarResize() {
  if (!resizingSidebar.value) return;
  resizingSidebar.value = false;
  document.body.classList.remove("conversation-sidebar-resizing");
  window.removeEventListener("pointermove", resizeSidebar);
  window.removeEventListener("pointerup", stopSidebarResize);
  window.removeEventListener("pointercancel", stopSidebarResize);
  saveConversationSidebarWidth(sidebarWidth.value);
}
function resizeSidebar(event: PointerEvent) {
  if (!resizingSidebar.value) return;
  applySidebarWidth(resizeStartWidth + event.clientX - resizeStartX);
}
function startSidebarResize(event: PointerEvent) {
  if (event.button !== 0 || window.matchMedia("(max-width: 760px)").matches)
    return;
  event.preventDefault();
  resizeStartX = event.clientX;
  resizeStartWidth = sidebarWidth.value;
  resizingSidebar.value = true;
  document.body.classList.add("conversation-sidebar-resizing");
  window.addEventListener("pointermove", resizeSidebar);
  window.addEventListener("pointerup", stopSidebarResize);
  window.addEventListener("pointercancel", stopSidebarResize);
}
function resizeSidebarWithKeyboard(event: KeyboardEvent) {
  if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
  event.preventDefault();
  const step = event.shiftKey ? 40 : 16;
  const direction = event.key === "ArrowRight" ? 1 : -1;
  applySidebarWidth(sidebarWidth.value + direction * step);
  saveConversationSidebarWidth(sidebarWidth.value);
}
onBeforeUnmount(stopSidebarResize);
function relative(value?: string) {
  if (!value) return "—";
  const seconds = Math.max(
    1,
    Math.floor((Date.now() - new Date(value).getTime()) / 1000),
  );
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}
function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : "Not available";
}
async function loadContext() {
  const row = props.selectedThread;
  if (!row) return;
  const requestID = contextRequests.begin();
  contextLoading.value = true;
  contextIssue.value = null;
  try {
    const response = await apiFetch<{
      data: NotifierContext;
      meta?: NotifierContextMeta;
    }>(`/api/v1/notifier/${row.id}/context`);
    if (
      contextRequests.isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    ) {
      context.value = response.data;
      contextMeta.value = response.meta ?? null;
      contextIssue.value = null;
    }
  } catch (cause) {
    if (
      contextRequests.isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    )
      contextIssue.value = classifyContextLoadError(cause);
  } finally {
    if (
      contextRequests.isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    )
      contextLoading.value = false;
  }
}
async function loadRecentThreads(kind: "user" | "team", force = false) {
  const row = props.selectedThread;
  if (!row) return;
  const items = kind === "user" ? userThreads : teamThreads;
  const loading = kind === "user" ? userThreadsLoading : teamThreadsLoading;
  const loaded = kind === "user" ? userThreadsLoaded : teamThreadsLoaded;
  const error = kind === "user" ? userThreadsError : teamThreadsError;
  if (!shouldLoadRecent(loaded.value, loading.value, force)) return;
  const requestID = recentRequests[kind].begin();
  loading.value = true;
  error.value = "";
  try {
    const response = await apiFetch<{ data: unknown }>(
      `/api/v1/notifier/${row.id}/recent-${kind}-threads?limit=10`,
    );
    if (
      recentRequests[kind].isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    ) {
      items.value = normalizeRecentThreads(response.data);
      loaded.value = true;
    }
  } catch (cause) {
    if (
      recentRequests[kind].isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    )
      error.value =
        cause instanceof Error ? cause.message : "Recent threads unavailable";
  } finally {
    if (
      recentRequests[kind].isCurrent(requestID) &&
      props.selectedThread?.id === row.id
    )
      loading.value = false;
  }
}
function toggleRecent(kind: "user" | "team") {
  const opened = kind === "user" ? userThreadsOpen : teamThreadsOpen;
  opened.value = !opened.value;
  if (opened.value) void loadRecentThreads(kind);
}
async function copyValue(key: string, value?: string | number) {
  if (value === undefined || value === null || value === "") return;
  if (await copyContextValue(String(value))) {
    copiedKey.value = key;
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = "";
    }, 1500);
  }
}
function openRelatedThread(row: RecentNotifierThread) {
  const local = props.rows.find((item) => item.id === row.id) ?? row;
  emit("selectThread", local);
}
async function refreshContextCenter() {
  context.value = null;
  contextMeta.value = null;
  userThreadsLoaded.value = false;
  teamThreadsLoaded.value = false;
  userThreads.value = [];
  teamThreads.value = [];
  await loadContext();
  if (userThreadsOpen.value) void loadRecentThreads("user", true);
  if (teamThreadsOpen.value) void loadRecentThreads("team", true);
}
defineExpose({ scrollElement, refreshContext: refreshContextCenter });
watch(
  [() => props.selectedThread?.id, () => props.section],
  ([id, section], previous) => {
    if (id !== previous?.[0]) {
      contextRequests.reset();
      recentRequests.user.reset();
      recentRequests.team.reset();
      context.value = null;
      contextMeta.value = null;
      contextLoading.value = false;
      contextIssue.value = null;
      userThreads.value = [];
      teamThreads.value = [];
      userThreadsLoading.value = false;
      teamThreadsLoading.value = false;
      userThreadsLoaded.value = false;
      teamThreadsLoaded.value = false;
      userThreadsError.value = "";
      teamThreadsError.value = "";
      userThreadsOpen.value = false;
      teamThreadsOpen.value = false;
      rootMessageExpanded.value = false;
    }
    if (id && section === "user" && !context.value && !contextLoading.value)
      void loadContext();
  },
  { immediate: true },
);
</script>

<template>
  <div
    class="conversation-layout"
    :class="{ 'is-resizing-sidebar': resizingSidebar }"
    :style="{ '--conversation-sidebar-width': `${sidebarWidth}px` }"
  >
    <aside class="conversation-list">
      <div class="conversation-list-header">
        <strong>Threads</strong><span>{{ total }}</span>
      </div>
      <div class="conversation-list-items">
        <Loading v-if="listLoading" />
        <template v-else>
          <div
            v-for="row in rows"
            :key="row.id"
            class="conversation-item"
            :class="{ active: selectedThread?.id === row.id }"
          >
            <button
              class="conversation-item-main"
              @click="emit('selectThread', row)"
            >
              <span class="conversation-item-heading">
                <strong dir="auto">{{ threadListModel(row).team }}</strong>
                <time
                  v-if="threadListModel(row).timestamp"
                  dir="ltr"
                >
                  {{ relative(threadListModel(row).timestamp) }}
                </time>
              </span>
              <small dir="auto">{{ threadListModel(row).sender }}</small>
              <p dir="auto">
                {{ threadListModel(row).preview }}
              </p>
            </button>
            <PrimeButton
              class="conversation-item-more"
              icon="pi pi-ellipsis-v"
              severity="secondary"
              text
              rounded
              size="small"
              :aria-label="`More options for ${row.sender_name || row.sender_username || 'thread'}`"
              aria-haspopup="menu"
              @click.stop="emit('threadActions', $event, row)"
            />
          </div>
          <div
            v-if="!rows.length"
            class="conversation-list-empty"
          >
            No threads are available on this page.
          </div>
        </template>
      </div>
      <Paginator
        class="conversation-list-paginator"
        :first="(page - 1) * perPage"
        :rows="perPage"
        :total-records="total"
        :rows-per-page-options="[25, 50, 100]"
        template="FirstPageLink PrevPageLink CurrentPageReport NextPageLink LastPageLink RowsPerPageDropdown"
        current-page-report-template="{first}–{last} of {totalRecords}"
        :always-show="true"
        @page="changePage"
      />
      <div
        class="conversation-list-resizer"
        role="separator"
        aria-label="Resize thread list"
        aria-orientation="vertical"
        :aria-valuenow="sidebarWidth"
        aria-valuemin="260"
        aria-valuemax="560"
        tabindex="0"
        @pointerdown="startSidebarResize"
        @keydown="resizeSidebarWithKeyboard"
      />
    </aside>
    <main class="conversation-panel">
      <template v-if="selectedThread">
        <header class="conversation-header">
          <div>
            <h2>
              {{ selectedThread.sender_name || selectedThread.sender_username }}
            </h2>
            <span>#{{ selectedThread.channel_name }}</span>
          </div>
          <div class="conversation-header-actions">
            <Tabs
              v-model:value="sectionModel"
              class="conversation-tabs"
            >
              <TabList>
                <PrimeTab value="all">
                  <i class="pi pi-comments" /><span>All</span>
                </PrimeTab>
                <PrimeTab value="notes">
                  <i class="pi pi-file-edit" /><span>Notes</span>
                </PrimeTab>
                <PrimeTab value="user">
                  <i class="pi pi-user" /><span>User Data</span>
                </PrimeTab>
                <PrimeTab value="history">
                  <i class="pi pi-history" /><span>History</span>
                </PrimeTab>
              </TabList>
            </Tabs>
          </div>
          <div
            v-if="section === 'all' || section === 'notes'"
            class="conversation-primary-actions"
          >
            <slot
              name="header-actions"
              :row="selectedThread"
            />
            <PrimeButton
              class="conversation-add-note"
              label="Add Note"
              icon="pi pi-file-edit"
              severity="secondary"
              outlined
              size="small"
              @click="emit('addNote', selectedThread)"
            />
          </div>
        </header>
        <div
          ref="scrollElement"
          class="conversation-section"
          @scroll.passive="emit('scroll')"
        >
          <template v-if="section === 'all'">
            <Loading v-if="conversationLoading || historyLoading" />
            <ErrorState
              v-else-if="conversationError"
              :message="conversationError"
              @retry="emit('retryConversation', selectedThread)"
            />
            <div
              v-else-if="timeline.length"
              class="conversation-messages conversation-timeline"
            >
              <template
                v-for="entry in conversationDisplay"
                :key="entry.id"
              >
                <div
                  v-if="entry.kind === 'date'"
                  class="conversation-date-separator"
                >
                  <time :datetime="new Date(entry.timestamp).toISOString()">{{
                    entry.label
                  }}</time>
                </div>
                <article
                  v-else-if="entry.item.kind === 'message'"
                  class="conversation-message"
                  :class="{
                    root: entry.item.is_root,
                    agent: entry.item.is_agent,
                  }"
                  :style="
                    entry.item.is_agent && entry.item.agent_color
                      ? { '--agent-color': entry.item.agent_color }
                      : undefined
                  "
                >
                  <div class="conversation-avatar">
                    {{ entry.item.author.charAt(0).toUpperCase() }}
                  </div>
                  <div class="conversation-bubble">
                    <strong
                      class="conversation-message-author"
                      dir="auto"
                    >{{
                      entry.item.author
                    }}</strong>
                    <p dir="auto">
                      {{ entry.item.text }}
                    </p>
                    <time
                      class="conversation-message-time"
                      dir="ltr"
                      :datetime="new Date(entry.item.timestamp).toISOString()"
                    >{{ formatShortTime(entry.item.timestamp) }}</time>
                  </div>
                </article>
                <NotifierNoteBubble
                  v-else-if="noteFromTimeline(entry.item)"
                  :note="noteFromTimeline(entry.item)!"
                  @actions="
                    ($event, note) =>
                      note.source && emit('noteActions', $event, note.source)
                  "
                />
              </template>
            </div>
            <div
              v-else
              class="conversation-empty"
            >
              <i class="pi pi-comments" />
              <h3>No activity</h3>
              <p>No messages or notes are available for this conversation.</p>
            </div>
          </template>
          <template v-else-if="section === 'notes'">
            <Loading v-if="historyLoading" />
            <ErrorState
              v-else-if="historyError"
              :message="historyError"
              @retry="emit('retryHistory', selectedThread)"
            />
            <div
              v-else-if="notesDisplay.length"
              class="conversation-notes conversation-note-list-unified"
            >
              <template
                v-for="entry in notesDisplay"
                :key="entry.id"
              >
                <div
                  v-if="entry.kind === 'date'"
                  class="conversation-date-separator"
                  role="separator"
                  :aria-label="entry.label"
                >
                  <time :datetime="new Date(entry.timestamp).toISOString()">{{
                    entry.label
                  }}</time>
                </div>
                <NotifierNoteBubble
                  v-else
                  :note="entry.note"
                  @actions="
                    ($event, note) =>
                      note.source && emit('noteActions', $event, note.source)
                  "
                />
              </template>
            </div>
            <div
              v-else
              class="conversation-empty"
            >
              <i class="pi pi-file-edit" />
              <h3>No notes</h3>
              <p>
                No internal comments or notes are available for this
                notification.
              </p>
            </div>
          </template>
          <section
            v-else-if="section === 'user'"
            class="context-center context-inspector"
          >
            <Loading v-if="contextLoading && !context" />
            <template v-if="contextData">
              <div
                v-if="contextIssue"
                class="context-load-banner"
                :class="`is-${contextIssue.kind}`"
                role="status"
              >
                <i
                  :class="
                    contextIssue.kind === 'restricted'
                      ? 'pi pi-lock'
                      : 'pi pi-exclamation-triangle'
                  "
                  aria-hidden="true"
                />
                <div>
                  <strong>{{
                    contextIssue.kind === "restricted"
                      ? "Detailed context restricted"
                      : "Limited context data"
                  }}</strong><span>{{ contextIssue.message }}</span>
                </div>
                <PrimeButton
                  v-if="contextIssue.retryable"
                  label="Retry"
                  icon="pi pi-refresh"
                  severity="secondary"
                  outlined
                  @click="loadContext"
                />
              </div>
              <div class="context-inspector-grid">
                <section
                  class="context-inspector-section context-inspector-tools"
                >
                  <div class="context-external-actions">
                    <PrimeButton
                      v-if="adminPanelURL"
                      as="a"
                      label="Admin Panel"
                      icon="pi pi-external-link"
                      :href="adminPanelURL"
                      target="_blank"
                      rel="noopener noreferrer"
                    />
                    <PrimeButton
                      v-else
                      label="Admin Panel"
                      icon="pi pi-external-link"
                      disabled
                    />
                    <PrimeButton
                      v-if="ticketsURL"
                      as="a"
                      label="Tickets"
                      icon="pi pi-ticket"
                      :href="ticketsURL"
                      target="_blank"
                      rel="noopener noreferrer"
                      severity="secondary"
                    />
                    <PrimeButton
                      v-else
                      label="Tickets"
                      icon="pi pi-ticket"
                      severity="secondary"
                      disabled
                    />
                  </div>
                </section>
                <section class="context-inspector-section context-inspector-details">
                  <p
                    class="context-root-message"
                    :class="{ expanded: rootMessageExpanded }"
                    dir="auto"
                  >
                    {{ contextData.thread.message || "No root message available" }}
                  </p>
                  <button
                    v-if="(contextData.thread.message?.length || 0) > 240"
                    class="context-show-more"
                    :aria-expanded="rootMessageExpanded"
                    @click="rootMessageExpanded = !rootMessageExpanded"
                  >
                    {{ rootMessageExpanded ? "Show less" : "Show more" }}
                  </button>
                  <dl class="context-inspector-list">
                    <div><dt>Team name</dt><dd>{{ displayValue(contextData.team?.name) }}</dd></div>
                    <div><dt>Display name</dt><dd>{{ displayValue(contextData.team?.display_name) }}</dd></div>
                    <div>
                      <dt>Panel email address</dt>
                      <dd>
                        <button
                          v-if="contextData.team?.panel_email"
                          class="context-copy-text"
                          type="button"
                          title="Copy panel email address"
                          @click="copyValue('panel-email', contextData.team.panel_email)"
                        >
                          <span>{{ contextData.team.panel_email }}</span>
                          <i :class="copiedKey === 'panel-email' ? 'pi pi-check' : 'pi pi-copy'" />
                        </button>
                        <span v-else>{{ displayValue(contextData.team?.panel_email) }}</span>
                      </dd>
                    </div>
                    <div>
                      <dt>Account ID</dt>
                      <dd>
                        <button
                          v-if="contextData.team?.account_id"
                          class="context-copy-text"
                          type="button"
                          title="Copy account ID"
                          @click="copyValue('account-id', contextData.team.account_id)"
                        >
                          <span>{{ contextData.team.account_id }}</span>
                          <i :class="copiedKey === 'account-id' ? 'pi pi-check' : 'pi pi-copy'" />
                        </button>
                        <span v-else>{{ displayValue(contextData.team?.account_id) }}</span>
                      </dd>
                    </div>
                    <div><dt>Default language</dt><dd>{{ displayValue(contextData.team?.default_locale) }}</dd></div>
                    <div><dt>Products</dt><dd>{{ contextData.team?.products?.map(product => product.name).join(" · ") || "No products assigned" }}</dd></div>
                    <div><dt>Description</dt><dd>{{ displayValue(contextData.team?.description) }}</dd></div>
                    <div><dt>Members</dt><dd>{{ displayValue(contextData.team?.members_count, "0") }}</dd></div>
                    <div><dt>Channels</dt><dd>{{ contextData.team?.channels?.map(channel => `#${channel.display_name || channel.name}`).join(" · ") || "No channels assigned" }}</dd></div>
                    <div><dt>Last seen</dt><dd>{{ formatDate(contextData.team?.last_seen_at) }}</dd></div>
                    <div>
                      <dt>Notification ID</dt>
                      <dd>
                        <button
                          class="context-copy-text"
                          type="button"
                          title="Copy notification ID"
                          aria-label="Copy notification ID"
                          @click="copyValue('notification', contextData.thread.notification_id)"
                        >
                          <span>{{ contextData.thread.notification_id }}</span>
                          <i :class="copiedKey === 'notification' ? 'pi pi-check' : 'pi pi-copy'" />
                        </button>
                      </dd>
                    </div>
                    <div>
                      <dt>Thread URL</dt>
                      <dd>
                        <button
                          v-if="contextData.thread.thread_url"
                          class="context-copy-text"
                          type="button"
                          title="Copy Mattermost thread URL"
                          aria-label="Copy Mattermost thread URL"
                          @click="copyValue('thread-url', contextData.thread.thread_url)"
                        >
                          <span>{{ contextData.thread.thread_url }}</span>
                          <i :class="copiedKey === 'thread-url' ? 'pi pi-check' : 'pi pi-copy'" />
                        </button>
                        <span v-else>{{ displayValue(contextData.thread.thread_url) }}</span>
                      </dd>
                    </div>
                    <template v-if="canViewUser">
                      <div><dt>User display name</dt><dd>{{ userDisplayName }}</dd></div>
                      <div><dt>Username</dt><dd>{{ displayValue(contextData.user?.username) }}</dd></div>
                      <div><dt>Email</dt><dd>{{ auth.canManage("catalog.users.manage") ? displayValue(contextData.user?.email) : contextData.user?.email ? "••••••••" : "Not available" }}</dd></div>
                    </template>
                    <template v-if="canViewTeam">
                      <div><dt>Current channel</dt><dd>#{{ contextData.channel?.display_name || contextData.channel?.name || "Not available" }}</dd></div>
                      <div><dt>Channel visibility / status</dt><dd>{{ [channelVisibilityLabel(contextData.channel?.visibility), contextData.channel?.is_active === undefined ? undefined : contextData.channel.is_active ? "Active" : "Inactive"].filter(Boolean).join(" / ") }}</dd></div>
                    </template>
                  </dl>
                </section>
              </div>
              <div class="context-accordions">
                <article
                  v-if="canViewUser"
                  class="context-accordion"
                  :class="{ open: userThreadsOpen }"
                >
                  <button
                    id="recent-user-threads-trigger"
                    class="context-accordion-trigger"
                    :aria-expanded="userThreadsOpen"
                    aria-controls="recent-user-threads-panel"
                    @click="toggleRecent('user')"
                  >
                    <span><i class="pi pi-user" /><strong>Last 10 user threads</strong><small>Recent conversations from this user</small></span>
                    <span><b>{{ userThreads.length || 0 }} items</b><i
                      :class="
                        userThreadsOpen
                          ? 'pi pi-chevron-up'
                          : 'pi pi-chevron-down'
                      "
                    /></span>
                  </button>
                  <div
                    v-if="userThreadsOpen"
                    id="recent-user-threads-panel"
                    class="context-accordion-panel"
                    role="region"
                    aria-labelledby="recent-user-threads-trigger"
                  >
                    <Loading v-if="userThreadsLoading" />
                    <ErrorState
                      v-else-if="userThreadsError"
                      :message="userThreadsError"
                      @retry="loadRecentThreads('user', true)"
                    />
                    <div
                      v-else-if="userThreads.length"
                      class="context-thread-list"
                    >
                      <article
                        v-for="row in userThreads"
                        :key="row.id"
                        :class="{
                          'context-thread-current':
                            row.id === selectedThread.id,
                        }"
                      >
                        <div class="context-thread-copy">
                          <div class="context-thread-title">
                            <strong dir="auto">{{ row.message }}</strong><Tag
                              v-if="row.id === selectedThread.id"
                              value="Current"
                              severity="success"
                            />
                          </div>
                          <span>{{
                            row.sender_name ||
                              row.sender_username ||
                              "Unknown sender"
                          }}
                            · {{ row.team_name || "Unknown team" }} · #{{
                              row.channel_name || "channel"
                            }}</span>
                          <div class="context-thread-facts">
                            <span>Assigned:
                              {{ row.assigned_to || "Waiting" }}</span><span>{{
                              [row.product, row.tag]
                                .filter(Boolean)
                                .join(" / ") || "Uncategorized"
                            }}</span><span>{{ row.comments_count || 0 }} comments</span>
                          </div>
                        </div>
                        <div class="context-thread-meta">
                          <Tag
                            :value="
                              row.workflow_status ||
                                (row.is_incident ? 'incident' : 'active')
                            "
                            severity="info"
                          /><Tag
                            v-if="row.is_incident"
                            value="Incident"
                            severity="danger"
                          /><Tag
                            v-if="row.is_archived"
                            value="Archived"
                            severity="secondary"
                          /><Tag
                            :value="
                              row.is_read
                                ? 'Read'
                                : `${row.new_messages_count || 0} new`
                            "
                            :severity="row.is_read ? 'secondary' : 'warn'"
                          /><time>{{
                            relative(
                              row.last_message_at ||
                                row.updated_at ||
                                row.posted_at,
                            )
                          }}</time><PrimeButton
                            label="Open"
                            icon="pi pi-comment"
                            size="small"
                            text
                            @click="openRelatedThread(row)"
                          /><PrimeButton
                            v-if="row.thread_url"
                            as="a"
                            icon="pi pi-external-link"
                            size="small"
                            text
                            :href="row.thread_url"
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label="Open Mattermost thread"
                          />
                        </div>
                      </article>
                    </div>
                    <div
                      v-else
                      class="context-inline-empty"
                    >
                      No recent user threads were found.
                    </div>
                  </div>
                </article>
                <article
                  v-else
                  class="context-card context-restricted context-recent-restricted"
                >
                  <i class="pi pi-lock" />
                  <h4>Recent user threads restricted</h4>
                  <p>
                    User catalog permission is required for this activity list.
                  </p>
                </article>
                <article
                  v-if="canViewTeam"
                  class="context-accordion"
                  :class="{ open: teamThreadsOpen }"
                >
                  <button
                    id="recent-team-threads-trigger"
                    class="context-accordion-trigger"
                    :aria-expanded="teamThreadsOpen"
                    aria-controls="recent-team-threads-panel"
                    @click="toggleRecent('team')"
                  >
                    <span><i class="pi pi-users" /><strong>Last 10 team threads</strong><small>Latest conversations from this team</small></span>
                    <span><b>{{ teamThreads.length || 0 }} items</b><i
                      :class="
                        teamThreadsOpen
                          ? 'pi pi-chevron-up'
                          : 'pi pi-chevron-down'
                      "
                    /></span>
                  </button>
                  <div
                    v-if="teamThreadsOpen"
                    id="recent-team-threads-panel"
                    class="context-accordion-panel"
                    role="region"
                    aria-labelledby="recent-team-threads-trigger"
                  >
                    <Loading v-if="teamThreadsLoading" />
                    <ErrorState
                      v-else-if="teamThreadsError"
                      :message="teamThreadsError"
                      @retry="loadRecentThreads('team', true)"
                    />
                    <div
                      v-else-if="teamThreads.length"
                      class="context-thread-list"
                    >
                      <article
                        v-for="row in teamThreads"
                        :key="row.id"
                        :class="{
                          'context-thread-current':
                            row.id === selectedThread.id,
                        }"
                      >
                        <div class="context-thread-copy">
                          <div class="context-thread-title">
                            <strong>{{
                              row.sender_name ||
                                row.sender_username ||
                                "Unknown sender"
                            }}</strong><Tag
                              v-if="row.id === selectedThread.id"
                              value="Current"
                              severity="success"
                            />
                          </div>
                          <p dir="auto">
                            {{ row.message }}
                          </p>
                          <span>{{ row.team_name || "Unknown team" }} · #{{
                            row.channel_name || "channel"
                          }}</span>
                          <div class="context-thread-facts">
                            <span>Assigned:
                              {{ row.assigned_to || "Waiting" }}</span><span>{{
                              [row.product, row.tag]
                                .filter(Boolean)
                                .join(" / ") || "Uncategorized"
                            }}</span><span>{{ row.comments_count || 0 }} comments</span>
                          </div>
                        </div>
                        <div class="context-thread-meta">
                          <Tag
                            :value="
                              row.workflow_status ||
                                (row.is_incident ? 'incident' : 'active')
                            "
                            severity="info"
                          /><Tag
                            v-if="row.is_incident"
                            value="Incident"
                            severity="danger"
                          /><Tag
                            v-if="row.is_archived"
                            value="Archived"
                            severity="secondary"
                          /><Tag
                            :value="
                              row.is_read
                                ? 'Read'
                                : `${row.new_messages_count || 0} new`
                            "
                            :severity="row.is_read ? 'secondary' : 'warn'"
                          /><time>{{
                            relative(
                              row.last_message_at ||
                                row.updated_at ||
                                row.posted_at,
                            )
                          }}</time><PrimeButton
                            label="Open"
                            icon="pi pi-comment"
                            size="small"
                            text
                            @click="openRelatedThread(row)"
                          /><PrimeButton
                            v-if="row.thread_url"
                            as="a"
                            icon="pi pi-external-link"
                            size="small"
                            text
                            :href="row.thread_url"
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label="Open Mattermost thread"
                          />
                        </div>
                      </article>
                    </div>
                    <div
                      v-else
                      class="context-inline-empty"
                    >
                      No recent team threads were found.
                    </div>
                  </div>
                </article>
                <article
                  v-else
                  class="context-card context-restricted context-recent-restricted"
                >
                  <i class="pi pi-lock" />
                  <h4>Recent team threads restricted</h4>
                  <p>
                    Team catalog permission is required for this activity list.
                  </p>
                </article>
              </div>
            </template>
          </section>
          <template v-else>
            <Loading v-if="historyLoading" />
            <ErrorState
              v-else-if="historyError"
              :message="historyError"
              @retry="emit('retryHistory', selectedThread)"
            />
            <section
              v-else-if="auditTimeline.length"
              class="conversation-history-shell"
            >
              <header class="conversation-history-summary">
                <div>
                  <i
                    class="pi pi-history"
                    aria-hidden="true"
                  />
                  <h3>History</h3>
                </div>
                <p>
                  <strong>{{ auditSummary.events }}</strong> events
                  <span aria-hidden="true">·</span>
                  <strong>{{ auditSummary.actors }}</strong> contributors
                  <template v-if="auditSummary.latest">
                    <span aria-hidden="true">·</span>
                    Latest: {{ auditSummary.latest.title }}
                  </template>
                </p>
              </header>

              <div class="conversation-history-list">
                <article
                  v-for="event in auditTimeline"
                  :key="event.id"
                  class="conversation-history-entry"
                  :class="`conversation-history-entry--${event.tone}`"
                >
                  <time
                    class="conversation-history-date"
                    :datetime="event.timestamp"
                    dir="ltr"
                  >
                    <span>{{
                      new Date(event.timestamp).toLocaleDateString(undefined, {
                        month: "short",
                        day: "numeric",
                        year: "numeric",
                      })
                    }}</span>
                    <strong>{{
                      new Date(event.timestamp).toLocaleTimeString(undefined, {
                        hour: "2-digit",
                        minute: "2-digit",
                      })
                    }}</strong>
                  </time>
                  <div
                    class="conversation-history-marker"
                    aria-hidden="true"
                  >
                    <span><i :class="event.icon" /></span>
                  </div>
                  <div class="conversation-history-content">
                    <header>
                      <div class="conversation-history-heading">
                        <strong>{{ event.title }}</strong>
                        <span
                          v-if="event.edited"
                          class="conversation-note-edited"
                        >Edited</span>
                      </div>
                      <PrimeButton
                        v-if="
                          event.source &&
                            (event.source.can_edit || event.source.can_delete)
                        "
                        icon="pi pi-ellipsis-v"
                        severity="secondary"
                        text
                        rounded
                        size="small"
                        :aria-label="`Actions for ${event.title}`"
                        aria-haspopup="menu"
                        @click="emit('noteActions', $event, event.source)"
                      />
                    </header>
                    <div class="conversation-history-meta">
                      <span class="conversation-history-event-type">{{
                        event.action.replaceAll("_", " ")
                      }}</span>
                      <span
                        v-if="event.actor"
                        class="conversation-history-actor"
                        dir="auto"
                      >
                        <i
                          class="pi pi-user"
                          aria-hidden="true"
                        />
                        {{ event.actor }}
                      </span>
                    </div>
                    <p
                      v-if="event.detail"
                      dir="auto"
                      class="conversation-history-detail"
                    >
                      {{ event.detail }}
                    </p>
                    <div
                      v-if="event.note"
                      dir="auto"
                      class="conversation-history-note"
                    >
                      <i
                        class="pi pi-quote-left"
                        aria-hidden="true"
                      />
                      <p>{{ event.note }}</p>
                    </div>
                  </div>
                </article>
              </div>
            </section>
            <div
              v-else
              class="conversation-empty conversation-history-empty"
            >
              <span class="conversation-empty-icon"><i class="pi pi-history" /></span>
              <h3>No activity recorded yet</h3>
              <p>
                Assignments, notes, status changes, and archive activity will
                appear here.
              </p>
            </div>
          </template>
        </div>
      </template>
      <div
        v-else
        class="conversation-empty"
      >
        <h3>Threads</h3>
        <p>Select a thread to show the conversation</p>
      </div>
    </main>
  </div>
</template>
