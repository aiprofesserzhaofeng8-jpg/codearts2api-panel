<script setup lang="ts">
import CloseButton from '../../components/CloseButton.vue';
import UiIcon from '../../components/UiIcon.vue';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { api, isAbortError } from '../../api/client';
import { t, dateLocale } from '../../i18n';
import { versionView as v, requestVersionAction as act } from './version';

type Entry = { version: string; published_at: string };
const container = ref<HTMLElement>(),
  trigger = ref<HTMLButtonElement>();
const open = ref(false),
  expanded = ref(false),
  loading = ref(false),
  loaded = ref(false);
const entries = ref<Entry[]>([]),
  selected = ref(''),
  tab = ref<'script' | 'docker'>('script'),
  error = ref(''),
  copied = ref(false);
const managed = computed(() => !['disabled', 'unavailable'].includes(v.maintenance.phase));
const pending = computed(() => ['ready', 'preparing', 'restarting'].includes(v.maintenance.phase));
const localBuild = computed(() => /^(v?\d+\.\d+\.\d+)-local\.(\d+)$/.exec(v.current));
const displayVersion = computed(() => localBuild.value?.[1] || v.current);
const summary = computed(() =>
  t(
    (
      {
        limited: 'GitHub 暂时限制了更新检查',
        unchecked: '尚未检查更新',
        current: '已是最新版本',
        available: '有新版本',
        ahead: '当前版本高于最新正式发布',
      } as Record<string, string>
    )[v.state] ||
      v.message ||
      '读取中',
  ),
);
const status = computed(
  () =>
    v.maintenance.message ||
    (
      {
        preparing: '正在下载并校验新版，当前服务继续运行。',
        ready: '新版已准备好，点击立即重启以启用。',
        restarting: '正在重启，服务恢复后将自动刷新。',
        failed: '维护操作失败。请检查维护服务日志后重试。',
      } as Record<string, string>
    )[v.maintenance.phase] ||
    '',
);
const command = computed(() =>
  tab.value === 'script'
    ? 'sudo python3 -I ' +
      (v.root || '/opt/codearts2api') +
      '/current/web_maintenance.py --rollback ' +
      selected.value
    : 'python3 docker_rollback.py ' + selected.value,
);
let copyTimer: ReturnType<typeof setTimeout>;
async function versions() {
  if (loaded.value || loading.value) return;
  loading.value = true;
  error.value = '';
  try {
    entries.value = (await api('/admin/api/version/rollback-versions')).versions;
    loaded.value = true;
  } catch (e) {
    if (!isAbortError(e)) error.value = t('获取回退版本失败');
  } finally {
    loading.value = false;
  }
}
function toggle() {
  open.value = !open.value;
  if (open.value && v.state === 'unchecked' && !v.busy) act('check');
}
function refresh() {
  loaded.value = false;
  selected.value = '';
  act('check');
  if (expanded.value) void versions();
}
function outside(e: PointerEvent) {
  if (!container.value?.contains(e.target as Node)) open.value = false;
}
function dismiss() {
  open.value = false;
  trigger.value?.focus();
}
function escape(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) {
    e.stopPropagation();
    dismiss();
  }
}
function more() {
  expanded.value = !expanded.value;
  if (expanded.value) void versions();
}
async function copy() {
  try {
    await navigator.clipboard.writeText(command.value);
    copied.value = true;
    clearTimeout(copyTimer);
    copyTimer = setTimeout(() => (copied.value = false), 1800);
  } catch {
    error.value = t('请选中命令后复制');
  }
}
watch([selected, tab], () => {
  copied.value = false;
});
onMounted(() => {
  document.addEventListener('pointerdown', outside);

});
onUnmounted(() => {
  clearTimeout(copyTimer);
  document.removeEventListener('pointerdown', outside);

});
</script>
<template>
  <div class="version-badge" ref="container" @keydown.esc="escape">
    <button
      ref="trigger"
      type="button"
      class="v-trigger"
      :class="{ available: v.latest }"
      :title="v.current"
      :aria-expanded="open"
      aria-controls="version-popover"
      :aria-label="t('当前版本') + ' ' + v.current"
      @click="toggle"
    >
      <span>{{ displayVersion || t('版本') }}</span
      ><i v-if="v.latest"></i>
    </button>
    <Transition name="version-popup" @before-leave="el => el.setAttribute('inert', '')">
      <section
        v-if="open"
        id="version-popover"
        class="popover"
        :class="{ wide: expanded }"
        :aria-label="t('当前版本')"
      >
        <header>
          <strong>{{ t('当前版本') }}</strong
          ><button type="button" class="icon-btn" :aria-label="t('检查更新')" :title="t('检查更新')" :disabled="v.busy" @click="refresh">
            <UiIcon name="refresh" />
          </button>
          <CloseButton @click="dismiss" />
        </header>
        <div class="v-body">
          <div class="v-summary">
            <div class="v-number">
              <b :title="v.current">{{ displayVersion || '…' }}</b
              ><span v-if="v.state === 'current'" class="tick">✓</span>
            </div>
            <div v-if="localBuild" class="build-id" :title="v.current">{{ t('本地构建') }} · {{ localBuild[2] }}</div>
            <p :title="v.message">{{ summary }}</p>
            <a
              :href="v.url || 'https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases'"
              target="_blank"
              rel="noopener noreferrer"
              ><svg viewBox="0 0 24 24" fill="currentColor" stroke="none">
                <path
                  d="M12 .8a11.3 11.3 0 0 0-3.57 22.02c.56.1.77-.24.77-.54v-2.1c-3.14.68-3.8-1.33-3.8-1.33-.51-1.3-1.25-1.64-1.25-1.64-1.03-.7.08-.69.08-.69 1.14.08 1.73 1.17 1.73 1.17 1.02 1.73 2.65 1.23 3.3.94.1-.73.4-1.23.72-1.51-2.51-.29-5.15-1.26-5.15-5.6 0-1.23.45-2.24 1.17-3.03-.12-.29-.51-1.44.11-3 0 0 .96-.31 3.1 1.16a10.8 10.8 0 0 1 5.64 0c2.16-1.47 3.1-1.16 3.1-1.16.62 1.56.23 2.71.11 3 .74.79 1.17 1.8 1.17 3.03 0 4.35-2.65 5.3-5.18 5.58.41.36.77 1.05.77 2.12v3.06c0 .3.2.65.78.54A11.31 11.31 0 0 0 12 .8Z"
                /></svg
              >{{ t('查看发布') }}</a
            >
          </div>
          <p v-if="status" class="status" role="status">{{ t(status) }} {{ v.maintenance.target }}</p>
          <button v-if="managed && v.latest && !pending" class="cta" :disabled="v.busy" @click="act('update')">
            {{ t('升级') }} {{ v.latest }}
          </button>
          <button
            v-if="managed"
             :class="v.maintenance.phase === 'ready' ? 'cta' : 'btn restart-action'"
            :disabled="v.busy"
            @click="act('restart')"
          >
            {{ t('立即重启') }}
          </button>
          <div class="history">
            <button class="disclose" aria-controls="version-history" :aria-expanded="expanded" @click="more">
              <span>◷ &nbsp;{{ t('版本回退') }}</span
              ><UiIcon name="chevron-down" :class="{ up: expanded }" />
            </button>
            <div id="version-history" class="history-fold" :class="{ expanded }" :inert="!expanded">
              <div class="history-content">
                <p v-if="loading">{{ t('加载中…') }}</p>
                <p v-else-if="error" class="history-error" role="alert">
                  {{ error }} <button class="text-btn" @click="versions">{{ t('重试') }}</button>
                </p>
                <p v-else-if="!entries.length">{{ t('没有可回退的正式版本') }}</p>
                <template v-else
                  ><fieldset>
                    <legend>{{ t('选择要回退到的版本（近 3 个版本）') }}</legend>
                    <label
                      v-for="item in entries"
                      :key="item.version"
                      :class="{ chosen: selected === item.version }"
                      ><input
                        type="radio"
                        name="panel-rollback"
                        v-model="selected"
                        :value="item.version"
                        :disabled="pending || v.busy"
                      /><span>{{ item.version }}</span
                      ><time>{{ new Date(item.published_at).toLocaleDateString(dateLocale) }}</time></label
                    >
                  </fieldset>
                  <template v-if="selected"
                    ><p>{{ t('手动回退方式') }}</p>
                    <div class="snippet">
                      <div class="snippet-head">
                        <div class="tabs">
                          <button
                            v-for="key in ['script', 'docker'] as const"
                            :key="key"
                            :aria-pressed="tab === key"
                            @click="tab = key"
                          >
                            {{ key === 'script' ? t('脚本部署') : 'Docker' }}
                          </button>
                        </div>
                        <button class="copy" @click="copy">
                          <svg viewBox="0 0 24 24">
                            <rect x="8" y="8" width="12" height="12" rx="2" />
                            <path d="M15 5H5v10" /></svg
                          >{{ t(copied ? '已复制' : '复制') }}
                        </button>
                      </div>
                      <pre tabindex="0">{{ command }}</pre>
                    </div>
                    <p class="warning">
                      <span aria-hidden="true">⚠</span
                      >{{ t('回退将下载所选版本并替换当前程序，完成后需重启服务。') }}
                    </p>
                    <button
                      class="cta"
                      :disabled="!managed || v.busy || pending"
                      @click="act('rollback', selected)"
                    >
                      ◷ &nbsp;{{ t('回退到') }} {{ selected }}
                    </button>
                  </template></template
                >
              </div>
            </div>
          </div>
        </div>
      </section>
    </Transition>
  </div>
