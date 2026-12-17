<script setup lang="ts">
import SearchableSelect from '../../components/SearchableSelect.vue';
import CloseButton from '../../components/CloseButton.vue';
import { onboardingIcons } from './onboarding-icons';
import { t as tr } from '../../i18n';
import { brands, commonPlatforms, extraPlatforms, brandIcon, brandIconStyle } from './brands';

import AccountProxyDialog from './AccountProxyDialog.vue';
import ChannelDialog from './ChannelDialog.vue';
import AccountModelDialog from './AccountModelDialog.vue';
import ProviderAuthorization from './providers/ProviderAuthorization.vue';
import CodeArtsAuthorization from './providers/CodeArtsAuthorization.vue';
import CredentialImport from './providers/CredentialImport.vue';
</script>
<template>
<section v-once id="tab-accounts" role="tabpanel" aria-labelledby="nav-accounts">
        <div v-once class="pool-stats" id="poolStats" :aria-label="tr('账号池状态概览')"></div>
        <div v-once class="connection-strip">
          <div v-once class="connection-info"><span class="connection-dot"></span><span>{{tr('API 接入地址')}}</span><code id="apiBaseURL"></code></div>
          <button class="btn xs ghost" id="copyBaseURL">{{tr('复制地址')}}</button>
        </div>
        <div v-once class="card accounts-workspace">
          <div v-once class="card-head">
            <div v-once>
              <h2>{{tr('账号管理 ')}}<span class="heading-count" id="accountCount">{{tr('0 个账号')}}</span></h2>
              <span id="claimProgress" class="card-sub" role="status" hidden></span>
            </div>
            <div v-once class="card-actions">
              <button class="btn primary" id="addAccount">{{tr('＋ 添加账号')}}</button>
              <button class="btn hidden" id="accountGrowth" type="button">{{tr('成长任务')}}</button>
              <button class="btn" id="refreshCredits" :title="tr('刷新本页额度')">{{tr('刷新额度')}}</button>
              <button class="btn" id="accountToolsToggle" popovertarget="accountToolsMenu" aria-expanded="false" aria-controls="accountToolsMenu"><span aria-hidden="true">⋯</span>{{tr('更多操作')}}<svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg></button>
            </div>
          </div>

          <div v-once class="account-toolbar">
            <label class="account-search"><span class="filter-search-icon" aria-hidden="true"></span><input id="accountSearch" :placeholder="tr('搜索账号名称或来源')" :aria-label="tr('搜索账号')"></label>
            <SearchableSelect id="accountProvider" searchable :options="brands" :label="tr('按上游筛选账号')" :placeholder="tr('全部上游')" />
            <SearchableSelect id="accountStatusFilter" :label="tr('账号状态筛选')" :placeholder="tr('全部状态')" default-value="all">
              <option value="ready">{{tr('可调度')}}</option>
              <option value="cooling">{{tr('冷却中')}}</option>
              <option value="paused">{{tr('已暂停')}}</option>
              <option value="disabled">{{tr('已停用')}}</option>
            </SearchableSelect>
            <SearchableSelect id="accountSort" :label="tr('排序')" :placeholder="tr('默认顺序')" :caption="tr('排序')" default-value="default">
              <option value="name">{{tr('账号名称')}}</option>
              <option value="lastUsed">{{tr('最近使用优先')}}</option>
              <option value="expires">{{tr('即将过期优先')}}</option>
            </SearchableSelect>
          </div>
          <label class="account-mobile-select"><input type="checkbox" id="accountSelectAllMobile">{{tr('选择本页账号')}}</label>
          <div class="account-bulk-bar" hidden>
            <span id="accountSelectionCount" aria-live="polite"></span>
            <button class="btn xs" id="accountClearSelection">{{tr('清除选择')}}</button>
            <select id="accountBulkAction" :aria-label="tr('批量操作')">
              <option value="probe">{{tr('探活')}}</option><option value="credits">{{tr('刷新额度')}}</option><option value="rewards">{{tr('查询奖励')}}</option><option value="claim">{{tr('领取可领奖励')}}</option>
              <option value="pause">{{tr('暂停选号')}}</option><option value="resume">{{tr('恢复选号')}}</option><option value="clear-errors">{{tr('解除冷却 / 清错')}}</option><option value="remove">{{tr('删除')}}</option>
            </select>
            <button class="btn xs" id="accountBulkStart">{{tr('操作所选账号')}}</button>
          </div>
          <div v-once class="table-wrap account-table-wrap" tabindex="0" role="region" :aria-label="tr('账号管理 ')">
            <table class="account-table admin-record-table">
              <thead><tr><th data-column="select"><input type="checkbox" id="accountSelectAll" :aria-label="tr('选择本页账号')"></th><th data-column="identity">{{tr('名称')}}</th><th data-column="platform">{{tr('平台')}}</th><th data-column="status">{{tr('状态')}}</th><th data-column="capacity">{{tr('并发')}}</th><th data-column="quota">{{tr('额度与用量')}}</th><th data-column="credential">{{tr('凭据有效期')}}</th><th data-column="reward">{{tr('奖励')}}</th><th data-column="lastUsed">{{tr('最近使用')}}</th><th data-column="actions">{{tr('操作')}}</th></tr></thead>
              <tbody id="accounts"></tbody>
            </table>
          </div>
          <div class="account-table-footer">
            <div class="account-page-info"><span id="accountFilterCount" aria-live="polite"></span><label for="accountPageSize">{{tr('每页')}}:</label><select id="accountPageSize"><option value="10">10</option><option value="20">20</option><option value="50">50</option><option value="100">100</option></select></div>
            <nav class="account-pagination" :aria-label="tr('账号分页')"><button class="btn" id="accountPrevPage" :aria-label="tr('上一页')"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7"/></svg></button><div id="accountPageNumbers"></div><button class="btn" id="accountNextPage" :aria-label="tr('下一页')"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7"/></svg></button></nav>
          </div>
        </div>

        <details v-once class="account-welfare" id="accountWelfare">
          <summary><span>{{tr('活动福利')}}</span><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7"/></svg></summary>
          <div class="account-welfare-content">
          <div v-once class="account-welfare-toolbar">
            <div v-once class="card-actions">
              <label class="inline-field">
                <span>{{tr('账号')}}</span>
                <select id="welfareAccount" :aria-label="tr('选择要查看活动福利的账号')"></select>
              </label>
              <button class="btn" id="loadWelfare">{{tr('刷新列表')}}</button>
              <button class="btn primary" hidden id="verifyWelfare">{{tr('验证领取')}}</button>
              <button class="btn" id="claimWelfareNow" disabled>{{tr('领取可领奖励')}}</button>
              <button class="btn" id="genInvite">{{tr('生成邀请链接')}}</button>
              <span class="hint m-0" id="welfareHint">{{tr('点击「刷新列表」查看可用账号和奖励。')}}</span>
            </div>
          </div>
          <div v-once class="table-wrap">
            <table>
              <thead><tr><th>{{tr('活动')}}</th><th>{{tr('类型')}}</th><th>{{tr('奖励')}}</th><th>{{tr('状态')}}</th><th>{{tr('可自动领取')}}</th><th>{{tr('触发方式')}}</th><th>{{tr('有效期')}}</th></tr></thead>
              <tbody id="welfare"></tbody>
            </table>
          </div>
          <p class="hint">{{tr('仅部分每日奖励支持自动领取。邀请和学生认证需要先完成对应操作。')}}</p>
          <div v-once class="card hidden mt-12 subpanel" id="invitePanel">
            <div v-once class="card-head">
              <div v-once>
                <h2>{{tr('我的邀请链接')}}</h2>
                <p class="card-sub" id="inviteStat"></p>
              </div>
              <div v-once class="card-actions">
                <button class="btn" id="copyInvite">{{tr('复制')}}</button>
              </div>
            </div>
            <input class="w-full" id="inviteURL" readonly data-select-on-click="1" :aria-label="tr('邀请链接')">
          </div>
          </div>
        </details>

        <div id="accountToolsMenu" class="account-tools-menu" popover="auto" role="group" :aria-label="tr('更多操作')">
          <div class="account-tools-section"><p>{{tr('数据操作')}}</p>
            <button id="accountToolsImport" class="account-tools-item"><span class="account-tool-icon green"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 16V3m-5 5 5-5 5 5M4 15v6h16v-6"/></svg></span>{{tr('导入账号')}}</button>
            <button id="accountToolsExport" class="account-tools-item" disabled :title="tr('请先勾选一个账号')"><span class="account-tool-icon violet"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3v13m-5-5 5 5 5-5M4 15v6h16v-6"/></svg></span>{{tr('导出所选账号')}}</button>
          </div>
          <div class="account-tools-section"><p>{{tr('工具')}}</p>
            <button id="checkinAll" class="account-tools-item"><span class="account-tool-icon blue"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M20 7v5h-5M4 17v-5h5M5 7a8 8 0 0 1 13-2l2 3M4 16l2 3a8 8 0 0 0 13-2"/></svg></span>{{tr('全部探活')}}</button>
            <button id="verifyRaccoonQueue" class="account-tools-item"><span class="account-tool-icon green"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3 3 7v5q0 6 9 10 9-4 9-10V7zM8 12l3 3 5-6"/></svg></span>{{tr('依次验证小浣熊待领账号')}}</button>
            <button id="claimAll" class="account-tools-item"><span class="account-tool-icon orange"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 8h18v4H3zM5 12v9h14v-9M12 8v13M12 8C3 8 5 0 9 3l3 5c9 0 7-8 3-5z"/></svg></span>{{tr('领取活动福利')}}</button>
          </div>
          <div class="account-tools-section"><p>{{tr('列显示')}}</p><div id="accountColumnOptions"></div></div>
        </div>

      </section>
