<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import PanelMenu from "primevue/panelmenu";
import Menu from "primevue/menu";
import Drawer from "primevue/drawer";
import PrimeButton from "primevue/button";
import type { MenuItem } from "primevue/menuitem";
import ChartBar from "@primeicons/vue/chart-bar";
import NavIcon from "../components/NavIcon.vue";
import ProfileMenu from "../components/ProfileMenu.vue";
import { label } from "../ui";
import { useAuthStore } from "../auth/store";
import { useNotifierRuntimeStore } from "../notifier/runtime";

const sidebarCollapsed = ref(
  localStorage.getItem("mattermost-manager.nav-collapsed") === "true",
);
const mobileOpen = ref(false);
const expandedKeys = ref<Record<string, boolean>>(
  Object.fromEntries(
    JSON.parse(
      localStorage.getItem("mattermost-manager.nav-open-groups") ||
        '["catalog"]',
    ).map((key: string) => [key, true]),
  ),
);
const flyout = ref<InstanceType<typeof Menu> | null>(null);
const flyoutItems = ref<MenuItem[]>([]);
const route = useRoute();
const router = useRouter();
const auth = useAuthStore();
const notifier = useNotifierRuntimeStore();
const armSound = () => {
  void notifier.armSound();
};

onMounted(() => {
  notifier.start();
  window.addEventListener("pointerdown", armSound);
  window.addEventListener("keydown", armSound);
});
onBeforeUnmount(() => {
  window.removeEventListener("pointerdown", armSound);
  window.removeEventListener("keydown", armSound);
  notifier.stop();
});
watch(
  () => auth.isAuthenticated,
  (authenticated) => {
    if (authenticated) notifier.start();
    else notifier.stop();
  },
);

