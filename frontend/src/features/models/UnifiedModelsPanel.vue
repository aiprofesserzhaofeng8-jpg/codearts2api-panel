<script setup lang="ts">
import CloseButton from '../../components/CloseButton.vue';
import { brandIcon, brandIconStyle } from '../accounts/brands';
import UiIcon from '../../components/UiIcon.vue';
import DefaultModelsPanel from './DefaultModelsPanel.vue';
import SourceStatusPanel from './SourceStatusPanel.vue';
import { computed, onMounted, ref, watch } from 'vue';
import { api, isAbortError } from '../../api/client';
import { channelLabel } from '../../shared/channel-label';
import { serverState } from '../../shared/read-model';
import { refresh } from '../../shared/refresh';
import { copyText } from '../../shared/dom';
import { t as tr, dateLocale } from '../../i18n';
import { canonicalSource, compatibilityAliases, editError, parseMigrationReport, reloadUnifiedModels, routingRevision, unifiedModels, type MigrationReport, type ModelPolicy, type UnifiedDetail, type UnifiedModel } from '../../shared/unified-models';
import { chatControl, type ReasoningCapability } from './reasoning';
const reasoningCaps = ref<Record<string, ReasoningCapability | null>>({});
const reasoningMode = ref('legacy'), reasoningDefault = ref('');
const reasoningSources = computed(() => sources.value.filter(s => s.enabled && chatControl(reasoningCaps.value[s.id])));
const reasoningLevels = computed(() => [...new Set(reasoningSources.value.flatMap(s => chatControl(reasoningCaps.value[s.id])?.effort_levels ?? []))]);
const effectiveReasoningSources = computed(() => reasoningSources.value.filter(s => !reasoningDefault.value || chatControl(reasoningCaps.value[s.id])?.effort_levels.includes(reasoningDefault.value)));
const excludedReasoningSources = computed(() => sources.value.filter(s => s.enabled && !effectiveReasoningSources.value.some(r => r.id === s.id)));
const dialog = ref<HTMLDialogElement>(), error = ref(''), listError = ref(''), busy = ref(false), loading = ref(false), draft = ref<UnifiedModel>(), detail = ref<UnifiedDetail>();
const name = ref(''), enabled = ref(true), sources = ref<Array<{
    id: string;
    enabled: boolean;
}>>([]), policyEnabled = ref(false), policy = ref<Partial<ModelPolicy>>({});
const showCompatibility = ref(false);
const expected = ref(0), search = ref(''), testing = ref(''), report = ref<MigrationReport>(), reportError = ref('');
const probeResults = ref<Record<string, {
    ok: boolean;
    message: string;
    time: string;
}>>({});
let epoch = 0;
const rawModels = computed(() => (serverState.data?.models ?? []).filter(m => m.source !== 'alias'));
const available = computed(() => new Map(rawModels.value.map(m => [canonicalSource(m.id), m])));
const filtered = computed(() => unifiedModels.value.filter(m => (showCompatibility.value || !compatibilityAliases.value[m.id]) && m.name.toLowerCase().includes(search.value.toLowerCase())));
const duplicate = computed(() => !draft.value ? unifiedModels.value.find(m => m.name.toLowerCase() === name.value.toLowerCase()) : undefined);
const fields = [['context_window', '推荐上下文'], ['max_output_tokens', '最大输出'], ['reserve_tokens', '压缩预留'], ['keep_recent_tokens', '保留近期历史'], ['trigger_tokens', '压缩触发值'], ['summary_max_tokens', '摘要输出预算']] as const;
async function load() { loading.value = true; listError.value = ''; try {
    await reloadUnifiedModels();
}
catch (e) {
    if (!isAbortError(e))
        listError.value = editError(e);
}
finally {
    loading.value = false;
} }
onMounted(load);
watch(() => serverState.data?.settings?.model_routing_revision, value => { if (value && value !== routingRevision.value)
    void load(); });
