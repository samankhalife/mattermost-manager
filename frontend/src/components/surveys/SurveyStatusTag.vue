<script setup lang="ts">
import Tag from "primevue/tag";
const props = defineProps<{ status: string }>();
const severity =
  (
    {
      completed: "success",
      sending: "info",
      scheduled: "contrast",
      paused: "warn",
      failed: "danger",
      completed_with_errors: "danger",
      cancelled: "secondary",
      draft: "secondary",
    } as Record<string, any>
  )[props.status] || "info";
</script>
<template>
  <Tag :value="status.replaceAll('_', ' ')" :severity="severity" />
</template>