<AccountModelDialog />
<ChannelDialog />
<AccountProxyDialog />
<dialog v-once id="accountBulkDialog" class="modal" aria-labelledby="accountBulkTitle">
  <div class="modal-head"><h2 id="accountBulkTitle">{{tr('批量操作')}}</h2><CloseButton id="accountBulkClose" /></div>
  <div class="modal-body"><p id="accountBulkSummary"></p><p class="hint">{{tr('仅处理下面列出的账号，逐个执行。关闭或切页不会撤销已提交的操作；失败项不会自动重试。')}}</p><ul id="accountBulkTargets"></ul><div id="accountBulkResults" role="status" aria-live="polite"></div></div>
  <div class="modal-actions"><button class="btn primary" id="accountBulkConfirm">{{tr('确认执行')}}</button></div>
</dialog>
<dialog v-once id="accountProtocolDialog" class="modal modal-small" aria-labelledby="accountProtocolTitle">
  <div class="modal-head"><h2 id="accountProtocolTitle">{{tr('API 协议')}}</h2><CloseButton id="accountProtocolClose" /></div>
  <div class="modal-body"><p id="accountProtocolName"></p><div class="field"><label for="accountProtocol">{{tr('上游协议')}}</label><select id="accountProtocol"></select></div><p class="hint">{{tr('使用平台官方地址。自适应优先使用同协议端点，需要时转换。')}}</p><p id="accountProtocolError" class="err-text" role="alert"></p></div>
  <div class="modal-actions"><button class="btn" id="accountProtocolCancel">{{tr('取消')}}</button><button class="btn primary" id="accountProtocolSave">{{tr('保存')}}</button></div>
