<script setup lang="ts">
import RecordPagination from '../../components/RecordPagination.vue';
import RecordToolbar from '../../components/RecordToolbar.vue';
import { serverState } from '../../shared/read-model';
import { keyPager, keyFilters, changeKeyPage } from './controller';
import CloseButton from '../../components/CloseButton.vue';
import { t as tr } from '../../i18n';
import { computed, ref, watch } from 'vue';
import UseKeyDialog from './UseKeyDialog.vue';
const guide = ref<InstanceType<typeof UseKeyDialog>>();
const groups = computed(() => serverState.data?.groups ?? []);
const unbound = computed(() => serverState.data?.keys?.some(k => !groups.value.some(g => g.id === k.group_id)));
watch(groups, () => {
  if (keyFilters.group && keyFilters.group !== 'unbound' && !groups.value.some(g => g.id === keyFilters.group)) keyFilters.group = '';
});
watch(unbound, exists => { if (!exists && keyFilters.group === 'unbound') keyFilters.group = ''; });
watch(() => [keyFilters.query, keyFilters.group], async (_, __, onCleanup) => {
  let active = true;
  onCleanup(() => { active = false; });
  keyFilters.ref = '';
  changeKeyPage(1, keyPager.size);
  const query = keyFilters.query.trim();
  if (query.startsWith('sk-ca-') && query.length > 16 && globalThis.crypto?.subtle) {
    // Same exact-key identifier as access.KeyReference. The pasted key stays in this tab.
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(query));
    if (!active) return;
    keyFilters.ref = 'key_' + Array.from(new Uint8Array(digest, 0, 12), b => b.toString(16).padStart(2, '0')).join('');
    changeKeyPage(1, keyPager.size);
  }
});
function showGuide(e:Event) {
  const {ref:id,name}=(e as CustomEvent<{ref:string,name:string}>).detail;
  guide.value?.open(id,name);
}
</script>
<template>
<UseKeyDialog ref="guide" role="admin" />
<section id="tab-keys" role="tabpanel" aria-labelledby="nav-keys" @key-guide="showGuide">
        <div class="card record-workspace">
          <div v-once class="card-head">
            <div v-once>
              <h2>{{tr('API 密钥')}}</h2>
            </div>
          </div>
          <RecordToolbar v-model="keyFilters.query" :search-label="tr('搜索名称或 Key…')">
            <select v-model="keyFilters.group" :aria-label="tr('账号分组')">
              <option value="">{{tr('全部分组')}}</option>
              <option v-for="g in groups" :key="g.id" :value="g.id">{{g.name}}</option>
              <option v-if="unbound" value="unbound">{{tr('无有效分组')}}</option>
            </select>
            <template #action>
              <button class="btn primary" id="addKey" aria-haspopup="dialog"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>{{tr('创建密钥')}}</button>
            </template>
          </RecordToolbar>
          <div v-once class="table-wrap">
            <table class="admin-record-table">
              <thead><tr><th>{{tr('名称')}}</th><th>{{tr('API 密钥')}}</th><th>{{tr('分组')}}</th><th>{{tr('状态')}}</th><th>{{tr('请求数')}}</th><th>{{tr('创建时间')}}</th><th>{{tr('操作')}}</th></tr></thead>
              <tbody id="keys"></tbody>
            </table>
          </div>
          <RecordPagination :label="tr('API 密钥')" v-bind="keyPager" @change="changeKeyPage" />
        </div>
      </section>
<dialog v-once id="keyBudgetDialog" class="modal" aria-labelledby="keyBudgetTitle">
  <div v-once class="card-head"><h2 id="keyBudgetTitle">{{tr('密钥预算')}}</h2><CloseButton id="keyBudgetClose" /></div>
  <p id="keyBudgetUsage" class="hint"></p>
  <div v-once class="field-grid">
    <div v-once class="field"><label for="budgetRequests">{{tr('请求次数上限')}}</label><input id="budgetRequests" type="number" min="0" step="1" required></div>
    <div v-once class="field"><label for="budgetTokens">{{tr('Token 上限（输入 + 输出）')}}</label><input id="budgetTokens" type="number" min="0" step="1" required></div>
    <div v-once class="field"><label for="budgetUSD">{{tr('参考费用上限（USD）')}}</label><input id="budgetUSD" type="number" min="0" step="any" required></div>
  </div>
  <p class="hint">{{tr('0 表示不限。请求次数在调用前预留；Token / USD 按上游用量结算，已准入的并发请求可能共同超额。摘要重试分别计入 Token 和费用。USD 使用价格表估算，不等于华为积分账单。')}}</p>
  <label><input id="budgetReset" type="checkbox">{{tr('重置已用预算（保留历史用量记录）')}}</label>
  <p id="keyBudgetError" class="hint" role="alert"></p><button class="btn primary" id="keyBudgetSave">{{tr('保存预算')}}</button>
</dialog>
<dialog v-once id="keyCreateDialog" class="modal key-create-modal" aria-labelledby="keyCreateTitle">
  <div v-once class="modal-head"><h2 id="keyCreateTitle">{{tr('创建 API 密钥')}}</h2><CloseButton id="keyCreateClose" /></div>
  <form id="keyCreateForm">
    <div v-once class="modal-body key-create-fields">
      <div v-once class="field"><label for="keyName">{{tr('名称')}} <span class="muted">{{tr('（可选）')}}</span></label><input id="keyName" :placeholder="tr('例如：日常开发')" autocomplete="off" maxlength="80"></div>
      <div v-once class="field"><label for="keyCreateGroup">{{tr('账号分组')}}</label><select id="keyCreateGroup" required><option value="" disabled>{{tr('选择分组')}}</option></select></div>
      <p id="keyCreateError" class="err-text" role="alert"></p>
    </div>
    <div v-once class="modal-actions"><button class="btn" id="keyCreateCancel" type="button">{{tr('取消')}}</button><button class="btn primary" id="keyCreateSave" type="submit">{{tr('创建密钥')}}</button></div>
  </form>
</dialog>
<dialog v-once id="keyGroupDialog" class="modal modal-small" aria-labelledby="keyGroupTitle">
  <div v-once class="modal-head"><h2 id="keyGroupTitle">{{tr('密钥分组')}}</h2><CloseButton id="keyGroupClose" /></div>
  <div v-once class="modal-body"><p id="keyGroupName"></p><div class="field"><label for="keyGroupSelect">{{tr('可访问的账号分组')}}</label><select id="keyGroupSelect" required></select></div><p id="keyGroupError" class="err-text" role="alert"></p></div>
  <div v-once class="modal-actions"><button class="btn" id="keyGroupCancel">{{tr('取消')}}</button><button class="btn primary" id="keyGroupSave">{{tr('保存')}}</button></div>
</dialog>
</template>
