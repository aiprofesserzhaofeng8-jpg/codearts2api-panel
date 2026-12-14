<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import CloseButton from '../../components/CloseButton.vue';
import { api, isAbortError } from '../../api/client';
import type { components } from '../../api/generated/admin';
import { t as tr } from '../../i18n';
import { toast } from '../../shared/dom';
import { refresh } from '../../shared/refresh';

type Snapshot = components['schemas']['AccountModelSnapshot'];
type Account = { id: string; name: string; enabled: boolean };
type Action = 'read' | 'sync' | 'remove' | 'restore';
const dialog = ref<HTMLDialogElement>();
const account = ref<Account>();
const snapshot = ref<Snapshot | null>(null);
const models = computed(() => snapshot.value?.list.models ?? []);
const pending = ref<Action>();
const error = ref('');
let generation = 0;

async function request(action: Action, model?: string) {
  if (!account.value || pending.value) return;
  const seq = ++generation;
  pending.value = action;
  error.value = '';
  const edit = action === 'remove' || action === 'restore';
  const path = '/admin/api/accounts/models?id=' + encodeURIComponent(account.value.id);
  try {
    const result = await api<{ snapshot: Snapshot | null }>(path + (edit ? '&action=' + action : ''), {
      method: action === 'read' ? 'GET' : 'POST',
      body: edit ? { model_id: model, observed_at: snapshot.value?.list.observed_at } : undefined,
    });
    if (seq !== generation) return;
    snapshot.value = result.snapshot;
    if (action === 'sync' || action === 'restore') {
      dialog.value?.close();
      toast(tr('同步成功'), 'ok');
    }
    if (action !== 'read') void refresh({ skipCredits: true });
  } catch (e) {
    if (seq === generation && !isAbortError(e)) error.value = (e as Error).message;
  } finally {
    if (seq === generation) pending.value = undefined;
  }
}

function remove(id: string) {
  if (window.confirm(tr('从当前账号的同步目录删除「{model}」？再次同步时将跳过该模型。').replace('{model}', id))) {
    void request('remove', id);
  }
}

function open(event: Event) {
  account.value = (event as CustomEvent<Account>).detail;
  snapshot.value = null;
  pending.value = undefined;
  dialog.value?.showModal();
  void request('read');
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
      <p v-if="error" class="err-text" role="alert">{{ error }}</p>
      <ul v-if="models.length">
        <li v-for="m in models" :key="m.id">
          <div :title="tr('上下文') + ' ' + (m.context || '—') + ' · ' + tr('最大输出') + ' ' + (m.max_output || '—')">
            {{ m.name || m.id }}
            <small v-if="m.name && m.name !== m.id">{{ m.id }}</small>
          </div>
          <button class="btn xs danger" :aria-label="tr('删除') + ' ' + m.id"
                  :disabled="!!pending || !account?.enabled" @click="remove(m.id)">{{ tr('删除') }}</button>
        </li>
      </ul>
      <p v-else-if="!error" class="muted">{{ pending === 'read' ? tr('读取中') : snapshot ? tr('同步目录为空') : tr('尚无同步记录') }}</p>
    </div>
    <div class="modal-actions">
      <button v-if="snapshot?.excluded?.length" class="btn ghost restore" :disabled="!!pending || !account?.enabled"
              @click="request('restore')">{{ tr('恢复全部并同步') }}</button>
      <span v-if="snapshot" class="muted" role="status">{{ models.length }} {{ tr('个模型') }}</span>
      <button class="btn primary" :disabled="!!pending || !account?.enabled" @click="request('sync')">
        {{ pending === 'sync' || pending === 'restore' ? tr('处理中…') : tr('同步并保存') }}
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
