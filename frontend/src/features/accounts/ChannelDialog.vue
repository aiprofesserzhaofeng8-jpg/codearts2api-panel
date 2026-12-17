<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { channelPrefix } from '../channels/prefix';
import CloseButton from '../../components/CloseButton.vue';
import { api, isAbortError } from '../../api/client';
import { t as tr } from '../../i18n';
import { refresh } from '../../shared/refresh';
import { toast } from '../../shared/dom';

type Channel = { id: string; name: string; base: string; configured?: boolean };
const dialog = ref<HTMLDialogElement>();
const editing = ref<Channel>();
const name = ref(''), base = ref(''), key = ref(''), error = ref('');
const confirmed = ref(false), busy = ref(false), offline = ref(false);
const prefix = computed(() => channelPrefix(base.value));
watch(base, () => { confirmed.value = false; });
function open(event: Event) {
  if (busy.value || dialog.value?.open) return;
  editing.value = (event as CustomEvent<Channel | undefined>).detail;
  name.value = editing.value?.name ?? '';
  base.value = editing.value?.base ?? '';
  key.value = error.value = '';
  confirmed.value = offline.value = false;
  dialog.value?.showModal();
}
async function save() {
  if (busy.value || !confirmed.value || !prefix.value || !key.value || !name.value.trim()) return;
  busy.value = true;
  error.value = '';
  try {
    const destination = editing.value ? { id: editing.value.id, ...(offline.value ? { skip_discovery: true } : {}) } : { name: name.value.trim(), base_url: prefix.value };
    const result = await api('/admin/api/accounts/channel', {
      method: 'POST', body: { ...destination, direct: true, api_key: key.value },
    });
    dialog.value?.close();
    key.value = '';
    void refresh({ skipCredits: true });
    if (editing.value) {
      toast(tr('密钥已更换，渠道地址保持不变'), 'ok');
    } else {
      window.dispatchEvent(new CustomEvent('account-model-list', { detail: {
        id: result.account_id, name: name.value.trim(), enabled: true, preview: result.preview_id && result.snapshot ? result : undefined,
      }}));
    }
  } catch (e) {
    if (!isAbortError(e)) error.value = tr((e as Error).message);
  } finally { busy.value = false; }
}
onMounted(() => window.addEventListener('account-channel', open));
onUnmounted(() => window.removeEventListener('account-channel', open));
</script>

<template>
  <dialog ref="dialog" class="modal channel" aria-labelledby="channelTitle" @close="key = ''" @cancel="busy && $event.preventDefault()">
    <form @submit.prevent="save">
      <div class="modal-head">
        <h2 id="channelTitle">{{ editing ? tr('更换渠道密钥') : tr('添加自定义渠道') }}</h2>
        <CloseButton :disabled="busy" @click="dialog?.close()" />
      </div>
      <div class="modal-body">
        <div class="channel-kind"><span class="badge">OpenAI</span> Chat Completions · SSE</div>
        <label class="field">{{ tr('渠道名称') }}
          <input v-model="name" required maxlength="80" :disabled="!!editing || busy" :placeholder="tr('例如：研发推理服务')">
        </label>
        <label class="field">{{ tr('API 地址') }}
          <input v-model="base" type="url" autocomplete="off" spellcheck="false" required maxlength="1024"
                 :disabled="!!editing || busy" placeholder="https://api.example.com/v1">
        </label>
        <p v-if="base && !prefix" class="err-text">{{ tr('请填写公网 HTTPS 前缀，去掉查询参数和具体接口路径。') }}</p>
        <div v-else-if="prefix" class="endpoints">
          <span>{{ tr('目录') }}</span><code>{{ prefix }}/models</code>
          <span>{{ tr('对话') }}</span><code>{{ prefix }}/chat/<wbr>completions</code>
        </div>
        <p v-else class="hint">{{ tr('按服务商要求保留版本路径，例如 /v1。仅支持公网 HTTPS 443。') }}</p>
        <label class="field">{{ editing ? tr('新 API 密钥') : tr('API 密钥') }}
          <input v-model="key" type="password" required maxlength="4096" autocomplete="new-password"
                 :disabled="busy" :placeholder="tr('填写此渠道的 Bearer 密钥')">
        </label>
        <label class="channel-confirm">
          <input v-model="confirmed" type="checkbox" :disabled="!prefix || busy">
          {{ tr('我已核对地址，同意直连该主机并发送此密钥。') }}
        </label>
        <label v-if="editing?.configured" class="channel-confirm">
          <input v-model="offline" type="checkbox" :disabled="busy">
          {{ tr('跳过目录检查，直接保存新密钥。请在保存后测试对话。') }}
        </label>
        <p v-if="!offline" class="hint">{{ tr('本次只检查模型目录，不发起对话。') }}</p>
        <p v-if="error" role="alert" class="err-text">{{ error }}</p>
      </div>
      <div class="modal-actions">
        <button class="btn" type="button" :disabled="busy" @click="dialog?.close()">{{ tr('取消') }}</button>
        <button class="btn primary" type="submit" :disabled="busy || !prefix || !key || !name.trim() || !confirmed">
          {{ busy ? tr(offline ? '保存中…' : '检查目录中…') : offline ? tr('直接更换密钥') : editing ? tr('检查并更换') : tr('检查并添加') }}
        </button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.channel { width: min(500px, calc(100vw - 32px)); }
.channel form { max-height: 90dvh; display: flex; flex-direction: column; }
.channel .modal-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; overflow: auto; }
.channel-kind, .channel-confirm { display: flex; align-items: center; gap: 9px; font-size: 13px; }
.channel .field { display: grid; gap: 6px; margin: 0; }
.channel input:not([type="checkbox"]) { width: 100%; }
.channel p { margin: -8px 0 0; }
.endpoints { display: grid; grid-template-columns: auto minmax(0,1fr); gap: 6px 12px; padding: 12px;
  color: var(--text-2); background: var(--surface-2); border-radius: 8px; font-size: 12px; }
.endpoints code { overflow-wrap: anywhere; color: var(--text); }
@media (max-width: 480px) {
  .endpoints { grid-template-columns: minmax(0, 1fr); gap: 4px; }
  .endpoints code { padding: 0; background: none; }
  .endpoints span + code + span { margin-top: 4px; }
}
</style>
