<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { api, ApiError, isAbortError, type GetResponse } from '../../api/client';
import { t as tr } from '../../i18n';
import CloseButton from '../../components/CloseButton.vue';

type Channel = GetResponse<'/admin/api/channels'>['channels'][number];
const props = defineProps<{ channel: Channel }>();
const emit = defineEmits<{ close: []; saved: []; reload: [] }>();
const dialog = ref<HTMLDialogElement>();
const priority = ref(props.channel.routing.priority);
const weight = ref(props.channel.routing.weight);
const saving = ref(false), conflict = ref(false), error = ref('');
onMounted(() => dialog.value?.showModal());
async function save() {
  if (saving.value || conflict.value) return;
  if (!Number.isInteger(priority.value) || priority.value < -100 || priority.value > 100 ||
      !Number.isInteger(weight.value) || weight.value < 1 || weight.value > 100) {
    error.value = tr('优先级范围为 -100 到 100，权重范围为 1 到 100');
    return;
  }
  saving.value = true;
  error.value = '';
  try {
    await api('/admin/api/channels/routing', { method: 'POST', body: {
      id: props.channel.id, expected: props.channel.routing, routing: { priority: priority.value, weight: weight.value },
    } });
    emit('saved');
  } catch (e) {
    if (isAbortError(e)) return;
    error.value = tr((e as Error).message);
    conflict.value = e instanceof ApiError && [404, 409].includes(e.status);
  } finally { saving.value = false; }
}
</script>

<template>
  <dialog ref="dialog" class="modal modal-small" aria-labelledby="channelRoutingTitle"
          @cancel="saving && $event.preventDefault()" @close="emit('close')">
    <form @submit.prevent="save">
      <header class="modal-head">
        <h2 id="channelRoutingTitle">{{tr('渠道调度')}}</h2>
        <CloseButton :disabled="saving" @click="dialog?.close()" />
      </header>
      <div class="modal-body">
        <strong>{{channel.name}}</strong>
        <div class="fields">
          <label>{{tr('优先级')}}<input v-model.number="priority" type="number" min="-100" max="100" required :disabled="saving || conflict"></label>
          <label>{{tr('权重')}}<input v-model.number="weight" type="number" min="1" max="100" required :disabled="saving || conflict"></label>
        </div>
        <p>{{tr('新会话优先使用数值更高的可用渠道。默认优先级为 0，备用渠道可设为 -1。')}}</p>
        <p>{{tr('同优先级按权重分配，权重相同沿用原策略。最少并发模式先比负载，顺序耗尽模式忽略权重。')}}</p>
        <p v-if="error" class="err-text" role="alert">{{error}}</p>
      </div>
      <footer class="modal-actions">
        <button v-if="!conflict" class="btn ghost" type="button" :disabled="saving" @click="priority = 0; weight = 1">{{tr('恢复默认')}}</button>
        <button type="button" class="btn" :disabled="saving" @click="dialog?.close()">{{tr('取消')}}</button>
        <button v-if="conflict" class="btn primary" type="button" @click="emit('reload')">{{tr('重新读取')}}</button>
        <button v-else class="btn primary" type="submit" :disabled="saving">{{tr(saving ? '保存中…' : '保存')}}</button>
      </footer>
    </form>
  </dialog>
</template>
<style scoped>
.fields{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px;margin:20px 0}
label{display:grid;gap:6px}
input{min-width:0;width:100%}
strong{overflow-wrap:anywhere}
p{font-size:13px;line-height:1.65;margin:10px 0 0}
p:not(.err-text){color:var(--text-2)}
.ghost{margin-right:auto}
.modal-actions{flex-wrap:wrap}
</style>