</dialog>
<dialog v-once id="accountConcurrencyDialog" class="modal modal-small" aria-labelledby="accountConcurrencyTitle">
  <div v-once class="modal-head"><h2 id="accountConcurrencyTitle">{{tr('账号并发设置')}}</h2><CloseButton id="accountConcurrencyClose" /></div>
  <div v-once class="modal-body">
    <p id="accountConcurrencyName"></p>
    <label class="check"><input id="accountConcurrencyDefault" type="checkbox">{{tr('使用全局默认值')}}</label>
    <p class="hint" id="accountConcurrencyDefaultHint"></p>
    <div v-once class="field"><label for="accountConcurrencyLimit">{{tr('独立并发上限')}}</label><input id="accountConcurrencyLimit" type="number" min="1" max="32" step="1"></div>
    <p class="hint">{{tr('独立设置覆盖全局默认值。保存后立即影响新请求，正在处理的请求继续完成。')}}</p>
    <p id="accountConcurrencyError" class="err-text" role="alert"></p>
  </div>
  <div v-once class="modal-actions"><button class="btn" id="accountConcurrencyCancel">{{tr('取消')}}</button><button class="btn primary" id="accountConcurrencySave">{{tr('保存')}}</button></div>
</dialog>
<dialog v-once id="addAccountDialog" class="modal account-create-modal" aria-labelledby="addAccountTitle">
  <div v-once class="modal-head"><h2 id="addAccountTitle">{{tr('添加账号')}}</h2><CloseButton id="addAccountClose" :label="tr('关闭添加账号窗口')" /></div>
  <div v-once class="account-create-body">
    <div v-once class="account-create-steps" :aria-label="tr('添加账号步骤')"><span id="accountChooseStep" class="active"><b>1</b>{{tr(' 选择平台与方式')}}</span><i aria-hidden="true"></i><span id="accountAuthorizeStep"><b>2</b> <span id="accountAuthorizeLabel">{{tr('账号授权')}}</span></span></div>
    <div v-once id="accountChoose">

      <div class="channel-entry">
        <span class="account-field-label" id="accountPlatformLabel">{{tr('平台')}}</span>
        <button id="addCustomChannel" class="btn xs" type="button">＋ {{tr('自定义渠道')}}</button>
      </div>
      <div class="account-platforms" role="radiogroup" aria-labelledby="accountPlatformLabel">
      <div class="account-common-platforms">
        <button v-for="brand in commonPlatforms" :key="brand.id" :id="brand.id === 'codearts' ? 'browserLogin' : brand.id + 'Login'" class="account-platform" :data-account-platform="brand.id" role="radio" aria-checked="false"><span class="platform-icon" :style="brandIconStyle(brand.id)"><img :src="brandIcon(brand.id)" alt=""></span><span>{{brand.name}}</span><span class="platform-check" aria-hidden="true">✓</span></button>
        <button id="accountPlatformsMore" class="account-platform platform-expand" aria-expanded="false" aria-controls="accountExtraPlatforms">{{tr('更多平台')}} <span aria-hidden="true">···</span></button>
      </div>
      <div id="accountExtraPlatforms" class="hidden">
        <button v-for="brand in extraPlatforms" :key="brand.id" :id="brand.id + 'Login'" class="account-platform" :data-account-platform="brand.id" role="radio" aria-checked="false"><span class="platform-icon" :style="brandIconStyle(brand.id)"><img :src="brandIcon(brand.id)" alt=""></span><span>{{brand.name}}</span><span class="platform-check" aria-hidden="true">✓</span></button>
        <button id="accountPlatformsLess" class="account-platform platform-collapse" aria-expanded="true" aria-controls="accountExtraPlatforms">{{tr('收起')}} <span aria-hidden="true">⌃</span></button>
      </div>
      </div>
      <div id="accountFoldedSelection" class="folded-selection hidden">
        <span>{{tr('已选平台')}}</span>
        <span class="platform-icon" id="accountFoldedMark"></span>
        <button type="button" id="accountSelectedSummary" aria-expanded="false" aria-controls="accountExtraPlatforms"></button>
      </div>
      <p class="account-field-label" id="accountTypeLabel">{{tr('账号类型')}}</p>
      <div id="accountTypes" class="account-types" role="radiogroup" aria-labelledby="accountTypeLabel"></div>
      <p class="account-field-label" id="accountMethodLabel">{{tr('添加方式')}}</p>
      <div v-once class="account-methods" role="group" aria-labelledby="accountMethodLabel">
        <button id="accountMethodBrowser" class="account-method selected" data-account-method="browser" aria-pressed="true"><span class="method-symbol method-symbol-browser" aria-hidden="true"><img :src="onboardingIcons.browser" alt=""></span><span><strong>{{tr('浏览器授权')}}</strong><small id="accountBrowserHint">{{tr('通过官方页面登录并授权')}}</small></span></button>
        <button id="accountMethodImport" class="account-method" data-account-method="import" aria-pressed="false"><span class="method-symbol method-symbol-import" aria-hidden="true"><img :src="onboardingIcons.import" alt=""></span><span><strong>{{tr('凭据导入')}}</strong><small id="accountImportHint">{{tr('本机客户端、STS / AK/SK 或 session JSON')}}</small></span></button>
      </div>
      <p class="hint account-choice-hint" id="accountChoiceHint"></p>
    </div>
    <div v-once id="accountAuthorize" class="hidden">
      <div class="auth-identity">
        <div class="auth-platform">
          <span class="platform-icon" id="accountAuthMark"></span>
          <div><h3 id="accountAuthorizationPath"></h3><span class="auth-account-type" id="accountAuthorizationType"></span></div>
        </div>
        <div class="field"><label for="accountCreateName">{{tr('账号名称（可选）')}}</label><input id="accountCreateName" autocomplete="off" :placeholder="tr('输入便于识别的账号名称')"></div>
      </div>
      <ProviderAuthorization />
      <CodeArtsAuthorization />
      <CredentialImport />
    </div>
    <p id="accountCreateError" class="err-text" role="alert"></p>
  </div>
  <div v-once class="modal-actions account-create-actions"><button class="btn hidden" id="accountCreateBack">{{tr('上一步')}}</button><button class="btn" id="accountCreateCancel">{{tr('取消')}}</button><button class="btn primary" id="accountCreateNext">{{tr('下一步')}}</button></div>
