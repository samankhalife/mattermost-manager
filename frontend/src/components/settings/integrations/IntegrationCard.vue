<script setup lang="ts">
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import ToggleSwitch from "primevue/toggleswitch";
import type { ExternalIntegration, IntegrationStatus } from "./types";

const props = defineProps<{
  value: ExternalIntegration;
  busy?: boolean;
  testing?: boolean;
}>();
const emit = defineEmits<{
  edit: [value: ExternalIntegration];
  test: [value: ExternalIntegration];
  toggle: [value: ExternalIntegration, enabled: boolean];
  remove: [value: ExternalIntegration];
}>();

function providerLabel() {
  if (props.value.provider === "jira_data_center") return "Jira Data Center / Self-hosted";
  if (props.value.provider === "jira_cloud") return "Jira Cloud";
  return "Organizational Mattermost";
}
function severity(status: IntegrationStatus) {
  if (status === "connected") return "success";
  if (status === "degraded") return "warn";
  if (status === "failed") return "danger";
  return "secondary";
}
function date(value?: string) {
  if (!value) return "Never";
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? "Never" : parsed.toLocaleString();
}
</script>

<template>
  <article class="integration-card">
    <header>
      <span
        class="integration-provider-icon"
        :style="{ color: value.configuration.color }"
      >
        <i :class="value.configuration.icon || 'pi pi-link'" />
      </span>
      <div>
        <span class="eyebrow">{{ providerLabel() }}</span>
        <h2>{{ value.name }}</h2>
        <a
          :href="value.public_url || value.base_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          {{ value.base_url }}
        </a>
      </div>
      <Tag
        :value="value.status"
        :severity="severity(value.status)"
      />
    </header>
    <dl>
      <div>
        <dt>Credentials</dt>
        <dd>
          <Tag
            :value="value.credentials_configured ? `Configured ${value.credential_hint || ''}` : 'Missing'"
            :severity="value.credentials_configured ? 'success' : 'danger'"
          />
        </dd>
      </div>
      <div>
        <dt>Last connection test</dt>
        <dd>{{ date(value.last_tested_at) }}</dd>
      </div>
      <div>
        <dt>Last successful activity</dt>
        <dd>{{ date(value.last_success_at) }}</dd>
      </div>
      <div>
        <dt>Capabilities</dt>
        <dd class="integration-capability-tags">
          <Tag
            v-if="value.configuration.preview_enabled"
            value="Link preview"
            severity="info"
          />
          <Tag
            v-if="value.configuration.receive_updates"
            value="Updates"
            severity="info"
          />
          <span v-if="!value.configuration.preview_enabled && !value.configuration.receive_updates">None enabled</span>
        </dd>
      </div>
    </dl>
    <p
      v-if="value.last_error_message"
      class="integration-card-error"
    >
      <i class="pi pi-exclamation-triangle" /> {{ value.last_error_message }}
    </p>
    <footer>
      <label class="integration-enabled-toggle">
        <ToggleSwitch
          :model-value="value.enabled"
          :disabled="busy"
          @update:model-value="emit('toggle', value, Boolean($event))"
        />
        {{ value.enabled ? "Enabled" : "Disabled" }}
      </label>
      <div>
        <PrimeButton
          label="Test"
          icon="pi pi-bolt"
          severity="secondary"
          outlined
          :loading="testing"
          :disabled="busy"
          @click="emit('test', value)"
        />
        <PrimeButton
          label="Edit"
          icon="pi pi-pencil"
          severity="secondary"
          outlined
          :disabled="busy"
          @click="emit('edit', value)"
        />
        <PrimeButton
          label="Delete"
          icon="pi pi-trash"
          severity="danger"
          text
          :disabled="busy"
          @click="emit('remove', value)"
        />
      </div>
    </footer>
  </article>
</template>

<style scoped>
.integration-card { display:grid;gap:18px;padding:18px;border:1px solid var(--border);border-radius:14px;background:var(--surface);box-shadow:var(--shadow) }
.integration-card header { display:grid;grid-template-columns:auto minmax(0,1fr) auto;align-items:start;gap:12px }
.integration-card h2 { margin:3px 0 5px }
.integration-card a { color:var(--muted);overflow-wrap:anywhere }
.integration-provider-icon { display:grid;place-items:center;width:42px;height:42px;border-radius:12px;background:var(--surface-2);font-size:1.15rem }
.integration-card dl { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;margin:0 }
.integration-card dl>div { display:grid;gap:6px;padding:12px;border:1px solid var(--border);border-radius:10px;background:var(--surface-2) }
.integration-card dt { color:var(--muted);font-size:.78rem }
.integration-card dd { margin:0 }
.integration-capability-tags { display:flex;gap:6px;flex-wrap:wrap }
.integration-card-error { margin:0;padding:10px 12px;border-radius:9px;background:color-mix(in srgb,var(--danger) 10%,transparent);color:var(--danger) }
.integration-card footer { display:flex;align-items:center;justify-content:space-between;gap:12px }
.integration-card footer>div,.integration-enabled-toggle { display:flex;align-items:center;gap:8px }
@media(max-width:640px) {
  .integration-card header { grid-template-columns:auto minmax(0,1fr) }
  .integration-card header>.p-tag { grid-column:1/-1;justify-self:start }
  .integration-card dl { grid-template-columns:1fr }
  .integration-card footer { align-items:stretch;flex-direction:column }
  .integration-card footer>div { flex-wrap:wrap }
}
</style>