function close() { if (busy.value || testing.value)
    return; epoch++; dialog.value?.close(); }
function resetEditorView() {
    dialog.value?.querySelectorAll('details[open]').forEach(node => node.removeAttribute('open'));
    dialog.value?.querySelector('.modal-body')?.scrollTo(0, 0);
}
async function open(model?: UnifiedModel) {
    const current = ++epoch;
    loading.value = true;
    listError.value = '';
    try {
        await reloadUnifiedModels();
        const value = model ? await api<UnifiedDetail>('/admin/api/unified-models/' + model.id) : undefined;
        if (current !== epoch)
            return;
        const metadata = await api<{ reasoning_capabilities?: Record<string, ReasoningCapability | null> }>('/admin/api/model-policies');
        if (current !== epoch) return;
        reasoningCaps.value = metadata.reasoning_capabilities ?? {};
        reasoningMode.value = value?.client_policy?.reasoning_policy?.mode || 'legacy';
        reasoningDefault.value = value?.client_policy?.reasoning_policy?.default_effort || '';
        detail.value = value;
        draft.value = value?.model;
        name.value = value?.model.name ?? '';
        enabled.value = value?.model.enabled ?? true;
        sources.value = structuredClone(value?.model.sources ?? []);
        const savedPolicy = value?.client_policy;
        const limits = savedPolicy && !('inherit_limits' in savedPolicy) ? savedPolicy : undefined;
        policyEnabled.value = !!limits;
        policy.value = { ...limits };
        expected.value = value?.routing_revision ?? routingRevision.value;
        error.value = '';
        if (!dialog.value?.open)
            dialog.value?.showModal();
    }
    catch (e) {
        if (!isAbortError(e))
            listError.value = editError(e);
    }
    finally {
        loading.value = false;
    }
}
function addSource(id: string) { if (id && !sources.value.some(s => s.id === id))
    sources.value.push({ id, enabled: true }); }
