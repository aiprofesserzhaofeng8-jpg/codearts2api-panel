<script setup lang="ts">
// Lucide icons. See NOTICE for the ISC and Feather MIT notices.
defineProps<{ name: 'refresh' | 'chevron-down' | 'arrow-right' | 'download' | 'check' | 'external-link' | 'clock' }>();
</script>

<template>
  <svg class="ui-icon" width="16" height="16" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <template v-if="name === 'refresh'">
      <path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8" />
      <path d="M21 3v5h-5" />
      <path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16" />
      <path d="M8 16H3v5" />
    </template>
    <path v-else-if="name === 'chevron-down'" d="m6 9 6 6 6-6" />
    <path v-else-if="name === 'download'" d="M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4" />
    <path v-else-if="name === 'check'" d="m5 12 4 4L19 6" />
    <path v-else-if="name === 'external-link'" d="M14 3h7v7m0-7L10 14m0-10H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-5" />
    <g v-else-if="name === 'clock'"><circle cx="12" cy="12" r="9" /><path d="M12 6v6l4 2" /></g>
    <path v-else d="M5 12h14m-7-7 7 7-7 7" />
  </svg>
</template>

<style scoped>
.ui-icon { display: block; flex: none; }
</style>
