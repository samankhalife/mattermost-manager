<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import { apiFetch } from "../../api/client";
import { clearTokens } from "../../auth/token-manager";
import { useAuthStore, type User } from "../../auth/store";
import { applyTheme, getStoredTheme, type ThemePreference } from "../../theme/theme";
import Button from "../../components/Button.vue";

const auth = useAuthStore();
const router = useRouter();
const profileSaving = ref(false), emailSaving = ref(false), passwordSaving = ref(false), signingOut = ref(false);
const profileNotice = ref(""), emailNotice = ref("");
const profileError = ref(""), emailError = ref(""), passwordError = ref(""), sessionError = ref("");
const profile = reactive({ name: auth.user?.name ?? "" });
const email = reactive({ value: auth.user?.email ?? "", currentPassword: "" });
const password = reactive({ current: "", next: "", confirm: "" });
const passwordVisible = reactive({ current: false, next: false, confirm: false });
const theme = ref<ThemePreference>(getStoredTheme());
const themeOptions: Array<{ value: ThemePreference; label: string; icon: string; detail: string }> = [
  { value: "system", label: "System", icon: "pi pi-desktop", detail: "Follow this device" },
  { value: "light", label: "Light", icon: "pi pi-sun", detail: "Always use light mode" },
  { value: "dark", label: "Dark", icon: "pi pi-moon", detail: "Always use dark mode" },
];
const initial = computed(() => (auth.user?.name || "U").slice(0, 1).toUpperCase());
const passwordValid = computed(() => password.current.length > 0 && password.next.length >= 12 && password.next === password.confirm);
const passwordRequirements = computed(() => [
  { label: "At least 12 characters", valid: password.next.length >= 12 },
  { label: "Passwords match", valid: password.confirm.length > 0 && password.next === password.confirm },
]);
function message(cause: unknown) { return cause instanceof Error ? cause.message : "Profile update failed"; }
function setTheme(value: ThemePreference) { theme.value = value; applyTheme(value); }
async function saveProfile() {
  profileSaving.value = true; profileError.value = ""; profileNotice.value = "";
  try { const user = await apiFetch<User>("/api/v1/profile", { method: "PATCH", body: JSON.stringify({ name: profile.name }) }); auth.user = user; profileNotice.value = "Display name updated."; }
  catch (cause) { profileError.value = message(cause); } finally { profileSaving.value = false; }
}
async function changeEmail() {
  emailSaving.value = true; emailError.value = ""; emailNotice.value = "";
  try { const user = await apiFetch<User>("/api/v1/profile/change-email", { method: "POST", body: JSON.stringify({ current_password: email.currentPassword, email: email.value }) }); auth.user = user; email.currentPassword = ""; emailNotice.value = "Login email updated."; }
  catch (cause) { emailError.value = message(cause); } finally { emailSaving.value = false; }
}
async function changePassword() {
  if (!passwordValid.value) return;
  passwordSaving.value = true; passwordError.value = "";
  try { await apiFetch("/api/v1/profile/change-password", { method: "POST", body: JSON.stringify({ current_password: password.current, new_password: password.next, confirm_password: password.confirm }) }); clearTokens(); auth.user = null; await router.replace("/login"); }
  catch (cause) { passwordError.value = message(cause); } finally { passwordSaving.value = false; }
}
async function signOutEverywhere() {
  if (!window.confirm("Sign out of every device, including this one?")) return;
  signingOut.value = true; sessionError.value = "";
  try { await apiFetch("/api/v1/auth/logout-all", { method: "POST" }); clearTokens(); auth.user = null; await router.replace("/login"); }
  catch (cause) { sessionError.value = message(cause); } finally { signingOut.value = false; }
}
</script>

