<script setup lang="ts">
import RecordPagination from '../../components/RecordPagination.vue';
import { auditPager, loadAudit } from './controller';
import { t as tr } from '../../i18n';
</script>
<template>
<section id="tab-audit" role="tabpanel" aria-labelledby="nav-audit">
        <div class="card audit-card"><div v-once class="card-head"><div><h2>{{tr('管理操作审计')}}</h2></div><button class="btn" id="reloadAudit">{{tr('刷新')}}</button></div>
        <div v-once class="table-wrap"><table class="admin-record-table"><thead><tr><th>{{tr('时间')}}</th><th>{{tr('身份')}}</th><th>{{tr('操作')}}</th><th>{{tr('接口')}}</th><th>{{tr('来源')}}</th><th>{{tr('结果')}}</th></tr></thead><tbody id="auditRows"></tbody></table></div>
        <RecordPagination :label="tr('管理审计')" v-bind="auditPager" @change="loadAudit" /></div>
      </section>
</template>
