<script setup lang="ts">
import { computed } from "vue";
import Checkbox from "primevue/checkbox";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import PrimeButton from "primevue/button";
import Select from "primevue/select";
import Tag from "primevue/tag";
import type {
  NotifierAgent,
  NotifierProduct,
  NotifierRow,
  NotifierVisibleColumns,
} from "../notifier/types";

const props = withDefaults(
  defineProps<{
    rows: NotifierRow[];
    selected: Set<number>;
    stateKey: string;
    columns?: NotifierVisibleColumns;
    editable?: boolean;
    productEditable?: boolean;
    agents?: NotifierAgent[];
    products?: NotifierProduct[];
    actionsWidth?: string;
    showThreadState?: boolean;
  }>(),
  {
    columns: () => ({
      message: true,
      acknowledged: true,
      assigned: true,
      product: true,
    }),
    editable: true,
    productEditable: false,
    agents: () => [],
    products: () => [],
    actionsWidth: "13rem",
    showThreadState: false,
  },
);

const emit = defineEmits<{
  toggle: [id: number];
  toggleAll: [];
  updateCell: [row: NotifierRow, payload: Record<string, unknown>];
  selectProduct: [row: NotifierRow, productID?: number];
  selectTag: [row: NotifierRow, tagID?: number];
  loadAgents: [];
  loadProducts: [];
  assignMe: [row: NotifierRow];
  markRead: [row: NotifierRow];
  conversation: [row: NotifierRow];
  more: [event: MouseEvent, row: NotifierRow];
}>();

const allSelected = computed(
  () => props.rows.length > 0 && props.selected.size === props.rows.length,
);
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
function threadState(row: NotifierRow) {
  if (row.is_archived)
    return { label: "Archived", severity: "secondary" as const };
  if (row.workflow_status === "waiting")
    return { label: "Waiting", severity: "warn" as const };
  if (row.workflow_status === "incident" || row.is_incident)
    return { label: "Incident", severity: "danger" as const };
  return { label: "Active", severity: "success" as const };
}
</script>

<template>
  <div class="notifier-table-wrap">
    <DataTable
      :value="rows"
      data-key="id"
      class="notifier-edit-table"
      striped-rows
      scrollable
      resizable-columns
      column-resize-mode="expand"
      state-storage="local"
      :state-key="stateKey"
      :table-style="{ width: '100%', tableLayout: 'fixed' }"
    >
      <Column
        header=""
        class="notifier-col-select"
        style="width: 2.5rem; min-width: 2.5rem; max-width: 2.5rem"
      >
        <template #header>
          <Checkbox
            :model-value="allSelected"
            binary
            :indeterminate="selected.size > 0 && !allSelected"
            @update:model-value="emit('toggleAll')"
          />
        </template>
        <template #body="{ data }">
          <Checkbox
            :model-value="selected.has(data.id)"
            binary
            @update:model-value="emit('toggle', data.id)"
          />
        </template>
      </Column>
      <Column
        header="Sender"
        class="notifier-col-sender"
        style="width: 10rem; min-width: 8rem"
      >
        <template #body="{ data }">
          <strong>{{ data.sender_name || data.sender_username || "—" }}</strong
          ><small>{{ data.team_name || "—" }}</small>
        </template>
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
      <Column
        header="New"
        class="notifier-col-new"
        style="width: 4rem; min-width: 4rem"
      >
        <template #body="{ data }">
          <span
            class="new-count"
            :class="{
              'new-count--active': Number(data.new_messages_count) > 0,
            }"
            >{{ Number(data.new_messages_count) > 0 ? data.new_messages_count : "—" }}</span
          >
        </template>
      </Column>
      <Column
        header="Channel"
        class="notifier-col-channel"
        style="width: 10rem; min-width: 8rem"
      >
        <template #body="{ data }">
          <span class="channel-hash">#</span>
          {{ data.channel_name || "—" }}
        </template>
      </Column>
      <Column
        header="Time"
        class="notifier-col-time"
        style="width: 6rem; min-width: 5rem"
      >
        <template #body="{ data }">{{ relative(data.posted_at) }}</template>
      </Column>
      <Column
        v-if="editable || showThreadState"
        :header="showThreadState ? 'Thread state' : 'Status'"
        class="notifier-col-status"
        style="width: 8rem; min-width: 7rem"
      >
        <template #body="{ data }">
          <Tag
            v-if="showThreadState"
            :value="threadState(data).label"
            :severity="threadState(data).severity"
          />
          <Select
            v-else
            :model-value="
              data.workflow_status || (data.is_incident ? 'incident' : 'active')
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
              (value) => emit('updateCell', data, { status: value })
            "
          />
        </template>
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
      >
        <template #body="{ data }">
          <Select
            v-if="editable"
            :model-value="data.assigned_to_agent_id"
            :options="agents"
            option-label="name"
            option-value="id"
            show-clear
            placeholder="Waiting"
            class="notifier-cell-select"
            @show="emit('loadAgents')"
            @update:model-value="
              (value) =>
                emit('updateCell', data, { assigned_to_agent_id: value ?? 0 })
            "
          />
          <template v-else
            ><strong>{{ data.assigned_to || "—" }}</strong
            ><small>{{ relative(data.assigned_at) }}</small></template
          >
        </template>
      </Column>
      <Column
        v-if="columns.product"
        header="Product / Tag"
        class="notifier-col-product"
        style="width: 10rem"
      >
        <template #body="{ data }">
          <div v-if="editable || productEditable" class="notifier-product-edit">
            <Select
              :model-value="data.product_id"
              :options="products"
              option-label="name"
              option-value="id"
              placeholder="Product"
              @show="emit('loadProducts')"
              @update:model-value="
                (value) => emit('selectProduct', data, value)
              "
            />
            <Select
              :model-value="data.tag_id"
              :options="
                (
                  products.find((product) => product.id === data.product_id)
                    ?.tags ?? []
                ).filter((tag) => tag.is_active)
              "
              option-label="name"
              option-value="id"
              placeholder="Tag"
              :disabled="!data.product_id"
              @update:model-value="(value) => emit('selectTag', data, value)"
            />
          </div>
          <template v-else
            ><span v-if="data.product" class="product-badge">{{
              data.product
            }}</span
            ><small>{{ data.tag || "—" }}</small></template
          >
        </template>
      </Column>
      <Column
        header="Actions"
        class="notifier-col-actions"
        :style="`width:${actionsWidth};min-width:${actionsWidth}`"
      >
        <template #body="{ data }">
          <slot name="actions" :row="data">
            <div class="notifier-primary-actions">
              <PrimeButton
                class="action-assign"
                icon="pi pi-user-plus"
                size="small"
                rounded
                aria-label="Assign to Me"
                v-tooltip.top="'Assign to Me'"
                @click="emit('assignMe', data)"
              />
              <PrimeButton
                class="action-acknowledge"
                icon="pi pi-check-circle"
                size="small"
                rounded
                aria-label="Read"
                v-tooltip.top="'Read'"
                :disabled="data.is_read && !data.new_messages_count"
                @click="emit('markRead', data)"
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
                @click="emit('conversation', data)"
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
                  @click="emit('more', $event, data)"
                />
              </div>
            </div>
          </slot>
        </template>
      </Column>
    </DataTable>
  </div>
</template>