const groups = computed(() =>
  [
    {
      key: "operations",
      label: "operations",
      icon: "operations",
      links: [
        {
          to: "/notifier",
          label: "notifications",
          permission: "operations.notifier.view",
        },
        {
          to: "/archived",
          label: "archived",
          permission: "operations.archived.view",
        },
        {
          to: "/advanced-search",
          label: "advancedSearch",
          permission: "operations.advanced-search.view",
        },
      ],
    },
    {
      key: "broadcasts",
      label: "broadcasts",
      icon: "broadcasts",
      links: [
        {
          to: "/broadcasts/general",
          label: "broadcastGeneral",
          permission: "broadcasts.broadcasts.view",
        },
        {
          to: "/broadcasts/incident",
          label: "broadcastIncident",
          permission: "broadcasts.broadcasts.view",
        },
      ],
    },
    {
      key: "conversation-surveys",
      label: "conversationSurveys",
      icon: "conversation-surveys",
      links: [
        {
          to: "/surveys/conversation/responses",
          label: "surveyResponses",
          permission: "surveys.responses.view",
        },
        {
          to: "/surveys/conversation/templates",
          label: "surveyTemplates",
          permission: "surveys.templates.manage",
        },
        {
          to: "/surveys/conversation/settings",
          label: "surveySettings",
          permissions: ["surveys.settings.view", "surveys.settings.manage"],
        },
      ],
    },
    {
      key: "campaign-surveys",
      label: "campaignSurveys",
      icon: "campaign-surveys",
      links: [
        {
          to: "/surveys/campaigns",
          label: "surveyCampaigns",
          permission: "surveys.view",
        },
        {
          to: "/surveys/campaigns/templates",
          label: "surveyTemplates",
          permission: "surveys.templates.manage",
        },
        {
          to: "/surveys/campaigns/responses",
          label: "surveyResponses",
          permission: "surveys.responses.view",
        },
        {
          to: "/surveys/campaigns/schedules",
          label: "surveySchedules",
          permission: "surveys.campaigns.manage",
        },
        {
          to: "/surveys/campaigns/settings",
          label: "surveySettings",
          permissions: ["surveys.settings.view", "surveys.settings.manage"],
        },
      ],
    },
    {
      key: "analytics",
      label: "analytics",
      icon: ChartBar,
      links: [
        {
          to: "/analytics/overview",
          label: "analyticsOverview",
          permission: "analytics.overview.view",
        },
        {
          to: "/analytics/performance",
          label: "analyticsPerformance",
          permission: "analytics.performance.view",
        },
        {
          to: "/analytics/settings",
          label: "analyticsSettings",
          permissions: ["analytics.settings.view", "analytics.manage"],
        },
      ],
    },
    {
      key: "knowledge",
      label: "knowledge",
      icon: "knowledge",
      links: [
        {
          to: "/knowledge-base",
          label: "knowledgeBase",
          permission: "knowledge.knowledge-base.view",
        },
      ],
    },
    {
      key: "catalog",
      label: "catalog",
      icon: "catalog",
      links: [
        { to: "/users", label: "users", permission: "catalog.users.view" },
        { to: "/agents", label: "agents", permission: "catalog.agents.view" },
        { to: "/teams", label: "teams", permission: "catalog.teams.view" },
        {
          to: "/channels",
          label: "channels",
          permission: "catalog.channels.view",
        },
        {
          to: "/channels/ingestion",
          label: "notifierIngestion",
          permission: "catalog.channels.view",
        },
        { to: "/roles", label: "roles", permission: "catalog.roles.view" },
        {
          to: "/permissions",
          label: "permissions",
          permission: "catalog.permissions.view",
        },
        {
          to: "/products",
          label: "products",
          permission: "catalog.products.view",
        },
      ],
    },
    {
      key: "settings",
      label: "settings",
      icon: "settings",
      links: [
        {
          to: "/settings/mattermost",
          label: "settingsMattermost",
          permissions: ["settings.mattermost.view", "broadcasts.settings.view"],
        },
        {
          to: "/settings/integrations",
          label: "settingsIntegrations",
          permission: "settings.integrations.view",
        },
        {
          to: "/settings/realtime-ingestion",
          label: "settingsRealtime",
          permissions: [
            "settings.realtime-ingestion.view",
            "broadcasts.settings.view",
          ],
        },
        {
          to: "/settings/system-health",
          label: "settingsHealth",
          permissions: [
            "settings.system-health.view",
            "broadcasts.settings.view",
          ],
        },
      ],
    },
  ]
    .map((group) => ({
      ...group,
      links: group.links.filter((link) =>
        "permissions" in link && Array.isArray(link.permissions)
          ? link.permissions.some((permission: string) =>
              auth.canView(permission),
            )
          : "permission" in link && typeof link.permission === "string"
            ? auth.canView(link.permission)
            : false,
      ),
    }))
    .filter((group) => group.links.length),
);

const menuModel = computed(() => [
  { key: "dashboard", label: "Dashboard", icon: "dashboard", route: "/" },
  ...groups.value.map((group) => ({
    key: group.key,
    label: label(group.label),
    icon: typeof group.icon === "string" ? group.icon : undefined,
    iconComponent: typeof group.icon === "string" ? undefined : group.icon,
    items: group.links.map((link) => ({
      key: link.to,
      label: label(link.label),
      route: link.to,
    })),
  })),
]);
function navigate(path: string) {
  mobileOpen.value = false;
  void router.push(path);
}
function showFlyout(event: MouseEvent, group: (typeof groups.value)[number]) {
  flyoutItems.value = group.links.map((link) => ({
    label: label(link.label),
    command: () => navigate(link.to),
  }));
  flyout.value?.toggle(event);
}
function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value;
}
watch(sidebarCollapsed, (value) =>
  localStorage.setItem("mattermost-manager.nav-collapsed", String(value)),
);
watch(
  expandedKeys,
  (value) =>
    localStorage.setItem(
      "mattermost-manager.nav-open-groups",
      JSON.stringify(Object.keys(value).filter((key) => value[key])),
    ),
  { deep: true },
);
</script>

