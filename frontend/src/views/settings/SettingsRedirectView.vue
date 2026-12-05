<script setup lang="ts">
import { onMounted } from "vue";
import { useRouter } from "vue-router";
import { useAuthStore } from "../../auth/store";
const router = useRouter(),
  auth = useAuthStore();
onMounted(() => {
  const routes = [
    [
      "/settings/mattermost",
      "settings.mattermost.view",
      "broadcasts.settings.view",
    ],
    ["/settings/integrations", "settings.integrations.view", "settings.integrations.view"],
    [
      "/settings/realtime-ingestion",
      "settings.realtime-ingestion.view",
      "broadcasts.settings.view",
    ],
    ["/settings/surveys", "surveys.settings.view", "surveys.settings.manage"],
    ["/settings/analytics-sla", "analytics.settings.view", "analytics.manage"],
    [
      "/settings/system-health",
      "settings.system-health.view",
      "broadcasts.settings.view",
    ],
  ] as const;
  const target = routes.find(
    ([, primary, legacy]) => auth.canView(primary) || auth.canView(legacy),
  );
  void router.replace(target?.[0] || "/profile");
});
</script>
<template><span class="sr-only">Opening settings…</span></template>
