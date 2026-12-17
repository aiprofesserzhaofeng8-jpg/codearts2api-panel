<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { api, isAbortError, type GetResponse } from '../../api/client';
import { t as tr } from '../../i18n';
import { refresh } from '../../shared/refresh';
import { toast } from '../../shared/dom';
import UiIcon from '../../components/UiIcon.vue';
import CloseButton from '../../components/CloseButton.vue';
import ChannelRouting from './ChannelRouting.vue';
import ChannelSetup from './ChannelSetup.vue';

type Directory = GetResponse<'/admin/api/channels'>;
type Channel = Directory['channels'][number];
const directory = ref<Directory>(), query = ref(''), error = ref('');
const adding = ref(false), busy = ref(false), loading = ref(false);
const dialog = ref<HTMLDialogElement>(), target = ref<Channel>(), model = ref(''), result = ref(''), failure = ref('');
const rows = computed(() => {
  const filter = query.value.toLowerCase().trim();
  return (directory.value?.channels || []).filter(c => !filter ||
    [c.name, c.base_url, ...c.groups, ...c.mappings.flatMap(m => [m.model, m.public])]
      .some(s => s.toLowerCase().includes(filter)));
});
const active = (channel: Channel) => channel.enabled && !channel.paused;
const models = (channel: Channel) => [...new Set(channel.mappings.map(m => m.model))];
const editing = ref<Channel>();
const now = ref(Date.now() / 1000);
let expiry: number | undefined;
function tickCooldown() {
  window.clearTimeout(expiry);
  now.value = Date.now() / 1000;
  let next = Infinity;
  for (const row of directory.value?.channels ?? []) {
    for (const until of [row.cooldown_until, ...Object.values(row.cooling_models)]) {
      if (until && until > now.value) next = Math.min(next, until);
    }
  }
  if (Number.isFinite(next)) expiry = window.setTimeout(tickCooldown, Math.min(86400000, Math.ceil((next - now.value) * 1000)));
}
function cooldown(until?: number) {
  if (typeof until !== 'number' || until <= now.value) return '';
  const date = new Date(until * 1000);
  const time = date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
  return tr('冷却至 {time}').replace('{time}', time);
}
let generation = 0;
async function load() {
  const request = ++generation;
  loading.value = true;
  error.value = '';
  try {
    const data = await api('/admin/api/channels');
    if (request === generation) {
      directory.value = data;
      tickCooldown();
    }
  } catch (e) {
    if (!isAbortError(e) && request === generation) error.value = tr((e as Error).message);
  } finally { if (request === generation) loading.value = false; }
}
function visit(event: Event) {
  if ((event as CustomEvent).detail === 'channels') void load();
  else {
    generation++;
    window.clearTimeout(expiry);
    adding.value = false;
    editing.value = undefined;
    dialog.value?.close();
  }
}
onMounted(() => window.addEventListener('channel-route', visit));
onUnmounted(() => {
  generation++;
  window.clearTimeout(expiry);
  window.removeEventListener('channel-route', visit);
});
function routeUpdated(saved: boolean) {
  editing.value = undefined;
  if (saved) toast(tr('渠道调度已保存'), 'ok');
  void load();
}
function updated() {
  void refresh({ skipCredits: true });
  if (location.hash === '#channels') void load();
}
function saved() {
  adding.value = false;
  toast(tr('渠道已保存并授权，可测试对话'), 'ok');
  updated();
}
async function toggle(c: Channel) {
  if (busy.value) return;
  busy.value = true;
  try {
    await api('/admin/api/accounts', { method: 'POST', body: { id: c.id, action: c.enabled && c.paused ? 'resume' : 'toggle' } });
    updated();
  } catch (e) { if (!isAbortError(e)) error.value = tr((e as Error).message); }
  finally { busy.value = false; }
}
function rotate(c: Channel) {
  window.dispatchEvent(new CustomEvent('account-channel', { detail: { id: c.id, name: c.name, base: c.base_url, configured: c.configured } }));
}
function test(c: Channel) {
  target.value = c;
  model.value = c.mappings[0]?.model ?? '';
  result.value = failure.value = '';
  dialog.value?.showModal();
}
async function probe() {
  if (!target.value || !model.value || busy.value) return;
  busy.value = true;
  failure.value = result.value = '';
  try {
    const data = await api('/admin/api/channels/test', { method: 'POST', body: { id: target.value.id, model: model.value, confirm: true } });
    result.value = tr('收到文本回复') + ' · ' + data.duration_ms + ' ms';
  } catch (e) { if (!isAbortError(e)) failure.value = tr((e as Error).message); }
  finally { busy.value = false; }
}
</script>
<template>
  <section role="tabpanel" id="tab-channels" aria-labelledby="nav-channels">
    <div class="card channel-list">
      <header class="card-head">
        <h2>{{tr('自定义渠道')}} <small>{{directory?.channels.length ?? '…'}}</small></h2>
        <div class="actions">
          <input v-if="directory?.channels.length" v-model="query" type="search" :aria-label="tr('搜索渠道')" :placeholder="tr('搜索名称、地址、模型或分组')">
          <button class="btn" :disabled="busy || loading" :aria-label="tr('刷新')" :title="tr('刷新')" @click="load"><UiIcon name="refresh"/></button>
          <button v-if="directory?.channels.length" class="btn primary" :disabled="busy || loading" @click="adding = true">＋ {{tr('添加渠道')}}</button>
        </div>
      </header>
      <p v-if="error" class="err-text" role="alert">{{error}}</p>
      <p v-if="!directory && loading" class="hint">{{tr('正在加载')}}</p>
      <div v-else-if="directory && !directory.channels.length" class="blank">
        <svg width="82" height="52" viewBox="0 0 82 52" fill="none" aria-hidden="true">
          <path d="M6 13h12c8 0 6 13 14 13h18c9 0 5-13 14-13h12M6 39h12c8 0 6-13 14-13m18 0c9 0 5 13 14 13h12" stroke="var(--line-2)" stroke-width="1.7"/>
          <g fill="var(--surface)" stroke="var(--text-3)" stroke-width="1.5"><circle cx="6" cy="13" r="4"/><circle cx="6" cy="39" r="4"/><circle cx="76" cy="13" r="4"/><circle cx="76" cy="39" r="4"/></g>
          <rect x="25" y="10" width="32" height="32" rx="9" fill="var(--accent-soft)" stroke="var(--accent)"/>
          <path d="M37 18v5m8-5v5m-10 0h12v2a6 6 0 0 1-12 0zm6 8v4" stroke="var(--accent-text)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
        <h3>{{tr('接入第一个渠道')}}</h3>
        <p>{{tr('连接兼容 OpenAI 的服务，为指定分组提供模型。')}}</p>
        <button class="btn primary" :disabled="loading" @click="adding = true">＋ {{tr('添加渠道')}}</button>
      </div>
      <div v-else-if="directory && !rows.length" class="blank">
        <p>{{tr('没有匹配的渠道')}}</p>
        <button class="btn" @click="query = ''">{{tr('清除筛选')}}</button>
      </div>
      <article v-for="c in rows" :key="c.id" class="channel-row">
        <div>
          <div class="identity"><strong>{{c.name}}</strong><span class="state" :class="{active:active(c)}">{{tr(!c.enabled ? '已停用' : c.paused ? '已暂停' : '已启用')}}</span></div>
          <div v-if="active(c) && cooldown(c.cooldown_until)" class="cooling">{{cooldown(c.cooldown_until)}}</div>
          <div class="address">{{c.base_url}}</div>
          <small>{{tr('所属分组')}} · {{c.groups.join('、') || tr('未分组')}}</small>
        </div>
        <div class="mapped">
          <details v-if="c.mappings.length">
            <summary>{{models(c).length}} {{tr('个模型')}}
              <small v-if="Object.values(c.cooling_models).some(until => until > now)" class="cooling"> · {{tr('有模型冷却中')}}</small>
            </summary>
            <div v-for="m in c.mappings" :key="JSON.stringify(m)" class="pair">
              <span>{{m.model}}</span><UiIcon name="arrow-right"/><strong>{{m.public || tr('未映射')}}</strong>
              <small v-if="cooldown(c.cooling_models[m.model])" class="cooling">{{cooldown(c.cooling_models[m.model])}}</small>
            </div>
          </details>
          <span v-else>{{tr('未保存模型')}}</span>
          <div class="preference">{{tr('优先级')}} {{c.routing.priority}} · {{tr('权重')}} {{c.routing.weight}}</div>
        </div>
        <div class="actions">
          <button type="button" class="btn sm" :disabled="busy || loading || !active(c) || !c.mappings.length" @click="test(c)">{{tr('测试对话')}}</button>
          <button type="button" class="btn sm" :disabled="busy || loading" @click="editing = c">{{tr('调度')}}</button>
          <button type="button" class="btn sm" :disabled="busy || loading" @click="rotate(c)">{{tr('更换密钥')}}</button>
          <button type="button" class="btn sm" :disabled="busy || loading" @click="toggle(c)">{{tr(active(c) ? '停用' : c.enabled ? '恢复' : '启用')}}</button>
        </div>
      </article>
    </div>
    <ChannelRouting v-if="editing" :channel="editing" @close="editing = undefined" @saved="routeUpdated(true)" @reload="routeUpdated(false)" />
    <ChannelSetup v-if="adding && directory" :directory="directory" @close="adding = false" @saved="saved" @reload="load" />
    <dialog ref="dialog" class="modal modal-small" aria-labelledby="channelTestTitle" @cancel="busy && $event.preventDefault()">
      <form @submit.prevent="probe">
        <div class="modal-head"><h2 id="channelTestTitle">{{tr('测试对话')}}</h2><CloseButton :disabled="busy" @click="dialog?.close()" /></div>
        <div v-if="target" class="modal-body">
          <strong>{{target.name}}</strong><div class="address">{{target.base_url}}</div>
          <label>{{tr('上游型号')}}
            <select v-model="model" :disabled="busy" @change="result = failure = ''"><option v-for="m in models(target)" :key="m">{{m}}</option></select>
          </label>
          <p class="hint">{{tr('仅向该渠道发送一次固定短消息，可能消耗上游额度。')}}</p>
          <p v-if="failure" class="err-text" role="alert">{{failure}}</p>
          <p v-if="result" class="success" role="status">{{result}}</p>
        </div>
        <footer class="modal-actions">
          <button type="button" class="btn" :disabled="busy" @click="dialog?.close()">{{tr('关闭')}}</button>
          <button type="submit" class="btn primary" :disabled="!model || busy">{{tr(busy ? '测试中…' : '发送测试')}}</button>
        </footer>
      </form>
    </dialog>
  </section>