async function save() {
    if (busy.value)
        return;
    if (!name.value || /[\s/]/.test(name.value) || new TextEncoder().encode(name.value).length > 200 || sources.value.length < 1 || sources.value.length > 16) {
        error.value = tr('公开名称不能为空或包含空白、斜线，并选择 1–16 个来源。');
        return;
    }
    if (duplicate.value) { error.value = tr('此名称已存在，请编辑已有模型并追加来源。'); return; }
    const partitions = sources.value.map(s => s.id.startsWith('codearts/') ? 'codearts' : s.id.split('/').slice(0, 2).join('/'));
    if (new Set(partitions).size !== partitions.length) {
        error.value = tr('每个平台和地区只能绑定一个来源型号。');
        return;
    }
    let clientPolicy: UnifiedDetail['client_policy'] = null;
    const reasoning = { mode: reasoningMode.value as 'legacy' | 'validated', default_effort: reasoningMode.value === 'validated' ? reasoningDefault.value : '' };
    if (policyEnabled.value) {
        if (fields.some(([key]) => !Number.isSafeInteger(Number(policy.value[key])) || Number(policy.value[key]) <= 0)) {
            error.value = tr('请填写有效整数参数');
            return;
        }
        clientPolicy = { ...policy.value, ...Object.fromEntries(fields.map(([key]) => [key, Number(policy.value[key])])), summary_enabled: false, summary_retry: false, disable_summary_thinking: false, summary_fallback_model: '', source: policy.value.source || tr('管理员公共建议；以来源已验证边界为限'), reasoning_policy: reasoning } as ModelPolicy;
    } else if (reasoning.mode === 'validated') {
        clientPolicy = { inherit_limits: true, reasoning_policy: { ...reasoning, mode: 'validated' } };
    }
    busy.value = true;
    error.value = '';
    try {
        const body = { name: name.value, enabled: enabled.value, sources: sources.value, client_policy: clientPolicy, expected_routing_revision: expected.value, ...(draft.value ? { expected_revision: draft.value.revision } : {}) };
        const saved=await api<UnifiedDetail>('/admin/api/unified-models' + (draft.value ? '/' + draft.value.id : ''), { method: draft.value ? 'PUT' : 'POST', body });
        if(!saved?.model || saved.model.name!==name.value || !/^um_[0-9a-f]{32}$/.test(saved.model.id) || !saved.model.revision || !saved.routing_revision)throw new Error(tr('保存结果未确认，请重新读取核对。'));
        dialog.value?.close();
        await load();
        await refresh();
    }
    catch (e) {
        if (!isAbortError(e))
            error.value = editError(e);
    }
    finally {
        busy.value = false;
    }
}
async function remove(model: UnifiedModel) {
    if (busy.value || !confirm(tr('确定删除统一模型') + ' ' + model.name + '？'))
        return;
    busy.value = true;
    listError.value = '';
    try {
        await api('/admin/api/unified-models/' + model.id, { method: 'DELETE', body: { expected_revision: model.revision, expected_routing_revision: routingRevision.value } });
        await load();
        await refresh();
    }
    catch (e) {
        if (!isAbortError(e))
            listError.value = editError(e);
    }
    finally {
        busy.value = false;
    }
}
async function probe(id: string) {
    if (testing.value || busy.value || !confirm(tr('测活会发起一次真实文本请求并消耗额度，是否继续？')))
        return;
    testing.value = id;
    error.value = '';
    try {
        const result = await api<{
            results: Array<{
                model: string;
                ok: boolean;
                error?: string;
            }>;
        }>('/admin/api/models/probe', { method: 'POST', body: { models: [id] } });
        const row = result.results?.find(x => canonicalSource(x.model) === id);
        probeResults.value[id] = { ok: row?.ok === true, message: row?.ok ? tr('文本测活成功') : row?.error || tr('上游未返回测活结果'), time: new Date().toLocaleString(dateLocale) };
    }
    catch (e) {
        if (!isAbortError(e))
            probeResults.value[id] = { ok: false, message: editError(e), time: new Date().toLocaleString(dateLocale) };
    }
    finally {
        testing.value = '';
    }
}
async function readReport(event: Event) {
    reportError.value = '';
    const file = (event.target as HTMLInputElement).files?.[0];
    if (!file)
        return;
    try {
        if (file.size > 1 << 20)
            throw new Error(tr('迁移报告不能超过 1 MiB'));
        report.value = parseMigrationReport(await file.text());
    }
    catch (e) {
        report.value = undefined;
        reportError.value = editError(e);
    }
    (event.target as HTMLInputElement).value = '';
}
function reread() { if (draft.value && confirm(tr('重新读取将丢弃当前草稿，是否继续？')))
    void open(draft.value); }
