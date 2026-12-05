<script setup lang="ts">
import {
  applyTheme,
  getStoredTheme,
  type ThemePreference,
} from "../theme/theme";
import { ref } from "vue";

const theme = ref<ThemePreference>(getStoredTheme());
function setTheme(value: ThemePreference) {
  theme.value = value;
  applyTheme(value);
}
</script>

<template>
  <label class="theme-switcher">
    <span class="sr-only">{{ "Theme" }}</span>
    <select
      :value="theme"
      @change="
        setTheme(($event.target as HTMLSelectElement).value as ThemePreference)
      "
    >
      <option value="system">{{ "System" }}</option>
      <option value="light">{{ "Light" }}</option>
      <option value="dark">{{ "Dark" }}</option>
    </select>
  </label>
</template>
