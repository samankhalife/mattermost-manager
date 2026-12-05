<script setup lang="ts">
import { computed, ref } from "vue";
import { useRouter } from "vue-router";
import Popover from "primevue/popover";
import Avatar from "primevue/avatar";
import Select from "primevue/select";
import PrimeButton from "primevue/button";
import { useAuthStore } from "../auth/store";
import {
  applyTheme,
  getStoredTheme,
  type ThemePreference,
} from "../theme/theme";

const auth = useAuthStore();
const router = useRouter();
const popover = ref<InstanceType<typeof Popover> | null>(null);
const theme = ref<ThemePreference>(getStoredTheme());
const themeOptions = [
  { label: "System", value: "system" },
  { label: "Light", value: "light" },
  { label: "Dark", value: "dark" },
];
const displayName = computed(() => auth.user?.name || "User");
const displayEmail = computed(() => auth.user?.email || "No email available");
const initial = computed(() => displayName.value.slice(0, 1).toUpperCase());

function toggle(event: Event) {
  popover.value?.toggle(event);
}
function close() {
  popover.value?.hide();
}
function setTheme(value: ThemePreference) {
  theme.value = value;
  applyTheme(value);
}
async function openProfile() {
  close();
  await router.push("/profile");
}
async function logout() {
  close();
  await auth.logout();
  await router.replace("/login");
}
</script>

<template>
  <div class="prime-profile-menu">
    <PrimeButton
      class="prime-profile-trigger"
      severity="secondary"
      text
      aria-label="Open account menu"
      aria-haspopup="menu"
      @click="toggle"
    >
      <Avatar
        :label="initial"
        shape="circle"
      />
      <span class="profile-trigger__identity">
        <strong>{{ displayName }}</strong>
        <small :title="displayEmail">{{ displayEmail }}</small>
      </span>
      <i
        class="pi pi-chevron-down prime-profile-chevron"
        aria-hidden="true"
      />
    </PrimeButton>

    <Popover
      ref="popover"
      append-to="body"
      class="prime-profile-popover"
    >
      <div
        class="prime-profile-content"
        role="menu"
        aria-label="Account menu"
      >
        <header class="prime-profile-identity">
          <Avatar
            :label="initial"
            shape="circle"
            size="xlarge"
          />
          <div>
            <span class="prime-profile-kicker">Signed in as</span>
            <strong>{{ displayName }}</strong>
            <small :title="displayEmail">{{ displayEmail }}</small>
          </div>
        </header>

        <section class="prime-profile-section">
          <span class="prime-profile-section-title">Account</span>
          <PrimeButton
            class="prime-profile-action"
            label="Account settings"
            icon="pi pi-user-edit"
            severity="secondary"
            text
            role="menuitem"
            @click="openProfile"
          />
        </section>

        <section class="prime-profile-section">
          <label class="prime-profile-theme">
            <span class="prime-profile-theme-copy">
              <i
                class="pi pi-palette"
                aria-hidden="true"
              />
              <span>
                <strong>Appearance</strong>
                <small>Choose your preferred theme</small>
              </span>
            </span>
            <Select
              :model-value="theme"
              :options="themeOptions"
              option-label="label"
              option-value="value"
              aria-label="Appearance theme"
              fluid
              @update:model-value="setTheme"
            />
          </label>
        </section>

        <footer class="prime-profile-footer">
          <PrimeButton
            class="prime-profile-action prime-profile-signout"
            label="Sign out"
            icon="pi pi-sign-out"
            severity="secondary"
            text
            role="menuitem"
            @click="logout"
          />
        </footer>
      </div>
    </Popover>
  </div>
</template>
