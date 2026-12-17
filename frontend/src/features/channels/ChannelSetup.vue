<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { api, ApiError, isAbortError, type GetResponse } from '../../api/client';
import CloseButton from '../../components/CloseButton.vue';
import { t as tr } from '../../i18n';
import { channelPrefix } from './prefix';

type Directory = GetResponse<'/admin/api/channels'>;
type Mapping = { model: string; public: string };
const props = defineProps<{ directory: Directory }>();
const emit = defineEmits<{ close: []; saved: [id: string]; reload: [] }>();
const dialog = ref<HTMLDialogElement>();
const name = ref(''), base = ref(''), key = ref(''), confirmed = ref(false);
const additional = ref<string[]>([]);
const prefix = computed(() => channelPrefix(base.value));
const catalog = ref<string[]>([]), manual = ref(''), mappings = ref<Mapping[]>([]);
const selected = ref<string[]>([]), newGroup = ref(''), creating = ref(!props.directory.groups.length);
const reading = ref(false), saving = ref(false), error = ref(''), directoryStatus = ref('');
const conflict = ref(false);
const ready = computed(() => !!(name.value.trim() && prefix.value && confirmed.value && key.value));
const targetGroups = computed(() => props.directory.groups.filter(g => selected.value.includes(g.id)));
const existing = computed(() => new Set(props.directory.names.map(n => n.toLowerCase())));
const validation = computed(() => {
  if (additional.value.length) {
    const keys = [key.value, ...additional.value];
    if (keys.some(k => !k.trim()) || new Set(keys).size !== keys.length) return tr('密钥为空或重复，请检查后重试');
    if ([...name.value.trim()].length > 75) return tr('批量添加时渠道名称最多 75 个字符');
  }
  const names = new Set<string>();
  for (const item of mappings.value) {
    if (!item.public || /[\s/]/.test(item.public)) return tr('请填写不含空格和斜线的公开名');
    const id = item.public.toLowerCase();
    if (existing.value.has(id) || names.has(id)) return tr('公开名已存在，请更换名称') + ' · ' + item.public;
    names.add(id);
  }
  return '';
});
const canSave = computed(() => ready.value && mappings.value.length && !validation.value && !reading.value &&
  !saving.value && (creating.value ? newGroup.value.trim() : targetGroups.value.length));
let read: AbortController | undefined;

function clearModels() {
  read?.abort();
  catalog.value = [];
  mappings.value = [];
  manual.value = directoryStatus.value = error.value = '';
}
// In manual mode the administrator may fill in the models before the connection.
watch(base, () => {
  if (confirmed.value || catalog.value.length) clearModels();
  confirmed.value = false;
});
watch(key, () => {
  if (catalog.value.length) clearModels();
  directoryStatus.value = '';
});
watch(() => props.directory, () => {
  selected.value = [];
  conflict.value = false;
  error.value = tr('配置已更新，请重新确认分组');
});
onMounted(() => dialog.value?.showModal());
onUnmounted(() => { read?.abort(); key.value = ''; additional.value = []; });

function add(id: string) {
  if (!id || mappings.value.some(row => row.model === id)) return;
  if (mappings.value.length >= 64) { error.value = tr('每次最多选择 64 个模型'); return; }
  mappings.value.push({ model: id, public: id.replaceAll('/', '-') });
}
function addManual() {
  const ids = manual.value.trim().split(/[\s,，]+/).filter(Boolean);
  if (!ids.length) return;
  if (ids.some(id => id.length > 200 || !/^[a-zA-Z0-9_][a-zA-Z0-9._:+@-]*(\/[a-zA-Z0-9_][a-zA-Z0-9._:+@-]*)*$/.test(id))) {
    error.value = tr('上游型号无效或重复'); return;
  }
  if (new Set([...mappings.value.map(row => row.model), ...ids]).size > 64) {
    error.value = tr('每次最多选择 64 个模型'); return;
  }
  error.value = manual.value = '';
  ids.forEach(add);
}
function pasteKeys(event: ClipboardEvent, index: number) {
  const text = event.clipboardData?.getData('text/plain');
  if (!text || !/[\r\n]/.test(text)) return;
  event.preventDefault();
  const keys = text.split(/[\r\n]+/).map(k => k.trim()).filter(Boolean);
  if (!keys.length) return;
  if (keys.length + additional.value.length > 16 || keys.some(k => k.length > 4096)) {
    error.value = tr('一次最多 16 把密钥，每把不超过 4096 个字符'); return;
  }
  if (index === 0) {
    key.value = keys[0]!;
    additional.value.unshift(...keys.slice(1));
  } else {
    additional.value.splice(index - 1, 1, ...keys);
  }
  error.value = '';
}
function connection() {
  return { name: name.value.trim(), base_url: prefix.value, api_key: key.value, direct: true };
}
async function discover() {
  if (!ready.value || reading.value || saving.value) return;
  read = new AbortController();
  reading.value = true;
  directoryStatus.value = error.value = '';
  try {
    const { models } = await api('/admin/api/channels/preview', { method: 'POST', body: connection(), signal: read.signal });
    catalog.value = models;
    if (!models.length) directoryStatus.value = tr('目录为空，可手动添加型号');
    if (models.length === 1) add(models[0]!);
  } catch (e) {
    if (!isAbortError(e)) directoryStatus.value = tr((e as Error).message);
  } finally { reading.value = false; }
}
async function save() {
  if (manual.value.trim()) { addManual(); return; }
  if (!canSave.value) return;
  saving.value = true;
  error.value = '';
  conflict.value = false;
  try {
    const { account_id } = await api('/admin/api/channels', { method: 'POST', body: {
      ...connection(), mappings: mappings.value, revision: props.directory.revision,
      ...(additional.value.length ? { additional_keys: additional.value } : {}),
      ...(creating.value ? { new_group: newGroup.value.trim() } :
        { groups: targetGroups.value.map(({id, revision}) => ({id, revision})) }),
    } });
    key.value = '';
    additional.value = [];
    emit('saved', account_id);
  } catch (e) {
    if (!isAbortError(e)) {
      error.value = tr((e as Error).message);
      conflict.value = e instanceof ApiError && [409, 428].includes(e.status);
    }
  } finally { saving.value = false; }
}
</script>