const referenceLabels={group_grant:'分组授权',group_default:'分组默认',client_default:'客户端推荐',global_default:'全局默认'} as const;
</script>
<template>
  <div class="card unified-panel">
    <div class="card-head">
      <h2>{{tr('统一模型')}}</h2>
      <div class="card-actions">
        <button id="reloadUnifiedModels" class="btn" :disabled="loading||busy" @click="load">{{tr('重新读取')}}</button>
        <button id="addUnifiedModel" class="btn primary" :disabled="loading||busy" @click="open()">{{tr('创建统一模型')}}</button>
      </div>
    </div>
    <div class="unified-toolbar">
      <input v-model="search" type="search" :placeholder="tr('搜索统一名称')" :aria-label="tr('搜索统一名称')">
      <span class="hint">{{filtered.length}} {{tr('个模型')}}</span>
      <label class="check"><input v-model="showCompatibility" type="checkbox">{{tr('显示旧名称兼容入口')}}</label>
    </div>
    <p v-if="listError" class="err-text" role="alert">{{listError}}</p>
    <div class="table-wrap">
      <table class="admin-record-table">
        <thead>
          <tr>
            <th>{{tr('公开名称')}}</th>
            <th>{{tr('来源')}}</th>
            <th>{{tr('状态')}}</th>
            <th>{{tr('操作')}}</th>
          </tr>
        </thead>
        <tbody id="unifiedModels">
          <tr v-for="model in filtered" :key="model.id">
            <td class="mono">{{model.name}} <button class="btn row-action row-icon-only row-copy" :title="tr('复制')" :aria-label="tr('复制')+' '+model.name" @click="copyText(model.name,tr('已复制'))"></button><small v-if="compatibilityAliases[model.id]" class="hint"> → {{compatibilityAliases[model.id]}}</small></td>
            <td>
              <button type="button" class="source-toggle" :popovertarget="'source-list-'+model.id">
                {{tr('已启用来源')}} {{model.sources.filter(s=>s.enabled).length}} / {{model.sources.length}}
              </button>
              <div :id="'source-list-'+model.id" popover="auto" class="source-list">
                <div v-for="source in model.sources" :key="source.id" class="mono">
                  {{channelLabel(source.id)}} <span v-if="!source.enabled" class="badge">{{tr('停用')}}</span>
                </div>
              </div>
              <span v-if="model.sources.some(s=>!available.has(s.id))" class="badge warn">{{tr('目录缺失')}}</span>
            </td>
            <td>
              <span :class="['badge',model.enabled?'ok':'warn']">{{model.enabled?tr('启用'):tr('停用')}}</span>
            </td>
            <td class="actions-cell">
              <button class="btn xs row-action row-edit" :disabled="busy||loading" @click="open(model)">{{tr('编辑')}}</button>
              <button class="btn xs row-action row-delete danger" :disabled="busy||loading" @click="remove(model)">{{tr('删除')}}</button>
            </td>
          </tr>
          <tr v-if="!filtered.length">
            <td colspan="4" class="empty">{{tr('尚未配置统一模型，可从下方原始目录选择来源。')}}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <details class="unified-help">
      <summary>{{tr('迁移报告与冲突定位')}}</summary>
        <p class="hint">{{tr('旧分组映射已迁移为全局定义与固定来源授权。升级前请用 -check-state-migration 生成检查报告；此处只在本机读取报告，不上传状态或凭据。')}}</p><p class="hint">{{tr('离线报告仅反映生成时的配置，不代表当前实例状态。')}}</p>
      <label>{{tr('读取迁移报告')}}<input id="migrationReport" type="file" accept="application/json,.json" @change="readReport">
      </label>
      <p v-if="reportError" class="err-text" role="alert">{{reportError}}</p>
      <div v-if="report" id="migrationReportResult">
        <p>{{report.from_schema}} → {{report.to_schema}} · {{report.ready?tr('检查通过'):tr('存在冲突')}} · {{report.definitions}} {{tr('个统一模型')}}</p>
        <div v-for="(issue,index) in [...report.conflicts,...report.warnings]" :key="index" class="unified-issue">
          <strong>{{issue.model_name}} · {{issue.reason}}</strong>
          <div>{{issue.field_path}} · {{issue.group_ids.join(', ')}}</div>
          <p>{{issue.message}}</p>
        </div>
      </div>
    </details>
  </div>
  <DefaultModelsPanel @applied="load" />
  <dialog ref="dialog" id="unifiedModelDialog" class="modal unified-modal" aria-labelledby="unifiedModelTitle" @cancel.prevent="close" @close="resetEditorView">
    <form @submit.prevent="save">
      <header class="modal-head editor-head">
        <div class="editor-identity">
          <h2 id="unifiedModelTitle" :class="{ eyebrow: draft }">{{tr(draft ? '编辑统一模型' : '创建统一模型')}}</h2>
          <input v-if="draft" class="model-name" :value="name" :title="name" readonly :aria-label="tr('公开名称')">
        </div>
        <label class="check model-enabled"><input :disabled="busy || !!testing" id="unifiedModelEnabled" v-model="enabled" type="checkbox">{{tr('启用统一模型')}}</label>
        <CloseButton class="model-close" :disabled="busy || !!testing" @click="close" />
      </header>

      <div class="modal-body">
        <fieldset :disabled="busy || !!testing" class="unified-fieldset">
          <div v-if="!draft" class="field">
            <label for="unifiedModelName">{{tr('公开名称')}}</label>
            <input id="unifiedModelName" v-model="name" maxlength="200" required placeholder="deepseek-4.1-flash">
            <p class="hint">{{tr('创建后无法更改名称，可与原始型号同名。')}}</p>
          </div>

          <section class="editor-section">
            <h3>{{tr('思考设置')}}</h3>
            <div class="editor-fields">
              <div class="field">
                <label for="unifiedReasoningMode">{{tr('思考控制')}}</label>
                <select id="unifiedReasoningMode" v-model="reasoningMode">
                  <option value="legacy">{{tr('兼容转发')}}</option>
                  <option value="validated" :disabled="!reasoningSources.length">{{tr('已验证控制')}}</option>
                </select>
              </div>
              <div class="field">
                <label for="unifiedReasoningDefault">{{tr('默认思考档位')}}</label>
                <select id="unifiedReasoningDefault" :disabled="reasoningMode!=='validated'"
                  :value="reasoningMode==='validated' ? reasoningDefault : ''"
                  @change="reasoningDefault=($event.target as HTMLSelectElement).value">
                  <option value="">{{tr('跟随上游')}}</option>
                  <option v-for="level in reasoningMode==='validated' ? reasoningLevels : []" :key="level" :value="level">{{level}} · {{reasoningSources.filter(s => chatControl(reasoningCaps[s.id])?.effort_levels.includes(level)).length}} {{tr('个兼容来源')}}</option>
                </select>
              </div>
            </div>
            <p v-if="reasoningMode==='legacy' && !reasoningSources.length" class="hint">{{tr(sources.length ? '当前启用的来源没有已验证的思考档位。' : '选择来源后可查看支持的思考档位。')}}</p>
            <details v-if="reasoningMode==='validated'" class="reasoning-evidence">
              <summary>{{tr('兼容来源')}} · {{effectiveReasoningSources.length}} / {{sources.filter(s=>s.enabled).length}}</summary>
              <p class="hint">{{tr(reasoningDefault ? '未指定档位时使用以下兼容来源；客户端显式档位会重新筛选。' : '携带思考控制时仅使用以下来源；未携带控制且未设默认档位时保持原路由。')}}</p>
              <p v-for="source in effectiveReasoningSources" :key="source.id" class="mono">{{source.id}} · {{chatControl(reasoningCaps[source.id])?.effort_levels.join(' / ')}} · {{chatControl(reasoningCaps[source.id])?.evidence?.checked_at}}</p>
              <p v-for="source in excludedReasoningSources" :key="source.id" class="muted">{{source.id}} · {{tr(reasoningDefault ? '此默认档位将排除此来源' : '思考控制请求将排除此来源')}}</p>
            </details>
          </section>

          <section class="editor-section">
            <div class="binding-head">
              <h3><label for="unifiedSourceSelect">{{tr('原始来源')}}</label><span class="model-count">{{sources.length}} / 16</span></h3>
              <select id="unifiedSourceSelect" value="" @change="addSource(($event.target as HTMLSelectElement).value);($event.target as HTMLSelectElement).value=''">
                <option value="">{{tr('从模型目录选择来源')}}</option>
                <option v-for="[id,m] in available" :key="id" :value="id" :disabled="sources.some(s=>s.id===id)">{{id.startsWith('custom/') ? channelLabel(id) : id + ' · ' + m.name}}</option>
              </select>
            </div>
            <p class="hint">{{tr(available.size ? '同一平台和地区限一个来源，自定义渠道按渠道 ID 区分。' : '原始目录为空，请先添加账号并刷新模型清单。')}}</p>
            <div v-if="sources.length" id="unifiedSourceRows">
              <article v-for="(source,index) in sources" :key="source.id" class="unified-source">
                <div class="source-head">
                  <div class="source-identity">
                    <span class="source-mark" :style="brandIconStyle(source.id.split('/')[0])"><img :src="brandIcon(source.id.split('/')[0])" alt="" width="20" height="20"></span>
                    <strong class="mono">{{channelLabel(source.id)}}</strong>
                  </div>
                  <label class="check"><input v-model="source.enabled" type="checkbox" :aria-label="source.id+' '+tr('启用来源')">{{tr('启用来源')}}</label>
                </div>
                <div class="source-actions">
                  <span :class="['catalog-state', available.has(source.id) ? 'present' : 'missing']">{{tr(available.has(source.id) ? '目录存在' : '目录缺失，配置保留')}}</span>
                  <button v-if="!source.id.startsWith('custom/')" type="button" class="btn xs" :disabled="!available.has(source.id)" @click="probe(source.id)">{{testing===source.id ? tr('测活中…') : tr('测活')}}</button>
                  <button type="button" class="btn xs ghost" @click="sources.splice(index,1)">{{tr('移除')}}</button>
                </div>
                <SourceStatusPanel v-for="status in detail?.source_status.filter(s=>s.id===source.id)" :key="status.id" :status="status" />
                <p v-if="probeResults[source.id]" role="status" :class="probeResults[source.id].ok ? 'probe-ok' : 'err-text'">{{tr('本页文本测活')}}: {{probeResults[source.id].message}} · {{probeResults[source.id].time}}</p>
              </article>
            </div>
          </section>

          <div class="editor-disclosures">
            <details class="model-policy">
              <summary><strong>{{tr('上下文与输出')}}</strong><span>{{tr(policyEnabled ? '自定义' : '按来源合并')}}</span><UiIcon name="chevron-down" /></summary>
              <label class="check"><input id="unifiedPolicyEnabled" v-model="policyEnabled" type="checkbox">{{tr('自定义上下文与输出')}}</label>
              <template v-if="policyEnabled">
                <div class="editor-fields">
                  <div v-for="[key,label] in fields" :key="key" class="field">
                    <label :for="'unifiedPolicy-'+key">{{tr(label)}}</label>
                    <input :id="'unifiedPolicy-'+key" v-model.number="policy[key]" type="number" min="1" step="1" required>
                  </div>
                </div>
                <p class="hint">{{tr('公共建议不能超过任何启用来源的已验证边界；来源缺少资料时请先编辑原始策略。')}}</p>
              </template>
            </details>
            <details v-if="detail?.references.length" class="model-references">
              <summary><strong>{{tr('引用此模型的配置')}}</strong><span>{{detail.references.length}}</span><UiIcon name="chevron-down" /></summary>
              <p v-for="(reference,index) in detail.references" :key="index">{{tr(referenceLabels[reference.kind])}} · {{reference.name}} <small class="muted">{{reference.group_id}}</small></p>
              <p class="hint">{{tr('引用仍存在时不能删除模型或被固定授权引用的来源；可先禁用来源。')}}</p>
            </details>
          </div>
          <button v-if="duplicate" type="button" class="btn" @click="open(duplicate)">{{tr('编辑已有模型并添加来源')}}</button>
        </fieldset>
      </div>

      <footer>
        <p v-if="error" id="unifiedModelError" class="err-text" role="alert">{{error}}</p>
        <div class="modal-actions">
          <button v-if="draft" type="button" class="btn ghost reload-model" :disabled="busy || !!testing" @click="reread"><UiIcon name="refresh" />{{tr('重新读取')}}</button>
          <button type="button" class="btn" :disabled="busy || !!testing" @click="close">{{tr('取消')}}</button>
          <button id="unifiedModelSave" :disabled="busy || !!testing" class="btn primary" type="submit">{{busy ? tr('保存中…') : tr(draft ? '保存统一模型' : '创建统一模型')}}</button>
        </div>
      </footer>
    </form>
  </dialog>
