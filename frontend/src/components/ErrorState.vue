<script setup lang="ts">
defineProps<{ message: string }>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <div class="state state--error" role="alert">
    <p>{{ message }}</p>
    <button
      class="button button--secondary"
      type="button"
      @click="$emit('retry')"
    >
      Retry
    </button>
  </div>
</template>
