<script setup lang="ts">
import InputText from "primevue/inputtext";
const props = defineProps<{ modelValue: string[] }>();
const emit = defineEmits<{ "update:modelValue": [value: string[]] }>();
function update(index: number, value: string) {
  const next = [...props.modelValue];
  next[index] = value;
  emit("update:modelValue", next);
}
</script>

<template>
  <div class="survey-score-options">
    <label
      v-for="(_, index) in modelValue"
      :key="index"
      class="survey-score-option"
    >
      <span class="survey-score-option-index">{{ index + 1 }}</span>
      <span class="survey-score-option-stars">{{
        "⭐".repeat(index + 1)
      }}</span>
      <InputText
        :model-value="modelValue[index]"
        maxlength="80"
        fluid
        :aria-label="`Score ${index + 1} label`"
        @update:model-value="(value) => update(index, String(value))"
      />
    </label>
  </div>
</template>