</template>
<style scoped>
.version-badge {
  position: relative;
  min-width: 0;
}
.version-badge button {
  font: inherit;
  cursor: pointer;
}
.v-trigger {
  display: flex;
  align-items: center;
  gap: 6px;
  width: fit-content;
  max-width: 136px;
  border: 0;
  border-radius: 7px;
  padding: 3px 8px;
  line-height: 16px;
  background: var(--surface-3);
  color: var(--text-2);
  font-size: 12px !important;
}
.v-trigger:hover, .v-trigger[aria-expanded="true"] {
  background: color-mix(in srgb, var(--surface-3) 90%, var(--text-2));
}
.v-trigger.available { background: var(--accent-soft); color: var(--accent-text); }
.v-trigger span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.v-trigger i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #f59e0b;
}
.popover {
  --ink: #111827;
  --sub: #667085;
  --faint: #98a2b3;
  --edge: #e4e7ec;
  --soft: #f8fafc;
  --paper: white;
  --chosen: #fffbeb;
  --gold: #f59e0b;
  position: absolute;
  left: 0;
  top: calc(100% + 8px);
  width: 256px;
  max-width: calc(100vw - var(--brand-text-inset) - 12px);
  max-height: calc(100dvh - 78px);
  overflow: auto;
  z-index: 80;
  background: var(--paper);
  color: var(--ink);
  border: 1px solid var(--edge);
  border-radius: 12px;
  box-shadow: 0 8px 24px #10182819;
  line-height: 1.45;
  font-weight: 400;
  text-align: left;
  white-space: normal;
  transform-origin: top left;
  transition: width 200ms ease-in-out;
}
.version-popup-enter-active, .version-popup-leave-active {
  transition: transform 200ms ease-in-out, opacity 200ms ease-in-out, width 200ms ease-in-out;
}
.version-popup-enter-from, .version-popup-leave-to {
  opacity: 0;
  transform: translateY(-4px) scale(.95);
}
.popover.wide {
  width: 320px;
}
:global(:root:not([data-theme='light'])) .popover {
  --ink: #f1f5f9;
  --sub: #cbd5e1;
  --faint: #a4afc0;
  --edge: #394151;
  --soft: #242a35;
  --paper: #1d222c;
  --chosen: #382d1c;
}
.popover header {
  position: static;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--edge);
  background: none;
  height: auto;
}
.popover header .close-button { margin: 0 }
.popover header strong {
  margin-inline-end: auto;
  font-size: 14px;
  font-weight: 500;
}
.v-body {
  padding: 15px 16px;
}
.popover button:not(.cta) {
  background: none;
  border: 0;
  color: var(--sub);
}
.popover svg {
  width: 15px;
  height: 15px;
  flex: none;
}
.popover svg:not([fill]) {
  stroke: currentColor;
  fill: none;
  stroke-width: 1.7;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.icon-btn {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  margin-block: -3px;
  border-radius: 7px;
}
.icon-btn .ui-icon { width: 17px; height: 17px; }
.icon-btn:disabled { opacity: .5; cursor: default; }
.v-summary {
  text-align: center;
}
.v-number {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 7px;
}
.v-number b {
  font-size: 24px;
  line-height: 1.35;
  overflow-wrap: anywhere;
}
.build-id {
  margin-top: 2px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--sub);
}
.history-error { display: flex; align-items: center; justify-content: space-between; padding: 0 8px; }
.history-error .text-btn { padding: 4px; font-weight: 500; }
.icon-btn:hover, .disclose:hover, .history-error .text-btn:hover { background: var(--soft); border-radius: 6px; }
.tick {
  background: #dcfce7;
  color: #15803d;
  border-radius: 50%;
  width: 20px;
  height: 20px;
  display: grid;
  place-items: center;
  font-size: 12px;
}
.popover p,
.popover legend {
  color: var(--faint);
  font-size: 12px;
  margin: 8px 0;
}
.v-summary p {
  margin: 3px 0 18px;
  color: var(--sub);
}
.v-summary a {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  color: var(--sub);
  text-decoration: none;
}
.history {
  border-top: 1px solid var(--edge);
  margin-top: 16px;
  padding-top: 6px;
}
.disclose {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 9px;
  font-size: 12px !important;
}
.disclose .ui-icon { width: 15px; height: 15px; transition: transform 200ms ease-in-out }
.history-fold {
  display: grid;
  grid-template-rows: 0fr;
  opacity: 0;
  transition: grid-template-rows 200ms ease-in-out, opacity 200ms ease-in-out;
}
.history-fold.expanded { grid-template-rows: 1fr; opacity: 1 }
.history-content { min-height: 0; overflow: hidden }
.history-content :focus-visible { outline-offset: -2px }
.up {
  transform: rotate(180deg);
}
fieldset {
  padding: 0;
  margin: 0;
  border: 0;
  min-width: 0;
}
.popover legend {
  padding: 0 2px;
}
.history label {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 12px;
  margin-bottom: 7px;
  border: 1px solid var(--edge);
  border-radius: 7px;
  color: var(--sub);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}