</template>
<style scoped>
#unifiedModelDialog { width: min(704px, calc(100vw - 24px)); max-height: min(90dvh, 880px); overflow: hidden }
#unifiedModelDialog form { display: flex; flex-direction: column; max-height: inherit }
#unifiedModelDialog .modal-body { overflow-y: auto; min-height: 0; padding: 16px 24px 0 }
#unifiedModelDialog .unified-fieldset { display: grid; gap: 18px; overflow-wrap: anywhere }
#unifiedModelDialog .editor-head { align-items: flex-start; flex: none; padding: 20px 24px 16px }
.editor-identity { flex: 1; min-width: 0 }
#unifiedModelDialog .editor-head h2.eyebrow { color: var(--text-2); font-size: 13px; font-weight: 500; margin-bottom: 5px }
#unifiedModelName { font-family: var(--mono) }
#unifiedModelDialog .model-name {
  background: transparent; border: 0; border-radius: 0; padding: 0; height: 34px;
  font: 600 24px/1.3 var(--mono); letter-spacing: -.04em; text-overflow: ellipsis;
}
#unifiedModelDialog .model-name:focus-visible { outline: 2px solid var(--accent) }
.editor-head .model-close { margin-inline-start: 0 }
#unifiedModelDialog .editor-head .model-enabled { align-self: center; margin-left: auto; flex: none }
#unifiedModelDialog .hint { margin: 0; line-height: 1.6 }
#unifiedModelDialog .check { margin: 0; align-items: center; width: fit-content }
#unifiedModelDialog .check input { margin: 0 }
#unifiedModelDialog h3 { display: flex; align-items: center; gap: 10px; margin: 0; font-size: 15px; line-height: 1.5 }
.editor-section { display: grid; gap: 10px; min-width: 0 }
.editor-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px }
.editor-fields select:disabled { color: var(--text-3); cursor: default; background-color: var(--surface-2) }
.binding-head, .source-head, .source-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 12px }
.binding-head, .source-head { justify-content: space-between }
.binding-head select { width: min(100%, 218px) }
.model-count { font: 12px var(--mono); color: var(--text-2); font-variant-numeric: tabular-nums }
#unifiedSourceRows { border: 1px solid var(--line); border-radius: 10px; background: var(--surface-2) }
.unified-source { padding: 14px 16px; display: grid; gap: 8px }
.unified-source + .unified-source { border-top: 1px solid var(--line) }
.source-identity { display: flex; align-items: center; gap: 10px; min-width: 0; flex: 1 1 180px }
.source-mark { display: grid; place-items: center; flex: none; width: 30px; height: 30px; border-radius: 8px; background: var(--brand-tint) }
.source-mark img { object-fit: contain }
.source-head strong { min-width: 0; white-space: normal; overflow-wrap: anywhere; font-size: 14px }
.source-actions { gap: 6px }
.catalog-state { display: inline-flex; align-items: center; gap: 6px; margin-right: auto; font-size: 12px }
.catalog-state::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; flex: none }
.present, .probe-ok { color: var(--ok) }
.missing { color: var(--warn) }
.unified-source p[role=status] { font-size: 13px; margin: 0 }
#unifiedModelDialog .reasoning-evidence { margin: 0; font-size: 13px; color: var(--text-2) }
.reasoning-evidence summary { font-weight: 500; width: fit-content }
.reasoning-evidence p { margin: 6px 0 }
.editor-disclosures { border-top: 1px solid var(--line) }
#unifiedModelDialog .editor-disclosures details { margin: 0 }
.editor-disclosures details + details { border-top: 1px solid var(--line) }
.editor-disclosures details[open] { padding-bottom: 14px }
.editor-disclosures summary { display: flex; align-items: center; gap: 8px; list-style: none; min-height: 46px }
.editor-disclosures summary::-webkit-details-marker { display: none }
.editor-disclosures summary span { margin-inline-start: auto; color: var(--text-2); font-size: 12px; font-weight: normal }
.editor-disclosures summary svg { color: var(--text-2) }
.editor-disclosures details[open] > summary svg { transform: rotate(180deg) }
.model-policy .editor-fields { margin: 12px 0 }
#unifiedModelDialog footer { flex: none; background: var(--surface); border-top: 1px solid var(--line) }
#unifiedModelDialog .modal-actions { position: static; align-items: center; border: 0; padding: 12px 24px }
.reload-model { display: inline-flex; align-items: center; gap: 6px; margin-inline-end: auto }
#unifiedModelError { margin: 10px 24px 0; overflow-wrap: anywhere }
@media (max-width: 600px) {
  #unifiedModelDialog { max-height: calc(100dvh - 20px) }
  #unifiedModelDialog .editor-head, #unifiedModelDialog .modal-actions { padding: 12px 16px }
  #unifiedModelDialog .modal-body { padding: 14px 16px 0 }
  #unifiedModelDialog .unified-fieldset { gap: 16px }
  .editor-head { flex-wrap: wrap; gap: 4px 12px }
  .editor-identity { order: 1; flex: 1 0 calc(100% - 50px) }
  .editor-head .model-close { order: 2 }
  #unifiedModelDialog .editor-head .model-enabled { order: 3; margin: 6px 0 0 }
  .unified-source { padding: 12px }
  .binding-head select { width: 100% }
}
@media (max-width: 390px) {
  .editor-fields { grid-template-columns: minmax(0,1fr) }
  #unifiedModelDialog .modal-actions { gap: 5px }
}

