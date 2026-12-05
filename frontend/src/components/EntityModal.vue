<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, watch } from "vue";

const props = withDefaults(
  defineProps<{ open: boolean; title: string; saving?: boolean }>(),
  { saving: false },
);
const emit = defineEmits<{ close: [] }>();
const canClose = computed(() => !props.saving);

function close() {
  if (canClose.value) emit("close");
}
function onKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") close();
}
watch(
  () => props.open,
  async (open) => {
    if (open) {
      document.addEventListener("keydown", onKeydown);
      await nextTick();
      (
        document.querySelector(
          ".entity-modal [autofocus]",
        ) as HTMLElement | null
      )?.focus();
    } else document.removeEventListener("keydown", onKeydown);
  },
);
onBeforeUnmount(() => document.removeEventListener("keydown", onKeydown));
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="entity-modal-backdrop" @mousedown.self="close">
      <section
        class="entity-modal"
        role="dialog"
        aria-modal="true"
        :aria-label="title"
      >
        <header class="entity-modal__header">
          <h2>{{ title }}</h2>
          <button
            class="entity-modal__close"
            type="button"
            :disabled="saving"
            aria-label="Close dialog"
            @click="close"
          >
            ×
          </button>
        </header>
        <div class="entity-modal__body">
          <slot />
        </div>
      </section>
    </div>
  </Teleport>
</template>