</dialog>
<dialog v-once id="accountSwitchDialog" class="modal modal-small" aria-labelledby="accountSwitchTitle">
  <div class="modal-head"><h2 id="accountSwitchTitle">{{tr('切换账号类型')}}</h2><CloseButton id="accountSwitchClose" /></div>
  <div class="modal-body"><p>{{tr('切换后将清空当前授权信息')}}</p></div>
  <div class="modal-actions"><button id="accountSwitchCancel" class="btn" autofocus>{{tr('取消')}}</button><button id="accountSwitchConfirm" class="btn primary">{{tr('确认切换')}}</button></div>
</dialog>
<dialog v-once id="modelHealthDialog" class="modal" aria-labelledby="modelHealthTitle">
  <div v-once class="card-head"><h2 id="modelHealthTitle">{{tr('账号模型健康')}}</h2><CloseButton id="modelHealthClose" /></div>
  <p class="hint">{{tr('某个模型限流或暂不可用时单独冷却。账号凭据失效仍对整个账号生效。')}}</p>
  <div v-once class="table-wrap"><table><thead><tr><th>{{tr('模型')}}</th><th>{{tr('连续失败')}}</th><th>{{tr('状态')}}</th><th>{{tr('最近检查')}}</th><th>{{tr('原因')}}</th></tr></thead><tbody id="modelHealthRows"></tbody></table></div>
</dialog>
<dialog v-once id="deleteAccountDialog" class="modal modal-small" aria-labelledby="deleteAccountTitle">
  <div v-once class="modal-head"><h2 id="deleteAccountTitle">{{tr('删除账号')}}</h2><CloseButton id="deleteAccountClose" /></div>
  <div v-once class="modal-body"><p>{{tr('确定从账号池删除 ')}}<strong id="deleteAccountName"></strong>？</p><p class="hint">{{tr('将移除网关保存的登录凭据；上游账号本身不会被注销。需要时可重新添加。')}}</p><p id="deleteAccountError" class="err-text hidden" role="alert"></p></div>
  <div v-once class="modal-actions"><button class="btn" id="deleteAccountCancel" autofocus>{{tr('取消')}}</button><button class="btn danger" id="deleteAccountConfirm">{{tr('确认删除')}}</button></div>
</dialog>
<div v-once id="accountActionMenu" class="account-action-menu" popover="auto" role="group" :aria-label="tr('账号操作')"></div>
</template>

<style scoped>
.channel-entry {display:flex; align-items:center; justify-content:space-between; gap:12px; margin-bottom:10px}
.channel-entry .account-field-label {margin:0}
</style>
