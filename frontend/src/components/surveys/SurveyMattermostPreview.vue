<script setup lang="ts">
withDefaults(
  defineProps<{
    title?: string;
    message: string;
    options: string[];
    locale?: string;
    state?: "default" | "responded" | "expired";
  }>(),
  { title: "System Bot", locale: "fa", state: "default" },
);
</script>

<template>
  <article
    class="survey-preview"
    :dir="locale.startsWith('fa') ? 'rtl' : 'ltr'"
    aria-label="Mattermost survey preview"
  >
    <header class="survey-preview-header">
      <span class="survey-preview-avatar">S</span>
      <div>
        <strong>{{ title }}</strong
        ><small>System Bot · just now</small>
      </div>
    </header>
    <div class="survey-preview-body">
      <p>{{ message || "Survey question preview" }}</p>
      <div class="survey-preview-options">
        <button
          v-for="(option, index) in options"
          :key="index"
          type="button"
          class="survey-preview-option"
        >
          {{ option || `${index + 1} star` }}
        </button>
      </div>
      <footer>
        {{
          state === "responded"
            ? "Your response was recorded."
            : state === "expired"
              ? "This survey has expired."
              : "No votes yet"
        }}
      </footer>
    </div>
  </article>
</template>
