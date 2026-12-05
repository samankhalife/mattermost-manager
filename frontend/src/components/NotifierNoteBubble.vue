<script setup lang="ts">
import PrimeButton from "primevue/button";
import Tag from "primevue/tag";
import {
  formatShortTime,
  type ConversationNoteModel,
} from "../notifier/conversationPresentation";

const props = defineProps<{ note: ConversationNoteModel }>();
const emit = defineEmits<{
  actions: [event: MouseEvent, note: ConversationNoteModel];
}>();
</script>

<template>
  <article class="conversation-message note conversation-note-unified">
    <div class="conversation-avatar">N</div>
    <div class="conversation-bubble">
      <header>
        <strong dir="auto">{{ note.author }}</strong>
        <Tag :value="note.action" severity="secondary" />
        <span v-if="note.editedAt" class="conversation-note-edited"
          >Edited</span
        >
        <PrimeButton
          v-if="note.source && (note.canEdit || note.canDelete)"
          icon="pi pi-ellipsis-v"
          severity="secondary"
          text
          rounded
          size="small"
          :aria-label="`Note actions for ${note.author}`"
          aria-haspopup="menu"
          @click="emit('actions', $event, props.note)"
        />
      </header>
      <p dir="auto">{{ note.text }}</p>
      <footer>
        <small v-if="note.product || note.tag">{{
          [note.product, note.tag].filter(Boolean).join(" · ")
        }}</small>
        <time dir="ltr" :datetime="new Date(note.timestamp).toISOString()">{{
          formatShortTime(note.timestamp)
        }}</time>
      </footer>
    </div>
  </article>
</template>
