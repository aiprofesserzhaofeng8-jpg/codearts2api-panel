<script setup lang="ts">
import { t } from '../i18n';

defineProps<{ label?: string }>();
</script>

<template>
  <button type="button" class="btn ghost close-button" :aria-label="label || t('关闭')">
    <span aria-hidden="true">×</span>
  </button>
</template>

<style scoped>
.btn.close-button {
  flex: none;
  width: 32px;
  height: 32px;
  padding: 0;
  margin-inline-start: auto;
}
.close-button span { font-size: 22px; font-weight: 400; line-height: 1 }
</style>