.history label.chosen {
  border-color: #fbbf24;
  background: var(--chosen);
  color: #bd5a07;
}
.history input {
  width: 14px;
  height: 14px;
  min-width: 14px;
  margin: 0;
  accent-color: var(--gold);
}
.history input[type=radio]{appearance:none;border:1px solid #cbd5e1;border-radius:50%;background:var(--paper);padding:0;display:grid;place-content:center}
.history input[type=radio]:checked{border-color:#f59e0b}
.history input[type=radio]:checked::after{content:'';width:6px;height:6px;border-radius:50%;background:#f59e0b}
.history time {
  margin-left: auto;
  font-size: 11px;
  color: var(--faint);
  font-weight: 400;
}
.snippet {
  border: 1px solid var(--edge);
  border-radius: 8px;
  overflow: hidden;
  background: var(--soft);
}
.snippet-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 9px;
  border-bottom: 1px solid var(--edge);
  background: color-mix(in srgb, var(--soft) 94%, var(--ink));
}
.tabs {
  display: inline-flex;
  gap: 2px;
}
.snippet button {
  font-size: 11px;
  padding: 4px 7px;
}
.snippet button[aria-pressed='true'] {
  border-radius: 4px;
  background: var(--paper);
  box-shadow: 0 1px 3px #0001;
}
.copy {
  display: flex;
  align-items: center;
  gap: 4px;
}
.copy svg {
  width: 12px;
}
.snippet pre {
  margin: 0;
  padding: 10px;
  font: 11px/1.55 var(--mono);
  color: var(--sub);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.popover .warning {
  display: flex;
  gap: 6px;
  color: #c36509;
  font-size: 12px;
}
.cta {
  width: 100%;
  border: 0;
  background: #ee9c23;
  color: #fff;
  border-radius: 8px;
  padding: 10px;
  font-weight: 600 !important;
}
.cta:disabled {
  opacity: 0.55;
}
.popover .status {
  color: var(--sub);
}
</style>
