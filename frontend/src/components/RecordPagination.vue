<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import { pageSizes, pageWindow } from '../shared/pagination';

const props = defineProps<{ total: number; page: number; size: number; label: string }>();
const emit = defineEmits<{ change: [page: number, size: number] }>();
const range = computed(() => pageWindow(props.total, props.page, props.size));
</script>
<template>
  <footer class="record-pagination">
    <div class="account-page-info">
      <span aria-live="polite">{{ t('显示 {from} 至 {to}，共 {total} 条结果').replace('{from}', String(range.from)).replace('{to}', String(range.to)).replace('{total}', String(total)) }}<slot /></span>
      <label>{{ t('每页') }}: <select :value="size" :aria-label="t('每页条数')" @change="emit('change', 1, Number(($event.target as HTMLSelectElement).value))">
        <option v-for="n in pageSizes" :key="n" :value="n">{{ n }}</option>
      </select></label>
    </div>
    <nav class="account-pagination" :aria-label="label">
      <button type="button" class="btn" :disabled="range.page === 1" :aria-label="t('上一页')" @click="emit('change', range.page - 1, size)">
        <svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7"/></svg>
      </button>
      <template v-for="(n, i) in range.links" :key="typeof n === 'number' ? n : 'gap' + i">
        <span v-if="n === '…'" class="account-page-gap" aria-hidden="true">…</span>
        <button v-else type="button" class="btn" :aria-current="n === range.page ? 'page' : undefined" :aria-label="t('第 {page} 页').replace('{page}', String(n))" @click="n !== range.page && emit('change', n, size)">{{ n }}</button>
      </template>
      <button type="button" class="btn" :disabled="range.page === range.pages" :aria-label="t('下一页')" @click="emit('change', range.page + 1, size)">
        <svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7"/></svg>
      </button>
    </nav>
  </footer>
</template>