<template>
  <div class="app-layout" :class="{ 'nav-collapsed': sidebarCollapsed }">
    <header class="topbar">
      <div class="topbar__brand">
        <PrimeButton
          class="menu-button"
          icon="pi pi-bars"
          severity="secondary"
          text
          @click="mobileOpen = true"
        />
        <strong>Mattermost Manager</strong>
      </div>
      <ProfileMenu />
    </header>
    <aside class="sidebar prime-sidebar">
      <PanelMenu
        v-if="!sidebarCollapsed"
        v-model:expanded-keys="expandedKeys"
        :model="menuModel"
        multiple
        class="prime-nav-panel"
      >
        <template #item="{ item, props, hasSubmenu }">
          <button
            v-if="hasSubmenu"
            v-bind="props.action"
            class="prime-nav-item"
          >
            <component
              :is="item.iconComponent"
              v-if="item.iconComponent"
              class="nav-icon"
              aria-hidden="true"
            />
            <NavIcon v-else :name="String(item.icon)" /><span>{{
              item.label
            }}</span
            ><i class="pi pi-angle-right prime-nav-chevron" />
          </button>
          <RouterLink
            v-else
            v-bind="props.action"
            :to="String(item.route)"
            class="prime-nav-item"
            :class="{ active: route.path === item.route }"
          >
            <component
              :is="item.icon"
              v-if="item.icon && typeof item.icon !== 'string'"
              class="nav-icon"
              aria-hidden="true"
            />
            <NavIcon v-else-if="item.icon" :name="String(item.icon)" /><span>{{
              item.label
            }}</span>
          </RouterLink>
        </template>
      </PanelMenu>
      <nav v-else class="prime-nav-rail" aria-label="Collapsed navigation">
        <PrimeButton
          severity="secondary"
          text
          rounded
          title="Dashboard"
          @click="navigate('/')"
        >
          <NavIcon name="dashboard" />
        </PrimeButton>
        <PrimeButton
          v-for="group in groups"
          :key="group.key"
          severity="secondary"
          text
          rounded
          :title="label(group.label)"
          @click="showFlyout($event, group)"
        >
          <component
            :is="group.icon"
            v-if="typeof group.icon !== 'string'"
            class="nav-icon"
            aria-hidden="true"
          />
          <NavIcon v-else :name="group.icon" />
        </PrimeButton>
      </nav>
      <Menu
        ref="flyout"
        :model="flyoutItems"
        popup
        append-to="body"
        class="prime-nav-flyout"
      />
      <PrimeButton
        class="sidebar-collapse"
        severity="secondary"
        outlined
        :aria-label="
          sidebarCollapsed ? 'Expand navigation' : 'Collapse navigation'
        "
        @click="toggleSidebar"
      >
        <svg
          v-if="sidebarCollapsed"
          class="sidebar-layout-icon"
          viewBox="0 0 24 24"
          aria-hidden="true"
        >
          <rect x="3" y="4" width="18" height="16" rx="3" />
          <path d="M9 4v16" />
          <path d="m14 9 3 3-3 3" />
        </svg>
        <template v-else
          ><i class="pi pi-angle-left" /><span
            >Collapse navigation</span
          ></template
        >
      </PrimeButton>
    </aside>
    <Drawer
      v-model:visible="mobileOpen"
      header="Mattermost Manager"
      position="left"
      class="prime-mobile-drawer"
    >
      <PanelMenu
        v-model:expanded-keys="expandedKeys"
        :model="menuModel"
        multiple
        class="prime-nav-panel"
      >
        <template #item="{ item, props, hasSubmenu }"
          ><button
            v-if="hasSubmenu"
            v-bind="props.action"
            class="prime-nav-item"
          >
            <component
              :is="item.iconComponent"
              v-if="item.iconComponent"
              class="nav-icon"
              aria-hidden="true"
            />
            <NavIcon v-else :name="String(item.icon)" /><span>{{
              item.label
            }}</span
            ><i class="pi pi-angle-right prime-nav-chevron" /></button
          ><button
            v-else
            v-bind="props.action"
            class="prime-nav-item"
            :class="{ active: route.path === item.route }"
            @click="navigate(String(item.route))"
          >
            <NavIcon v-if="item.icon" :name="String(item.icon)" /><span>{{
              item.label
            }}</span>
          </button></template
        >
      </PanelMenu>
    </Drawer>
    <main class="content">
      <slot />
    </main>
  </div>
</template>
