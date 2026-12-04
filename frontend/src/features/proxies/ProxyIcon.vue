<script setup lang="ts">
import UiIcon from '../../components/UiIcon.vue';
const paths = {
  search: 'm21 21-4.5-4.5M19 10.5a8.5 8.5 0 1 1-17 0 8.5 8.5 0 0 1 17 0Z',
  plus: 'M12 5v14M5 12h14',
  test: 'm7 4 13 8-13 8Z',
  quality: 'm12 2 8 4v5c0 5-3.5 8.5-8 11-4.5-2.5-8-6-8-11V6Zm-4 10 3 3 5-6',
  delete: 'M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7',
  edit: 'm14 5 5 5M4 20l5-1L21 7l-5-5L4 14Z',
  copy: 'M9 8h11v13H9zM16 5V2H3v15h3',
  eye: 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Zm13 0a3 3 0 1 0-6 0 3 3 0 0 0 6 0Z',
  network: 'M9 2h6v6H9zM3 16h6v6H3zm12 0h6v6h-6zM12 8v4m-6 4v-4h12v4',
};
defineProps<{ name: keyof typeof paths | 'refresh' }>();
</script>
<template>
  <UiIcon v-if="name === 'refresh'" name="refresh" />
  <svg
    v-else
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.65"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path :d="paths[name]" />
  </svg>
</template>