<template>
  <dialog ref="dialog" class="modal channel-setup" aria-labelledby="createChannelTitle"
          @cancel="saving && $event.preventDefault()" @close="emit('close')">
    <form @submit.prevent="save">
      <header class="modal-head">
        <h2 id="createChannelTitle">{{tr('添加渠道')}}</h2>
        <span class="badge">OpenAI Chat Completions</span>
        <CloseButton :disabled="saving" @click="dialog?.close()" />
      </header>
      <div class="modal-body">
        <fieldset :disabled="reading || saving">
          <legend>{{tr('连接信息')}}</legend>
          <div class="credentials">
            <label>{{tr('渠道名称')}}<input v-model="name" maxlength="80" required :placeholder="tr('例如：研发推理服务')"></label>
            <label>{{tr('API 密钥')}}<input v-model="key" required type="password" maxlength="4096" autocomplete="new-password" @paste="pasteKeys($event, 0)" :placeholder="tr('可粘贴多行，每行一把密钥')"></label>
          </div>
          <div v-for="(_,i) in additional" :key="i" class="extra">
            <label>{{tr('API 密钥')}} {{i+2}}
              <input v-model="additional[i]" required type="password" autocomplete="new-password" maxlength="4096" @paste="pasteKeys($event,i+1)">
            </label>
            <button type="button" class="btn xs" :aria-label="tr('移除密钥')+' '+(i+2)" @click="additional.splice(i,1)">{{tr('移除')}}</button>
          </div>
          <div class="batch">
            <button type="button" class="btn xs" :disabled="additional.length >= 15" @click="additional.push('')">＋ {{tr('添加密钥')}}</button>
            <span v-if="additional.length" class="hint">{{tr('每把密钥生成一条独立渠道，共享所选型号与授权。仅用第一把获取目录。')}}</span>
          </div>
          <label>{{tr('API 地址')}}<input v-model="base" type="url" required maxlength="1024" autocomplete="off" spellcheck="false" placeholder="https://api.example.com/v1"></label>
          <div v-if="base && !prefix" class="err-text">{{tr('请填写公网 HTTPS 前缀，去掉查询参数和具体接口路径。')}}</div>
          <label class="choice"><input v-model="confirmed" type="checkbox" :disabled="!prefix">
            <span>{{tr('我已核对地址，同意将所填密钥直连发送至该主机。')}} <b>{{prefix}}</b></span>
          </label>
        </fieldset>
        <fieldset :disabled="saving">
          <legend>{{tr('模型映射')}} <small>{{mappings.length}} / 64</small></legend>
          <div class="model-tools">
            <button type="button" class="btn" :disabled="!ready || reading" @click="discover">{{reading ? tr('获取中…') : tr('获取模型')}}</button>
            <input v-model="manual" maxlength="13000" :aria-label="tr('手动填写型号')" :placeholder="tr('或手填上游型号，多个用逗号分隔')" @keydown.enter.prevent="addManual">
            <button type="button" class="btn" :disabled="!manual.trim()" @click="addManual">{{tr('添加')}}</button>
          </div>
          <div v-if="directoryStatus" class="hint" role="status">{{directoryStatus}}</div>
          <div v-if="catalog.length > 1" class="choices">
            <button v-for="id in catalog" :key="id" type="button" class="btn xs"
                    :disabled="mappings.some(m => m.model === id)" @click="add(id)">{{id}}</button>
          </div>
          <div v-if="mappings.length" class="mappings">
            <div class="mapping labels"><span>{{tr('上游型号')}}</span><span>{{tr('公开名')}}</span></div>
            <div v-for="(row,index) in mappings" :key="row.model" class="mapping">
              <code>{{row.model}}</code>
              <input v-model.trim="row.public" maxlength="200" :aria-label="tr('公开名')+' '+row.model" required>
              <button class="btn ghost xs" type="button" :aria-label="tr('移除')+' '+row.model" @click="mappings.splice(index,1)">{{tr('移除')}}</button>
            </div>
          </div>
          <div v-if="validation" class="err-text">{{validation}}</div>
        </fieldset>
        <fieldset :disabled="saving">
          <legend>{{tr('授权分组')}}</legend>
          <div v-if="directory.groups.length" class="mode">
            <label class="choice"><input v-model="creating" type="radio" :value="false">{{tr('已有分组')}}</label>
            <label class="choice"><input v-model="creating" type="radio" :value="true">{{tr('新建分组')}}</label>
          </div>
          <input v-if="creating" v-model="newGroup" :aria-label="tr('分组名称')" :placeholder="tr('分组名称')" required maxlength="80">
          <div v-else class="choices">
            <label v-for="g in directory.groups" :key="g.id" class="choice group">
              <input v-model="selected" type="checkbox" :value="g.id">{{g.name}}
            </label>
          </div>
          <span class="hint">{{tr('所选分组可查看并调用以上公开名，来源限定为本次添加的渠道。')}}</span>
          <span v-if="!creating && targetGroups.some(g => g.allowlist_enabled)" class="hint">{{tr('同时将所选型号加入分组白名单。')}}</span>
        </fieldset>
      </div>
      <footer class="modal-actions">
        <span v-if="error" class="err-text" role="alert">{{error}}</span>
        <button v-if="conflict" class="btn" type="button" @click="emit('reload')">{{tr('重新读取')}}</button>
        <button type="button" class="btn" :disabled="saving" @click="dialog?.close()">{{tr('取消')}}</button>
        <button class="btn primary" :disabled="!canSave || !!manual.trim()" type="submit">{{saving ? tr('保存中…') : tr('保存并授权')}}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
