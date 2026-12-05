<script setup lang="ts">
import { useAuthStore } from "../../auth/store";
import Card from "../../components/Card.vue";

const auth = useAuthStore();
</script>

<template>
  <section>
    <div class="page-heading">
      <h1>Dashboard</h1>
    </div>
    <div class="dashboard-hero-grid">
      <Card class="welcome-card">
        <h2>Welcome to Mattermost Manager Dashboard 🌱</h2>
        <p class="muted">
          Manage your support agents, teams, channels, and Mattermost
          integrations all in one place.
        </p>
      </Card>
      <Card class="profile-card">
        <div>
          <h2>{{ auth.user?.name }}</h2>
          <p class="muted ltr">
            {{ auth.user?.email }}
          </p>
        </div>
        <span class="badge badge--success">Active</span>
      </Card>
    </div>
  </section>
</template>
