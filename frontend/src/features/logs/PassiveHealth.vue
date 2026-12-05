<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue';
import { api, isAbortError } from '../../api/client';
import type { components } from '../../api/generated/admin';
import { t } from '../../i18n';
import { serverState } from '../../shared/read-model';
import { paginateRows } from '../../shared/pagination';
import RecordPagination from '../../components/RecordPagination.vue';

type Report = components['schemas']['HealthReport'];
const report = ref<Report>();
const error = ref('');
const hours = ref(24), group = ref(''), protocol = ref('');
const platform = ref(''), model = ref('');
const page = ref(1), size = ref(10);
const sources = computed(() => (report.value?.sources ?? []).filter(s =>
  (!platform.value || platform.value === s.provider) && (!model.value || model.value === s.model)));
const platforms = computed(() => [...new Set(report.value?.sources.map(s => s.provider))]);
const models = computed(() => (report.value?.sources ?? []).filter(s => !platform.value || s.provider === platform.value));
const rows = computed(() => paginateRows(sources.value, page.value, size.value));
const stamp = (ts:number) => new Date(ts*1000).toLocaleString();
const rate = (c:Report['first']) => c.known ? (100*c.succeeded/c.known).toLocaleString(undefined,{maximumFractionDigits:1})+'% ('+c.succeeded+'/'+c.known+')' : '—';
const ms = (value:number|null) => value == null ? '—' : value+' ms';
let generation = 0;
async function load() {
  const current = ++generation;
  const to = Math.floor(Date.now()/1000);
  const params = new URLSearchParams({from:String(to-hours.value*3600),to:String(to),group:group.value,protocol:protocol.value});
  error.value = '';
  try {
    const next = await api<Report>('/admin/api/logs/health?'+params);
    if (current !== generation) return;
    report.value = next;
    if (!platforms.value.includes(platform.value)) platform.value='';
    if (!models.value.some(s=>s.model===model.value)) model.value='';
    page.value=1;
  } catch(e) {
    if (current === generation && !isAbortError(e)) { report.value=undefined; error.value = String(e); }
  }
}
function paginate(p:number,n:number) {page.value=p;size.value=n;}
onMounted(()=>window.addEventListener('logs-health-refresh',load));
onBeforeUnmount(()=>{generation++;window.removeEventListener('logs-health-refresh',load);});
</script>
<template>
<article class="card passive-health">
  <div class="card-head"><h2>{{t('推理健康统计')}}</h2>
    <div class="card-actions">
      <select v-model="hours" :aria-label="t('统计时间范围')" @change="load">
        <option :value="1">{{t('最近 1 小时')}}</option><option :value="24">{{t('最近 24 小时')}}</option><option :value="168">{{t('最近 7 天')}}</option>
      </select>
      <select v-model="group" :aria-label="t('账号分组')" @change="load"><option value="">{{t('全部分组')}}</option><option value="@unknown">{{t('分组未知')}}</option><option v-for="g in serverState.data?.groups" :key="g.id" :value="g.id">{{g.name}}</option></select>
      <select v-model="protocol" :aria-label="t('接口')" @change="load"><option value="">{{t('全部接口')}}</option><option v-for="p in ['chat','messages','responses','systemone']" :key="p">{{p}}</option></select>
      <button class="btn" @click="load">{{t('刷新')}}</button>
    </div>
  </div>
  <p v-if="error" role="alert">{{error}}</p>
  <template v-if="report">
    <p class="muted">{{stamp(report.from)}} – {{stamp(report.to)}}</p>
    <p v-if="report.truncated">{{t('样本已被保留上限截断')}} · {{t('实际起点')}} {{stamp(report.actual_from)}}</p>
    <dl class="health-metrics">
      <div><dt>{{t('请求样本')}}</dt><dd>{{report.final.known}}</dd></div>
      <div><dt>{{t('最终成功率')}}</dt><dd>{{rate(report.final)}}</dd></div>
      <div><dt>{{t('首次成功率')}}</dt><dd>{{rate(report.first)}}</dd></div>
      <div><dt>{{t('上游尝试')}}</dt><dd>{{report.attempts}}</dd></div>
      <div><dt>{{t('补试成功')}}</dt><dd>{{report.recovered}}</dd></div>
      <div><dt>{{t('客户端拒绝')}}</dt><dd>{{report.client_rejected}}</dd></div>
    </dl>
    <div class="table-wrap"><table class="admin-record-table"><thead><tr><th>{{t('耗时')}}</th><th>{{t('样本数')}}</th><th>p50</th><th>p95</th></tr></thead><tbody>
      <tr v-for="[label,d] in ([[t('首响应'),report.first_token],[t('请求总耗时'),report.latency]] as const)" :key="label"><td>{{label}}</td><td>{{d.count}}</td><td>{{ms(d.p50_ms)}}</td><td>{{ms(d.p95_ms)}}</td></tr>
    </tbody></table></div>
    <div class="card-head health-sources"><h3>{{t('来源明细')}}</h3><div class="card-actions">
      <select v-model="platform" :aria-label="t('上游')" @change="model='';page=1"><option value="">{{t('全部上游')}}</option><option v-for="p in platforms" :key="p">{{p}}</option></select>
      <select v-model="model" :aria-label="t('模型')" @change="page=1"><option value="">{{t('全部模型')}}</option><option v-for="s in models" :key="s.model">{{s.model}}</option></select>
    </div></div>
    <div class="table-wrap"><table class="admin-record-table"><thead><tr><th>{{t('上游')}}</th><th>{{t('实际型号')}}</th><th>{{t('首次成功率')}}</th><th>{{t('尝试成功率')}}</th></tr></thead><tbody>
    <tr v-for="s in rows.items" :key="s.provider+'/'+s.model"><td>{{s.provider}}</td><td>{{s.model}}</td><td>{{rate(s.first)}}</td><td>{{rate(s.attempts)}}</td></tr>
    <tr v-if="!sources.length"><td colspan="4" class="muted">{{t('暂无来源样本')}}</td></tr>
    </tbody></table></div>
    <RecordPagination v-if="sources.length>10" :total="sources.length" :page="rows.page" :size="size" :label="t('来源明细')" @change="paginate"/>
  </template>
</article>
</template>
<style scoped>
.passive-health {margin-bottom:1rem}
.passive-health :is(p, dl) {margin: .8rem 1.2rem}
.health-metrics {display:grid;grid-template-columns:repeat(auto-fit,minmax(8rem,1fr));gap:1rem}
.health-metrics dt {color:var(--muted);font-size:.85rem}
.health-metrics dd {margin:.25rem 0;font-weight:650;font-variant-numeric:tabular-nums}
.health-sources {margin-top:.75rem}
.card-actions {flex-wrap:wrap}
.card-actions select {width:auto;max-width:20rem}
</style>