.channel-setup{width:min(720px,calc(100vw - 28px))}
form{display:flex;flex-direction:column;max-height:min(90dvh,880px)}
.modal-head,.modal-actions{align-items:center;gap:10px}
.modal-body{overflow:auto;padding-block:16px}
fieldset{min-width:0;padding:0;border:none;display:grid;gap:9px;margin:0}
fieldset+fieldset{margin-top:16px;padding-top:16px;border-top:1px solid var(--line)}
legend{float:left;padding:0;font-weight:650;font-size:14px}
small,.labels{font-size:12px;font-weight:450;color:var(--text-2)}
small{padding-left:6px}
label{display:grid;gap:6px;min-width:0;font-size:13px;overflow-wrap:anywhere}
input:not([type=checkbox],[type=radio]){min-width:0;width:100%}
.credentials{display:grid;grid-template-columns:1fr 1fr;gap:12px}
.extra{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:end;gap:8px}
.batch .btn{flex:none}
.batch,.choice,.mode,.choices,.model-tools{display:flex;gap:8px;align-items:center}
.choice{cursor:pointer}
.choice input{flex:none}
.choices,.mode{flex-wrap:wrap;max-height:128px;overflow:auto}
.choices .btn{overflow-wrap:anywhere;white-space:normal;height:auto;min-height:28px}
.mode{gap:20px}
.mode input[type=radio]{height:16px;width:16px;margin:0;accent-color:var(--accent-text)}
.mode label{white-space:nowrap}
.group{padding:7px 11px;border:1px solid var(--line);border-radius:8px}
.group:has(:checked){background:var(--accent-soft);border-color:var(--accent)}
.model-tools .btn{flex:none}
.mappings{display:grid;gap:6px;max-height:208px;overflow:auto}
.mapping{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) 56px;gap:10px;align-items:center}
code{overflow-wrap:anywhere}
.modal-actions span{margin-right:auto;max-width:100%;overflow-wrap:anywhere}
@media(max-width:550px){.credentials{grid-template-columns:1fr}.model-tools{display:grid;grid-template-columns:minmax(0,1fr) auto}.model-tools .btn:first-child{grid-column:1/-1}.modal-body{padding:14px}.modal-head,.modal-actions{padding:12px}.modal-head .badge{font-size:10px}}
</style>