<template>
  <section class="profile-settings-page">
    <header class="profile-hero">
      <div class="profile-hero-copy">
        <button
          type="button"
          class="profile-back"
          aria-label="Go back"
          @click="router.back()"
        >
          <i class="pi pi-arrow-left" />
        </button>
        <div>
          <p class="eyebrow">
            Account settings
          </p><h1>Profile & security</h1><p>Manage your identity, sign-in details, appearance, and active sessions.</p>
        </div>
      </div>
      <div class="profile-hero-account">
        <span class="profile-avatar">{{ initial }}</span><span><strong>{{ auth.user?.name || "User" }}</strong><small>{{ auth.user?.email || "No email available" }}</small></span>
      </div>
    </header>

    <div class="profile-layout">
      <aside
        class="profile-sidebar"
        aria-label="Profile sections"
      >
        <div class="profile-sidebar-account">
          <span class="profile-avatar profile-avatar--large">{{ initial }}</span><strong>{{ auth.user?.name || "User" }}</strong><small>{{ auth.user?.email }}</small><span class="profile-access-badge">{{ auth.user?.is_super_admin ? "Super administrator" : "Managed account" }}</span>
        </div>
        <nav><a href="#personal"><i class="pi pi-user" />Personal information</a><a href="#security"><i class="pi pi-shield" />Security</a><a href="#appearance"><i class="pi pi-palette" />Appearance</a><a href="#sessions"><i class="pi pi-desktop" />Sessions</a></nav>
        <dl class="profile-sidebar-summary">
          <div><dt>Permissions</dt><dd>{{ auth.user?.permissions?.length ?? 0 }}</dd></div><div><dt>Status</dt><dd>Active</dd></div>
        </dl>
      </aside>

      <main class="profile-content">
        <section
          id="personal"
          class="profile-panel"
        >
          <header class="profile-panel-heading">
            <span class="profile-panel-icon"><i class="pi pi-user" /></span><div><h2>Personal information</h2><p>Update your display name and login email.</p></div>
          </header>
          <form
            class="profile-form"
            @submit.prevent="saveProfile"
          >
            <label class="field"><span>Display name<sup>*</sup></span><input
              v-model="profile.name"
              required
              autocomplete="name"
            ><small>This is visible to other people in the application.</small></label>
            <p
              v-if="profileError"
              class="profile-inline-message is-error"
              role="alert"
            >
              {{ profileError }}
            </p><p
              v-if="profileNotice"
              class="profile-inline-message is-success"
              aria-live="polite"
            >
              {{ profileNotice }}
            </p>
            <div class="profile-form-actions">
              <Button
                type="submit"
                :loading="profileSaving"
              >
                Save display name
              </Button>
            </div>
          </form>
          <div class="profile-divider" />
          <form
            class="profile-form"
            @submit.prevent="changeEmail"
          >
            <div class="profile-subheading">
              <h3>Login email</h3><p>Confirm your current password before changing your sign-in email.</p>
            </div>
            <div class="profile-fields-two">
              <label class="field"><span>New email<sup>*</sup></span><input
                v-model="email.value"
                class="ltr"
                type="email"
                required
                autocomplete="email"
              ></label><label class="field"><span>Current password<sup>*</sup></span><input
                v-model="email.currentPassword"
                type="password"
                required
                autocomplete="current-password"
              ></label>
            </div>
            <p
              v-if="emailError"
              class="profile-inline-message is-error"
              role="alert"
            >
              {{ emailError }}
            </p><p
              v-if="emailNotice"
              class="profile-inline-message is-success"
              aria-live="polite"
            >
              {{ emailNotice }}
            </p>
            <div class="profile-form-actions">
              <Button
                type="submit"
                :loading="emailSaving"
              >
                Update login email
              </Button>
            </div>
          </form>
        </section>

        <section
          id="security"
          class="profile-panel"
        >
          <header class="profile-panel-heading">
            <span class="profile-panel-icon"><i class="pi pi-lock" /></span><div><h2>Password & security</h2><p>Changing your password signs out every active session.</p></div>
          </header>
          <form
            class="profile-form"
            @submit.prevent="changePassword"
          >
            <label class="field"><span>Current password<sup>*</sup></span><span class="profile-password-input"><input
              v-model="password.current"
              :type="passwordVisible.current ? 'text' : 'password'"
              required
              autocomplete="current-password"
            ><button
              type="button"
              :aria-label="passwordVisible.current ? 'Hide current password' : 'Show current password'"
              @click="passwordVisible.current = !passwordVisible.current"
            ><i :class="passwordVisible.current ? 'pi pi-eye-slash' : 'pi pi-eye'" /></button></span></label>
            <div class="profile-fields-two">
              <label class="field"><span>New password<sup>*</sup></span><span class="profile-password-input"><input
                v-model="password.next"
                :type="passwordVisible.next ? 'text' : 'password'"
                minlength="12"
                required
                autocomplete="new-password"
                aria-describedby="password-requirements"
              ><button
                type="button"
                :aria-label="passwordVisible.next ? 'Hide new password' : 'Show new password'"
                @click="passwordVisible.next = !passwordVisible.next"
              ><i :class="passwordVisible.next ? 'pi pi-eye-slash' : 'pi pi-eye'" /></button></span></label>
              <label class="field"><span>Confirm new password<sup>*</sup></span><span class="profile-password-input"><input
                v-model="password.confirm"
                :type="passwordVisible.confirm ? 'text' : 'password'"
                minlength="12"
                required
                autocomplete="new-password"
              ><button
                type="button"
                :aria-label="passwordVisible.confirm ? 'Hide password confirmation' : 'Show password confirmation'"
                @click="passwordVisible.confirm = !passwordVisible.confirm"
              ><i :class="passwordVisible.confirm ? 'pi pi-eye-slash' : 'pi pi-eye'" /></button></span></label>
            </div>
            <ul
              id="password-requirements"
              class="profile-requirements"
            >
              <li
                v-for="item in passwordRequirements"
                :key="item.label"
                :class="{ valid: item.valid }"
              >
                <i :class="item.valid ? 'pi pi-check-circle' : 'pi pi-circle'" />{{ item.label }}
              </li>
            </ul>
            <p
              v-if="passwordError"
              class="profile-inline-message is-error"
              role="alert"
            >
              {{ passwordError }}
            </p><div class="profile-form-actions">
              <Button
                type="submit"
                :loading="passwordSaving"
                :disabled="!passwordValid"
              >
                Change password
              </Button>
            </div>
          </form>
        </section>

        <section
          id="appearance"
          class="profile-panel"
        >
          <header class="profile-panel-heading">
            <span class="profile-panel-icon"><i class="pi pi-palette" /></span><div><h2>Appearance</h2><p>Choose how Mattermost Manager looks on this browser.</p></div>
          </header>
          <div
            class="profile-theme-options"
            role="radiogroup"
            aria-label="Theme preference"
          >
            <button
              v-for="option in themeOptions"
              :key="option.value"
              type="button"
              role="radio"
              :aria-checked="theme === option.value"
              :class="{ active: theme === option.value }"
              @click="setTheme(option.value)"
            >
              <i :class="option.icon" /><span><strong>{{ option.label }}</strong><small>{{ option.detail }}</small></span><i class="pi pi-check profile-theme-check" />
            </button>
          </div>
          <p class="profile-browser-note">
            <i class="pi pi-info-circle" />Theme preference is saved on this browser only.
          </p>
        </section>

        <section
          id="sessions"
          class="profile-panel profile-danger-panel"
        >
          <header class="profile-panel-heading">
            <span class="profile-panel-icon"><i class="pi pi-desktop" /></span><div><h2>Sessions</h2><p>Protect your account if you no longer recognize an active device.</p></div>
          </header>
          <div class="profile-session-action">
            <div><strong>Sign out of all devices</strong><p>Revokes every session, including this browser. You will need to sign in again.</p></div><Button
              type="button"
              variant="danger"
              :loading="signingOut"
              @click="signOutEverywhere"
            >
              Sign out everywhere
            </Button>
          </div>
          <p
            v-if="sessionError"
            class="profile-inline-message is-error"
            role="alert"
          >
            {{ sessionError }}
          </p>
        </section>
      </main>
    </div>
  </section>
