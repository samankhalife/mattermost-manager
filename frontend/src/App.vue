<script setup lang="ts">
import Toast from 'primevue/toast';
import { useRoute } from 'vue-router';
import AppShell from './layouts/AppShell.vue';
const route = useRoute();
</script>
<template>
    <Toast position="top-right" />
    <AppShell v-if="route.path !== '/login'">
        <RouterView />
    </AppShell>
    <RouterView v-else />
</template>
