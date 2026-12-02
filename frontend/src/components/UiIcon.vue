<script setup lang="ts">
// Lucide icons. See NOTICE for the ISC and Feather MIT notices.
defineProps<{ name: 'refresh' | 'chevron-down' | 'arrow-right' }>();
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
    <path v-else d="M5 12h14m-7-7 7 7-7 7" />
  </svg>
</template>

<style scoped>
.ui-icon { display: block; flex: none; }
</style>