.source-toggle {
  display:inline-flex;align-items:center;gap:6px;padding:3px 0;
  background:transparent;border:0;color:inherit;font:inherit;cursor:pointer;
}
.source-toggle::before {
  content:"";width:6px;height:6px;border:solid currentColor;border-width:0 1.5px 1.5px 0;
  transform:rotate(-45deg);
}
.source-toggle:has(+ :popover-open)::before {transform:rotate(45deg)}
.source-list {
  box-sizing:border-box;width:max-content;max-width:min(28rem,calc(100vw - 24px));
  max-height:min(20rem,50dvh);overflow:auto;overflow-wrap:anywhere;white-space:normal;
  padding:8px 12px;border:1px solid var(--line);border-radius:8px;
  color:var(--text);background:var(--surface);box-shadow:var(--pop);
}
.source-list > .mono {padding:4px 0;white-space:normal}
@supports(position-area:bottom span-right) {
  .source-list {
    position-area:bottom span-right;justify-self:start;inset:auto;margin:4px 0;
    position-try-fallbacks:flip-inline,flip-block,flip-block flip-inline;
  }
}
@media(max-width:680px){
  .unified-panel .admin-record-table,.unified-panel tbody{display:block;width:100%;min-width:0}
  .unified-panel thead{position:absolute;clip-path:inset(50%);width:1px;height:1px;overflow:hidden}
  .unified-panel tbody tr{display:grid;grid-template-columns:minmax(0,1fr) auto;padding:10px 0;border-bottom:1px solid var(--line)}
  .unified-panel tbody td{display:block;min-width:0;white-space:normal;overflow-wrap:anywhere;padding:5px;border:0}
  .unified-panel tbody td:first-child{grid-column:1;grid-row:1}
  .unified-panel tbody td:nth-child(3){grid-column:2;grid-row:1}
  .unified-panel tbody td:nth-child(2),.unified-panel tbody td:last-child{grid-column:1/-1}
}
</style>