</template>
<style scoped>
.card-head,.actions,.identity,.pair{display:flex;align-items:center;flex-wrap:wrap;gap:9px}
.card-head{justify-content:space-between;margin-bottom:0}
h2,h3{font-size:16px;margin:0}
small,.address,.mapped,.blank p{color:var(--text-2);font-size:13px;font-weight:400}
h2 small{margin-left:5px;font-variant-numeric:tabular-nums}
.actions input{width:235px;max-width:100%}
.channel-row{display:grid;grid-template-columns:minmax(200px,1.35fr) minmax(120px,1fr) auto;gap:20px;align-items:start;padding:20px 2px;overflow-wrap:anywhere}
.channel-row+.channel-row{border-top:1px solid var(--line)}
.identity{font-size:15px}
.state{display:inline-flex;align-items:center;gap:6px;font-size:12px;color:var(--text-2)}
.state::before{content:'';width:7px;height:7px;border-radius:50%;background:currentColor}
.active,.success{color:var(--ok)}
.address{margin:6px 0;overflow-wrap:anywhere}
.mapped{padding-top:4px}
.preference{margin-top:7px;font-variant-numeric:tabular-nums}
.cooling{color:var(--warn, #a65c09);font-size:12px}
summary{cursor:pointer;color:var(--text)}
.pair{padding-top:10px}
.pair strong{color:var(--text)}
.blank{text-align:center;padding:64px 12px}
.blank h3{margin:16px 0 8px}
.blank p{margin:0 0 22px;line-height:1.7}
.modal-body label{display:grid;gap:7px;margin-top:18px}
select{width:100%;min-width:0}
@media(max-width:960px){.channel-row{grid-template-columns:minmax(0,1fr);gap:12px}}
@media(max-width:540px){.actions input{width:100%}.card-head{margin-inline:-15px}.blank{padding-block:44px}}
</style>