</template>

<style scoped>
.profile-settings-page{width:min(100%,1120px);margin:0 auto;padding:36px 24px 72px}.profile-hero{display:flex;align-items:center;justify-content:space-between;gap:24px;margin-bottom:22px;padding:24px 28px;border:1px solid var(--border);border-radius:18px;background:linear-gradient(135deg,color-mix(in srgb,var(--primary) 7%,var(--surface)),var(--surface));box-shadow:var(--shadow)}.profile-hero-copy{display:flex;align-items:center;gap:16px}.profile-hero-copy h1{margin:3px 0 5px;font-size:1.75rem}.profile-hero-copy p{margin-top:0}.profile-back{display:grid;place-items:center;flex:0 0 auto;width:42px;height:42px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2);color:var(--text);cursor:pointer}.profile-back:hover,.profile-back:focus-visible{border-color:var(--primary);color:var(--primary);outline:none}.profile-hero-account{display:flex;align-items:center;gap:11px;min-width:0}.profile-hero-account>span:last-child{display:grid;min-width:0}.profile-hero-account strong,.profile-hero-account small{overflow:hidden;max-width:220px;text-overflow:ellipsis;white-space:nowrap}.profile-hero-account small{color:var(--muted)}.profile-avatar{display:grid;place-items:center;flex:0 0 auto;width:42px;height:42px;border:1px solid color-mix(in srgb,var(--primary) 45%,var(--border));border-radius:13px;background:color-mix(in srgb,var(--primary) 10%,var(--surface-2));color:var(--primary);font-size:1rem;font-weight:800}.profile-avatar--large{width:64px;height:64px;border-radius:18px;font-size:1.35rem}.profile-layout{display:grid;grid-template-columns:240px minmax(0,1fr);align-items:start;gap:20px}.profile-sidebar{position:sticky;top:76px;display:grid;gap:14px;padding:18px;border:1px solid var(--border);border-radius:16px;background:var(--surface);box-shadow:var(--shadow)}.profile-sidebar-account{display:grid;justify-items:center;gap:5px;padding:8px 4px 16px;text-align:center}.profile-sidebar-account small{max-width:100%;overflow:hidden;color:var(--muted);text-overflow:ellipsis;white-space:nowrap}.profile-access-badge{margin-top:6px;padding:4px 8px;border-radius:999px;background:color-mix(in srgb,var(--primary) 10%,var(--surface-2));color:var(--primary);font-size:.72rem;font-weight:700}.profile-sidebar nav{display:grid;gap:3px;padding-block:10px;border-block:1px solid var(--border)}.profile-sidebar nav a{display:flex;align-items:center;gap:9px;min-height:40px;padding:8px 10px;border-radius:9px;color:var(--muted);text-decoration:none}.profile-sidebar nav a:hover,.profile-sidebar nav a:focus-visible{background:var(--surface-2);color:var(--text);outline:none}.profile-sidebar nav i{width:18px;color:var(--primary)}.profile-sidebar-summary{display:grid;margin:0}.profile-sidebar-summary>div{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 3px}.profile-sidebar-summary dt{color:var(--muted)}.profile-sidebar-summary dd{margin:0;font-weight:700}.profile-content{display:grid;gap:18px}.profile-panel{scroll-margin-top:82px;padding:24px 26px;border:1px solid var(--border);border-radius:16px;background:var(--surface);box-shadow:var(--shadow)}.profile-panel-heading{display:flex;align-items:flex-start;gap:13px;margin-bottom:22px}.profile-panel-heading h2{margin:0 0 4px;font-size:1.15rem}.profile-panel-heading p,.profile-subheading p,.profile-session-action p{margin:0;color:var(--muted)}.profile-panel-icon{display:grid;place-items:center;flex:0 0 auto;width:38px;height:38px;border-radius:11px;background:color-mix(in srgb,var(--primary) 10%,var(--surface-2));color:var(--primary)}.profile-form{display:grid;gap:15px}.profile-fields-two{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}.profile-form .field{display:grid;gap:7px}.profile-form .field>span:first-child{font-weight:700}.profile-form .field small{color:var(--muted)}.profile-form input{width:100%;min-height:44px}.profile-form-actions{display:flex;justify-content:flex-end;margin-top:2px}.profile-divider{height:1px;margin:24px 0;background:var(--border)}.profile-subheading h3{margin:0 0 4px;font-size:1rem}.profile-inline-message{margin:0;padding:10px 12px;border-radius:9px}.profile-inline-message.is-error{background:color-mix(in srgb,var(--danger) 9%,transparent);color:var(--danger)}.profile-inline-message.is-success{background:color-mix(in srgb,var(--success) 9%,transparent);color:var(--success)}.profile-password-input{position:relative;display:block}.profile-password-input input{padding-inline-end:46px}.profile-password-input button{position:absolute;inset-block:0;inset-inline-end:3px;width:40px;border:0;background:transparent;color:var(--muted);cursor:pointer}.profile-password-input button:hover,.profile-password-input button:focus-visible{color:var(--primary);outline:none}.profile-requirements{display:flex;gap:16px;flex-wrap:wrap;margin:0;padding:0;list-style:none;color:var(--muted);font-size:.82rem}.profile-requirements li{display:flex;align-items:center;gap:6px}.profile-requirements li.valid{color:var(--success)}.profile-theme-options{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px}.profile-theme-options button{display:grid;grid-template-columns:auto minmax(0,1fr) auto;align-items:center;gap:10px;padding:14px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2);color:var(--text);cursor:pointer;text-align:start}.profile-theme-options button:hover,.profile-theme-options button:focus-visible{border-color:color-mix(in srgb,var(--primary) 55%,var(--border));outline:none}.profile-theme-options button.active{border-color:var(--primary);background:color-mix(in srgb,var(--primary) 7%,var(--surface-2))}.profile-theme-options button>i:first-child{color:var(--primary);font-size:1.05rem}.profile-theme-options button>span{display:grid;gap:2px}.profile-theme-options small{color:var(--muted)}.profile-theme-check{visibility:hidden;color:var(--primary)}.profile-theme-options button.active .profile-theme-check{visibility:visible}.profile-browser-note{display:flex;align-items:center;gap:7px;margin:14px 0 0;color:var(--muted);font-size:.8rem}.profile-danger-panel{border-color:color-mix(in srgb,var(--danger) 24%,var(--border))}.profile-session-action{display:flex;align-items:center;justify-content:space-between;gap:20px;padding:16px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2)}.profile-session-action strong{display:block;margin-bottom:4px}@media(max-width:860px){.profile-layout{grid-template-columns:1fr}.profile-sidebar{position:static}.profile-sidebar-account{grid-template-columns:auto minmax(0,1fr);justify-items:start;text-align:start}.profile-sidebar-account .profile-access-badge{grid-column:2}.profile-sidebar nav{grid-template-columns:repeat(4,minmax(0,1fr));border-block:0;border-top:1px solid var(--border)}.profile-sidebar nav a{justify-content:center}.profile-sidebar nav a i{width:auto}.profile-sidebar-summary{display:none}}@media(max-width:640px){.profile-settings-page{padding:18px 12px 48px}.profile-hero{align-items:flex-start;padding:18px}.profile-hero-account{display:none}.profile-layout{gap:14px}.profile-sidebar nav{grid-template-columns:repeat(2,minmax(0,1fr))}.profile-sidebar nav a{justify-content:flex-start}.profile-panel{padding:20px 16px}.profile-fields-two,.profile-theme-options{grid-template-columns:1fr}.profile-form-actions .button,.profile-session-action .button{width:100%}.profile-session-action{align-items:stretch;flex-direction:column}}
</style>
