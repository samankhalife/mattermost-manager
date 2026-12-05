import {
  createRouter,
  createWebHistory,
  type RouteLocationRaw,
  type RouteRecordRaw,
} from "vue-router";
import { useAuthStore } from "./auth/store";
import DashboardView from "./views/dashboard/DashboardView.vue";
import NotifierIngestionView from "./views/administration/NotifierIngestionView.vue";
import IncidentListView from "./views/broadcasts/incidents/IncidentListView.vue";
import IncidentDetailView from "./views/broadcasts/incidents/IncidentDetailView.vue";
import BroadcastIncidentView from "./views/BroadcastIncidentView.vue";
import LoginView from "./views/auth/LoginView.vue";
import ProfileView from "./views/auth/ProfileView.vue";
import AnalyticsOverviewView from "./views/analytics/AnalyticsOverviewView.vue";
import AnalyticsPerformanceView from "./views/analytics/AnalyticsPerformanceView.vue";
import BroadcastsView from "./views/broadcasts/GeneralBroadcastsView.vue";
import NotificationsView from "./views/operations/NotificationsView.vue";
import ChannelsView from "./views/administration/ChannelsView.vue";
import UsersView from "./views/administration/UsersView.vue";
import TeamsView from "./views/administration/TeamsView.vue";
import ProductsView from "./views/administration/ProductsView.vue";
import TagsView from "./views/administration/RolesView.vue";
import PermissionsView from "./views/administration/PermissionsView.vue";
import AgentsView from "./views/administration/AgentsView.vue";
import KnowledgeBaseView from "./views/knowledge/KnowledgeBaseView.vue";
import ArchivedView from "./views/operations/ArchivedView.vue";
import AdvancedSearchView from "./views/operations/AdvancedSearchView.vue";
import SurveyCampaignsView from "./views/surveys/SurveyCampaignsView.vue";
import SurveyCampaignCreateView from "./views/surveys/SurveyCampaignCreateView.vue";
import SurveyCampaignDetailView from "./views/surveys/SurveyCampaignDetailView.vue";
import SurveyTemplatesView from "./views/surveys/SurveyTemplatesView.vue";
import SurveyTemplateEditView from "./views/surveys/SurveyTemplateEditView.vue";
import SurveyResponsesView from "./views/surveys/SurveyResponsesView.vue";
import SurveySchedulesView from "./views/surveys/SurveySchedulesView.vue";
import ConversationSurveySettingsView from "./views/surveys/ConversationSurveySettingsView.vue";
import CampaignSurveySettingsView from "./views/surveys/CampaignSurveySettingsView.vue";
import MattermostSettingsView from "./views/settings/MattermostSettingsView.vue";
import IntegrationsSettingsView from "./views/settings/IntegrationsSettingsView.vue";
import RealtimeIngestionSettingsView from "./views/settings/RealtimeIngestionSettingsView.vue";
import AnalyticsSLASettingsView from "./views/analytics/AnalyticsSLASettingsView.vue";
import SystemHealthSettingsView from "./views/settings/SystemHealthSettingsView.vue";
import SettingsRedirectView from "./views/settings/SettingsRedirectView.vue";
const routes: RouteRecordRaw[] = [
  { path: "/", component: DashboardView, meta: { requiresAuth: true } },
  {
    path: "/users",
    component: UsersView,
    meta: { requiresAuth: true, viewPermission: "catalog.users.view" },
  },
  {
    path: "/agents",
    component: AgentsView,
    meta: { requiresAuth: true, viewPermission: "catalog.agents.view" },
  },
  {
    path: "/teams",
    component: TeamsView,
    meta: { requiresAuth: true, viewPermission: "catalog.teams.view" },
  },
  {
    path: "/channels",
    component: ChannelsView,
    meta: { requiresAuth: true, viewPermission: "catalog.channels.view" },
  },
  {
    path: "/channels/ingestion",
    component: NotifierIngestionView,
    meta: { requiresAuth: true, viewPermission: "catalog.channels.view" },
  },
  {
    path: "/roles",
    component: TagsView,
    meta: { requiresAuth: true, viewPermission: "catalog.roles.view" },
  },
  { path: "/tags", redirect: "/roles" },
  {
    path: "/permissions",
    component: PermissionsView,
    meta: { requiresAuth: true, viewPermission: "catalog.permissions.view" },
  },
  {
    path: "/products",
    component: ProductsView,
    meta: { requiresAuth: true, viewPermission: "catalog.products.view" },
  },
  {
    path: "/notifier",
    component: NotificationsView,
    meta: { requiresAuth: true, viewPermission: "operations.notifier.view" },
  },
  {
    path: "/archived",
    component: ArchivedView,
    meta: { requiresAuth: true, viewPermission: "operations.archived.view" },
  },
  {
    path: "/advanced-search",
    component: AdvancedSearchView,
    meta: {
      requiresAuth: true,
      viewPermission: "operations.advanced-search.view",
    },
  },
  {
    path: "/knowledge-base",
    component: KnowledgeBaseView,
    meta: {
      requiresAuth: true,
      viewPermission: "knowledge.knowledge-base.view",
    },
  },
  {
    path: "/analytics/overview",
    component: AnalyticsOverviewView,
    meta: { requiresAuth: true, viewPermission: "analytics.overview.view" },
  },
  {
    path: "/analytics/performance",
    component: AnalyticsPerformanceView,
    meta: { requiresAuth: true, viewPermission: "analytics.performance.view" },
  },
  {
    path: "/analytics/settings",
    component: AnalyticsSLASettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: ["analytics.settings.view", "analytics.manage"],
    },
  },
  {
    path: "/surveys/conversation/responses",
    component: SurveyResponsesView,
    props: { surveyType: "conversation_csat" },
    meta: { requiresAuth: true, viewPermission: "surveys.responses.view" },
  },
  {
    path: "/surveys/conversation/templates",
    component: SurveyTemplatesView,
    props: { surveyType: "conversation_csat" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/conversation/templates/new",
    component: SurveyTemplateEditView,
    props: { surveyType: "conversation_csat" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/conversation/templates/:id",
    component: SurveyTemplateEditView,
    props: { surveyType: "conversation_csat" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/conversation/settings",
    component: ConversationSurveySettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: ["surveys.settings.view", "surveys.settings.manage"],
    },
  },
  {
    path: "/surveys/campaigns",
    component: SurveyCampaignsView,
    meta: { requiresAuth: true, viewPermission: "surveys.view" },
  },
  {
    path: "/surveys/campaigns/new",
    component: SurveyCampaignCreateView,
    meta: { requiresAuth: true, viewPermission: "surveys.campaigns.manage" },
  },
  {
    path: "/surveys/campaigns/templates",
    component: SurveyTemplatesView,
    props: { surveyType: "general" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/campaigns/templates/new",
    component: SurveyTemplateEditView,
    props: { surveyType: "general" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/campaigns/templates/:id",
    component: SurveyTemplateEditView,
    props: { surveyType: "general" },
    meta: { requiresAuth: true, viewPermission: "surveys.templates.manage" },
  },
  {
    path: "/surveys/campaigns/responses",
    component: SurveyResponsesView,
    props: { surveyType: "general" },
    meta: { requiresAuth: true, viewPermission: "surveys.responses.view" },
  },
  {
    path: "/surveys/campaigns/schedules",
    component: SurveySchedulesView,
    meta: { requiresAuth: true, viewPermission: "surveys.campaigns.manage" },
  },
  {
    path: "/surveys/campaigns/settings",
    component: CampaignSurveySettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: ["surveys.settings.view", "surveys.settings.manage"],
    },
  },
  {
    path: "/surveys/campaigns/:id/edit",
    component: SurveyCampaignCreateView,
    meta: { requiresAuth: true, viewPermission: "surveys.campaigns.manage" },
  },
  {
    path: "/surveys/campaigns/:id",
    component: SurveyCampaignDetailView,
    meta: { requiresAuth: true, viewPermission: "surveys.view" },
  },
  { path: "/surveys", redirect: "/surveys/campaigns" },
  { path: "/surveys/templates", redirect: "/surveys/campaigns/templates" },
  {
    path: "/surveys/templates/new",
    redirect: "/surveys/campaigns/templates/new",
  },
  {
    path: "/surveys/templates/:id",
    redirect: (to) => `/surveys/campaigns/templates/${to.params.id}`,
  },
  { path: "/surveys/responses", redirect: "/surveys/campaigns/responses" },
  { path: "/surveys/schedules", redirect: "/surveys/campaigns/schedules" },
  { path: "/surveys/settings", redirect: "/surveys/conversation/settings" },
  { path: "/broadcasts", redirect: "/broadcasts/general" },
  {
    path: "/broadcasts/general",
    component: BroadcastsView,
    meta: { requiresAuth: true, viewPermission: "broadcasts.broadcasts.view" },
  },
  {
    path: "/broadcasts/incident",
    component: IncidentListView,
    meta: { requiresAuth: true, viewPermission: "broadcasts.broadcasts.view" },
  },
  {
    path: "/broadcasts/incident/new",
    component: BroadcastIncidentView,
    meta: {
      requiresAuth: true,
      viewPermission: "broadcasts.broadcasts.manage",
    },
  },
  {
    path: "/broadcasts/incident/:id",
    component: IncidentDetailView,
    meta: { requiresAuth: true, viewPermission: "broadcasts.broadcasts.view" },
  },
  {
    path: "/settings",
    component: SettingsRedirectView,
    meta: { requiresAuth: true },
  },
  {
    path: "/settings/mattermost",
    component: MattermostSettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: ["settings.mattermost.view", "broadcasts.settings.view"],
    },
  },
  {
    path: "/settings/integrations",
    component: IntegrationsSettingsView,
    meta: {
      requiresAuth: true,
      viewPermission: "settings.integrations.view",
    },
  },
  {
    path: "/settings/realtime-ingestion",
    component: RealtimeIngestionSettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: [
        "settings.realtime-ingestion.view",
        "broadcasts.settings.view",
      ],
    },
  },
  {
    path: "/settings/surveys",
    redirect: "/surveys/conversation/settings",
  },
  { path: "/settings/analytics-sla", redirect: "/analytics/settings" },
  {
    path: "/settings/system-health",
    component: SystemHealthSettingsView,
    meta: {
      requiresAuth: true,
      viewPermissions: [
        "settings.system-health.view",
        "broadcasts.settings.view",
      ],
    },
  },
  { path: "/profile", component: ProfileView, meta: { requiresAuth: true } },
  { path: "/login", component: LoginView },
];
const router = createRouter({ history: createWebHistory("/"), routes });
function allowed(
  auth: ReturnType<typeof useAuthStore>,
  item: { meta?: Record<string, unknown> },
) {
  const single = item.meta?.viewPermission as string | undefined;
  const many = item.meta?.viewPermissions as string[] | undefined;
  return (
    (!single && !many) ||
    (single ? auth.canView(single) : false) ||
    (many?.some((permission) => auth.canView(permission)) ?? false)
  );
}
function firstAllowed(auth: ReturnType<typeof useAuthStore>): RouteLocationRaw {
  const route = routes.find(
    (item) =>
      item.path !== "/login" && item.path !== "/profile" && allowed(auth, item),
  );
  return route?.path ?? "/profile";
}
router.beforeEach(async (to) => {
  const auth = useAuthStore();
  if (!auth.initialized) await auth.bootstrap();
  if (to.meta.requiresAuth && !auth.isAuthenticated) return "/login";
  if (to.path === "/login" && auth.isAuthenticated) return firstAllowed(auth);
  if (!allowed(auth, to)) return firstAllowed(auth);
});
export default router;
