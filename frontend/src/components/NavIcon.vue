<script setup lang="ts">
defineProps<{ name: string }>();
</script>

<template>
  <svg
    class="nav-icon"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <template v-if="name === 'dashboard'">
      <rect x="3" y="3" width="7" height="7" rx="1" />
      <rect x="14" y="3" width="7" height="7" rx="1" />
      <rect x="3" y="14" width="7" height="7" rx="1" />
      <rect x="14" y="14" width="7" height="7" rx="1" />
    </template>
    <template v-else-if="name === 'agents'">
      <circle cx="9" cy="8" r="3" />
      <path d="M3 20c0-4 2.5-6 6-6s6 2 6 6" />
      <path d="M16 7a3 3 0 0 1 0 6M17 15c2.5.5 4 2.2 4 5" />
    </template>
    <template v-else-if="name === 'teams'">
      <circle cx="8" cy="8" r="3" />
      <circle cx="17" cy="9" r="2.5" />
      <path d="M2.5 20c0-4 2.3-6 5.5-6s5.5 2 5.5 6M14 15c3.2 0 5.5 1.7 5.5 5" />
    </template>
    <template v-else-if="name === 'users'">
      <circle cx="12" cy="8" r="4" />
      <path d="M4 21c0-5 3.2-7 8-7s8 2 8 7" />
    </template>
    <template v-else-if="name === 'channels'">
      <path d="M7 3 5 21M19 3l-2 18M3 9h18M2 15h18" />
    </template>
    <template v-else-if="name === 'products'">
      <path d="m4 7 8-4 8 4-8 4-8-4Z" />
      <path d="m4 7v10l8 4 8-4V7M12 11v10" />
    </template>
    <template v-else-if="name === 'tags'">
      <path d="M20 13 13 20l-9-9V4h7l9 9Z" />
      <circle cx="8.5" cy="8.5" r="1.5" />
    </template>
    <template v-else-if="name === 'permissions'">
      <rect x="4" y="10" width="16" height="11" rx="2" />
      <path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3" />
    </template>
    <template v-else-if="name === 'notifications'">
      <path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9M10 21h4" />
    </template>
    <template v-else-if="name === 'broadcasts'">
      <path d="m3 11 14-6v14L3 13v-2Z" />
      <path d="M7 14v5h4v-3M20 9v6" />
    </template>
    <template v-else-if="name === 'conversation-surveys'">
      <path d="M20 15a4 4 0 0 1-4 4H9l-5 3v-7a6 6 0 0 1-2-4.5A6.5 6.5 0 0 1 8.5 4h5A6.5 6.5 0 0 1 20 10.5V15Z" />
      <path d="M7.5 10.5h.01M11 10.5h.01M14.5 10.5h.01" />
    </template>
    <template v-else-if="name === 'campaign-surveys'">
      <path d="m3 11 14-6v14L3 13v-2Z" />
      <path d="M7 14v5h4v-3M20 9v6" />
      <path d="M20 5v1M20 18v1" />
    </template>
    <template v-else-if="name === 'catalog'">
      <path d="M4 5h16M4 12h16M4 19h16" />
      <circle cx="7" cy="5" r="1" />
      <circle cx="12" cy="12" r="1" />
      <circle cx="17" cy="19" r="1" />
    </template>
    <template v-else-if="name === 'operations'">
      <path d="M3 12h4l2-6 4 12 2-6h6" />
    </template>
    <template v-else-if="name === 'archive'">
      <path d="M4 7h16v13H4z" />
      <path d="M3 4h18v3H3zM9 11h6" />
    </template>
    <template v-else-if="name === 'search'">
      <circle cx="10" cy="10" r="6" />
      <path d="m15 15 5 5" />
    </template>
    <template v-else-if="name === 'knowledge'">
      <path
        d="M4 5.5A2.5 2.5 0 0 1 6.5 3H11v16H6.5A2.5 2.5 0 0 0 4 21.5v-16Z"
      />
      <path
        d="M20 5.5A2.5 2.5 0 0 0 17.5 3H13v16h4.5a2.5 2.5 0 0 1 2.5 2.5v-16Z"
      />
    </template>
    <template v-else-if="name === 'settings'">
      <circle cx="12" cy="12" r="3" />
      <path
        d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-2.8 2.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.6v.2h-4V21a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1L4.2 17l.1-.1a1.7 1.7 0 0 0 .3-1.9A1.7 1.7 0 0 0 3 14H2.8v-4H3a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9L4.2 7 7 4.2l.1.1A1.7 1.7 0 0 0 9 4.6 1.7 1.7 0 0 0 10 3V2.8h4V3a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1L19.8 7l-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.6 1h.2v4H21a1.7 1.7 0 0 0-1.6 1Z"
      />
    </template>
    <template v-else>
      <circle cx="12" cy="12" r="9" />
      <path d="M8 12h8M12 8v8" />
    </template>
  </svg>
</template>
