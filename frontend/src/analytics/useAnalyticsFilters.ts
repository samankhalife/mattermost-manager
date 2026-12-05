import { reactive } from "vue";
import { useRoute, useRouter } from "vue-router";
import type {
  AnalyticsFilters,
  AnalyticsLifecycle,
  AnalyticsPreset,
  AnalyticsScope,
} from "./types";

const presets: AnalyticsPreset[] = [
  "daily",
  "weekly",
  "monthly",
  "quarterly",
  "yearly",
  "custom",
];
const scopes: AnalyticsScope[] = ["total", "agent", "team", "channel", "user"];
const lifecycles: AnalyticsLifecycle[] = ["current", "archived", "all"];
function text(value: unknown) {
  return Array.isArray(value) ? String(value[0] ?? "") : String(value ?? "");
}
export function systemAnalyticsTimezone() {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}
function initialRange() {
  const to = new Date();
  const from = new Date(to);
  from.setDate(from.getDate() - 30);
  return {
    from: from.toISOString().slice(0, 10),
    to: to.toISOString().slice(0, 10),
  };
}
export function parseAnalyticsFilters(
  query: Record<string, unknown>,
): AnalyticsFilters {
  const range = initialRange();
  const preset = text(query.preset) as AnalyticsPreset;
  const scope = text(query.scope) as AnalyticsScope;
  const lifecycle = text(query.lifecycle) as AnalyticsLifecycle;
  return {
    preset: presets.includes(preset) ? preset : "monthly",
    from: text(query.from) || range.from,
    to: text(query.to) || range.to,
    timezone: text(query.timezone) || systemAnalyticsTimezone(),
    scope: scopes.includes(scope) ? scope : "total",
    scope_id: text(query.scope_id),
    compare: text(query.compare) === "true",
    lifecycle: lifecycles.includes(lifecycle) ? lifecycle : "current",
  };
}
function localDateBoundary(value: string, exclusiveEnd = false) {
  const date = new Date(`${value}T00:00:00`);
  if (exclusiveEnd) date.setDate(date.getDate() + 1);
  return date.toISOString();
}

export function analyticsQuery(filters: AnalyticsFilters) {
  const query = new URLSearchParams({
    preset: filters.preset,
    timezone: filters.timezone,
    scope: filters.scope,
    compare: String(filters.compare),
    lifecycle: filters.lifecycle,
  });
  if (filters.preset === "custom") {
    query.set("from", localDateBoundary(filters.from));
    query.set("to", localDateBoundary(filters.to, true));
  }
  if (filters.scope !== "total" && filters.scope_id)
    query.set("scope_id", filters.scope_id);
  return query;
}
export function useAnalyticsFilters(onApply?: () => void) {
  const route = useRoute();
  const router = useRouter();
  const filters = reactive(parseAnalyticsFilters(route.query));
  async function apply() {
    if (filters.scope === "total") filters.scope_id = "";
    await router.replace({
      query: Object.fromEntries(analyticsQuery(filters)),
    });
    onApply?.();
  }
  async function reset() {
    Object.assign(filters, parseAnalyticsFilters({}));
    await apply();
  }
  return { filters, apply, reset };
}
