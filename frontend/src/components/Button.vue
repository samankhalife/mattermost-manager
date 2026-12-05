<script setup lang="ts">
withDefaults(
  defineProps<{
    variant?: "primary" | "secondary" | "success" | "danger";
    type?: "button" | "submit";
    loading?: boolean;
  }>(),
  { variant: "primary", type: "button", loading: false },
);
</script>
<template>
  <button
    :type="type"
    class="button"
    :class="`button--${variant}`"
    :disabled="loading"
  >
    <span v-if="loading" class="spinner" aria-hidden="true" />
    <slot />
  </button>
</template>
