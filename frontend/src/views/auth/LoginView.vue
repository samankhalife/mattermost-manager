<script setup lang="ts">
import { label } from "../../ui";
import { ref } from "vue";
import { useRouter } from "vue-router";
import { useAuthStore } from "../../auth/store";
import Button from "../../components/Button.vue";
import Card from "../../components/Card.vue";
const email = ref("");
const password = ref("");
const auth = useAuthStore();
const router = useRouter();
async function submit() {
  try {
    await auth.login(email.value, password.value);
    await router.replace("/");
  } catch {
    /* Store exposes user-facing error state. */
  }
}
</script>
<template>
  <main class="auth-page">
    <Card>
      <div class="brand-mark">M</div>
      <h1>{{ "Mattermost Manager" }}</h1>
      <p class="muted">{{ "Sign in to continue." }}</p>
      <form @submit.prevent="submit">
        <label
          >{{ "Email"
          }}<input
            v-model="email"
            type="email"
            autocomplete="email"
            required /></label
        ><label
          >{{ "Password"
          }}<input
            v-model="password"
            type="password"
            autocomplete="current-password"
            required
        /></label>
        <p v-if="auth.error" class="form-error" role="alert">
          {{ auth.error }}
        </p>
        <Button type="submit" :loading="auth.loading">{{ "Sign in" }}</Button>
      </form>
    </Card>
  </main>
</template>
