<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import CloseButton from '../../components/CloseButton.vue';
import { api, isAbortError } from '../../api/client';
import type { components } from '../../api/generated/admin';
import { t as tr } from '../../i18n';
import { toast } from '../../shared/dom';
import { refresh } from '../../shared/refresh';

type Snapshot = components['schemas']['AccountModelSnapshot'];
type Account = { id: string; name: string; enabled: boolean; preview?: { snapshot: Snapshot; preview_id: string } };
type Action = 'read' | 'sync' | 'restore' | 'save';
const dialog = ref<HTMLDialogElement>();
const account = ref<Account>();
const snapshot = ref<Snapshot | null>(null);
const previewId = ref('');
const removed = ref(new Set<string>());
const models = computed(() => snapshot.value?.list.models.filter(m => !removed.value.has(m.id)) ?? []);
const dirty = computed(() => !!previewId.value || removed.value.size > 0);
const disabled = computed(() => !!pending.value || !account.value?.enabled);
let restoring = false;
const pending = ref<Action>();
const error = ref('');
let generation = 0;

async function request(action: Action) {
  if (!account.value || pending.value) return;
  const seq = ++generation;
  pending.value = action;
  error.value = '';
  const path = '/admin/api/accounts/models?id=' + encodeURIComponent(account.value.id);
  const restore = action === 'restore' || restoring;
  try {
    if (action === 'save') {
      const source = previewId.value ? { preview_id: previewId.value } : { observed_at: snapshot.value?.list.observed_at };
      await api(path + '&action=save', { method: 'POST', body: { ...source, remove_ids: [...removed.value] } });
      if (seq !== generation) return;
      dialog.value?.close();
      toast(tr('已保存'), 'ok');
      void refresh({ skipCredits: true });
      return;
    }
    const read = action === 'read';
    const suffix = read ? '' : '&action=preview' + (restore ? '&restore=1' : '');
    const result = await api<{ snapshot: Snapshot | null; preview_id?: string }>(path + suffix, {
      method: read ? 'GET' : 'POST',
    });
    if (seq !== generation) return;
    if (!read && (!result.snapshot || !result.preview_id)) throw new Error(tr('操作结果未确认'));
    snapshot.value = result.snapshot;
    previewId.value = result.preview_id ?? '';
    restoring = restore;
    if (action === 'restore') removed.value.clear();
    else {
      const available = new Set(result.snapshot?.list.models.map(m => m.id));
      for (const id of removed.value) if (!available.has(id)) removed.value.delete(id);
    }
  } catch (e) {
    if (seq === generation && !isAbortError(e)) error.value = (e as Error).message;
  } finally {
    if (seq === generation) pending.value = undefined;
  }
}

function restoreAll() {
  if (snapshot.value?.excluded?.length) void request('restore');
  else removed.value.clear();
}

function open(event: Event) {
  generation++;
  error.value = '';
  account.value = (event as CustomEvent<Account>).detail;
  const preview = account.value.preview;
  snapshot.value = preview?.snapshot ?? null;
  previewId.value = preview?.preview_id ?? '';
  removed.value.clear();
  restoring = false;
  pending.value = undefined;
  dialog.value?.showModal();
  if (!preview) void request('read');
}
onMounted(() => window.addEventListener('account-model-list', open));
onUnmounted(() => {
  generation++;
  window.removeEventListener('account-model-list', open);
});
</script>

<template>
  <dialog ref="dialog" class="modal account-models" aria-labelledby="accountModelsTitle">
    <div class="modal-head">
      <h2 id="accountModelsTitle">{{ account?.name }}</h2>
      <CloseButton @click="dialog?.close()" />
    </div>
    <div class="modal-body">
      <p v-if="account?.preview" class="hint">{{ tr('渠道已添加，目录可读。保存模型后，请在统一模型和账号分组中授权。对话尚未验证。') }}</p>
      <p v-if="error" class="err-text" role="alert">{{ error }}</p>
      <ul v-if="models.length">
        <li v-for="m in models" :key="m.id">
          <div :title="tr('上下文') + ' ' + (m.context || '—') + ' · ' + tr('最大输出') + ' ' + (m.max_output || '—')">
            {{ m.name || m.id }}
            <small v-if="m.name && m.name !== m.id">{{ m.id }}</small>
          </div>
          <button class="btn xs danger" :aria-label="tr('删除') + ' ' + m.id"
                  :disabled="disabled" @click="removed.add(m.id)">{{ tr('删除') }}</button>
        </li>
      </ul>
      <p v-else-if="!error" class="muted">{{ pending === 'read' ? tr('读取中') : snapshot ? tr('同步目录为空') : tr('尚无同步记录') }}</p>
    </div>
    <div class="modal-actions">
      <button v-if="removed.size || snapshot?.excluded?.length" class="btn ghost restore" :disabled="disabled"
              @click="restoreAll">{{ tr('恢复全部') }}</button>
      <span v-if="snapshot" class="muted" role="status">{{ models.length }} {{ tr('个模型') }}</span>
      <button class="btn sync" :disabled="disabled" @click="request('sync')">
        {{ pending === 'sync' || pending === 'restore' ? tr('同步中…') : tr('同步') }}
      </button>
      <button class="btn primary" :disabled="disabled || !dirty" @click="request('save')">
        {{ pending === 'save' ? tr('保存中…') : tr('保存') }}
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.account-models[open] { display: flex; flex-direction: column; width: min(540px, calc(100vw - 32px)); }
.modal-head, .modal-actions { align-items: center; }
.modal-head h2, li div { overflow-wrap: anywhere; min-width: 0; }
.modal-body { overflow: auto; padding-block: 4px; }
.modal-body p { margin: 20px 0; }
ul { list-style: none; margin: 0; padding: 0; }
li { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 0; }
li + li { border-top: 1px solid var(--line); }
li button { flex: none; }
small { display: block; margin-top: 4px; color: var(--muted); }
.restore { margin-inline-end: auto; }
.modal-actions span { font-size: 13px; margin-inline-end: 6px; }
</style>
