<script setup lang="ts">
import { label } from '../ui';
import Card from '../components/Card.vue';
import EmptyState from '../components/EmptyState.vue';

defineProps<{ titleKey: string }>();
</script>

<template>
  <section>
    <div class="page-heading">
      <p class="eyebrow">{{ 'Management' }}</p>
      <h1>{{ label(titleKey) }}</h1>
    </div>
    <Card>
      <EmptyState>{{ 'This module will be connected to its production API in the next implementation phase.' }}
      </EmptyState>
    </Card>
  </section>
</template>
