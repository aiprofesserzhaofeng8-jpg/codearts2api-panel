<script setup lang="ts">
import UiIcon from '../../components/UiIcon.vue';
import SearchServices from './SearchServices.vue';
import { t as tr } from '../../i18n';
const destinations = [
  ['routing', tr('模型与调度')], ['traffic', tr('流量与计费')],
  ['platforms', tr('平台搜索')], ['maintenance', tr('维护与安全')],
  ['externalSearch', tr('外部搜索')], ['settingsVersion', tr('版本与更新')],
] as const;

function jump(id: string) {
  const target = document.getElementById(id);
  target?.scrollIntoView({block: 'start'});
  target?.focus({preventScroll: true});
}
</script>
<template>
<section id="tab-settings" role="tabpanel" aria-labelledby="nav-settings">
  <div class="settings-layout">
    <nav class="settings-index" :aria-label="tr('设置目录')">
      <h2>{{tr('设置目录')}}</h2>
      <button v-for="[id, title] in destinations" :key="id" type="button" @click="jump(id)">{{title}}</button>
      <a href="#prompts" class="settings-index-link"><span>{{tr('前往提示词管理')}}</span><UiIcon name="arrow-right" /></a>
    </nav>
    <div class="settings-content">
      <div id="runtimeSettings" v-once>
        <header class="settings-toolbar">
          <h2>{{tr('运行设置')}}</h2>
          <div class="actions">
            <span id="settingsDirty" class="badge warn hidden">{{tr('有未保存的改动')}}</span>
            <button id="reloadSettings" class="btn"><UiIcon name="refresh" />{{tr('重新读取')}}</button>
            <button id="saveSettings" class="btn primary">{{tr('保存设置')}}</button>
          </div>
        </header>
        <section id="routing" class="card settings-section" tabindex="-1">
          <h2>{{tr('模型与调度')}}</h2>
          <div class="settings-group">
            <h3>{{tr('模型与请求')}}</h3>
            <div class="field-grid">
              <div class="field">
                <label for="sDefaultModel">{{tr('默认模型')}}</label>
                <input id="sDefaultModel" :placeholder="tr('客户端未指定时使用')">
              </div>
              <div class="field">
                <label for="sForceModel">{{tr('强制模型')}}</label>
                <input id="sForceModel" :placeholder="tr('留空=按客户端请求')">
                <span class="field-hint">{{tr('填了则一律覆盖客户端请求。')}}</span>
              </div>
              <div class="field">
                <label for="sTimeout">{{tr('请求超时（秒）')}}</label>
                <input id="sTimeout" type="number" min="1">
              </div>
              <div class="field">
                <label for="sRetries">{{tr('最大重试次数')}}</label>
                <input id="sRetries" type="number" min="1">
              </div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('账号池调度')}}</h3>
            <p class="group-hint">{{tr('会话优先复用同一账号；账号暂停、冷却或并发已满时自动改选。保存后生效。')}}</p>
            <div class="field-grid">
              <div class="field"><label for="sPoolStrategy">{{tr('选号策略')}}</label><select id="sPoolStrategy"><option value="least_inflight">{{tr('最少在途请求')}}</option><option value="round_robin">{{tr('轮询')}}</option><option value="sequential_exhaust">{{tr('顺序耗尽')}}</option></select></div>
              <div class="field"><label for="sPoolConcurrency">{{tr('单账号默认并发上限')}}</label><input id="sPoolConcurrency" type="number" min="1" max="32"></div>
              <div class="field"><label for="sPoolSticky">{{tr('会话绑定时长（秒）')}}</label><input id="sPoolSticky" type="number" min="0" max="86400"><span class="field-hint">{{tr('0 表示关闭会话粘性。')}}</span></div>
              <div class="field"><label for="sPoolCooldown">{{tr('限流冷却（秒）')}}</label><input id="sPoolCooldown" type="number" min="0" max="86400"></div>
              <div class="field"><label for="sPoolThreshold">{{tr('连续失败熔断次数')}}</label><input id="sPoolThreshold" type="number" min="1" max="100"></div>
              <div class="field"><label for="sPoolBreaker">{{tr('熔断恢复等待（秒）')}}</label><input id="sPoolBreaker" type="number" min="1" max="86400"></div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('模型别名')}}</h3>
            <p class="group-hint">{{tr('JSON 对象，例如 ')}}<code>{"my-model":"glm-5.3"}</code>{{tr('。别名只改变名称，不改变实际调用的模型。')}}</p>
            <textarea id="sAliases" spellcheck="false" :aria-label="tr('模型别名 JSON')"></textarea>
          </div>
        </section>
        <section id="traffic" class="card settings-section" tabindex="-1">
          <h2>{{tr('流量与计费')}}</h2>
          <div class="settings-group">
            <h3>{{tr('限流')}}</h3>
            <label class="check" for="sRateLimit">
              <input type="checkbox" id="sRateLimit">
              <span>{{tr('启用按密钥限流 ')}}<span class="check-hint">{{tr('只做自我保护：防止失控客户端（循环重试、Agent 死循环）烧光账号积分，')}}<strong>{{tr('不')}}</strong>{{tr('承诺密钥之间的公平配额。超限返回 ')}}<code>429</code> + <code>Retry-After</code>{{tr('，被拦下的请求不消耗额度。')}}</span>
              </span>
            </label>
            <div class="field-grid">
              <div class="field">
                <label for="sRateQPS">{{tr('每密钥 QPS')}}</label>
                <input id="sRateQPS" type="number" min="1">
                <span class="field-hint">{{tr('长期允许的请求速率。')}}</span>
              </div>
              <div class="field">
                <label for="sRateBurst">{{tr('突发上限')}}</label>
                <input id="sRateBurst" type="number" min="1">
                <span class="field-hint">{{tr('瞬时允许的请求数。')}}</span>
              </div>
              <div class="field">
                <label for="sRateConc">{{tr('并发上限')}}</label>
                <input id="sRateConc" type="number" min="0">
                <span class="field-hint">{{tr('同一密钥的在飞请求数；0 = 不限。')}}</span>
              </div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('计费开关')}}</h3>
            <label class="check" for="sAllowCredit">
              <input type="checkbox" id="sAllowCredit">
              <span>{{tr('允许真实消耗积分 ')}}<span class="check-hint">{{tr('免费权益通道已下线，所有模型都会计费。关闭它等于拒绝一切 ')}}<code>/v1/*</code>{{tr(' 模型调用（403），只在临时停服/排障时使用。')}}</span>
              </span>
            </label>
          </div>
        </section>
        <section id="platforms" class="card settings-section" tabindex="-1">
          <h2>{{tr('平台搜索')}}</h2>
          <div class="settings-group">
            <h3>CodeArts</h3>

            <div class="field"><label for="sCASearchURL">{{tr('独立搜索后端 · SearXNG')}}</label><input id="sCASearchURL" type="url" maxlength="2048" placeholder="http://127.0.0.1:8080/search"></div>
            <p class="group-hint">{{tr('使用启用 JSON 输出的 SearXNG 服务；不使用 CodeArts 原生搜索或其他平台账号。')}}</p>
            <label class="check"><input id="sCASearch" type="checkbox">{{tr('启用此平台的联网搜索')}}</label>
          </div>
          <div class="settings-group">
            <h3>WorkBuddy</h3>
            <div class="field-grid cols-2">

              <div class="field"><label for="sWBSearchScope">{{tr('默认搜索地区')}}</label><select id="sWBSearchScope"><option value="cn">{{tr('国内')}}</option><option value="global">{{tr('国际')}}</option></select></div>
            </div>

            <div class="row">
              <label class="check"><input id="sWBSearch" type="checkbox">{{tr('启用联网搜索')}}</label>
            </div>
          </div>
          <div class="settings-group">
            <h3>Trae</h3>

            <div class="field"><label for="sTRSearchURL">{{tr('独立搜索后端 · SearXNG')}}</label><input id="sTRSearchURL" type="url" maxlength="2048" placeholder="http://127.0.0.1:8080/search"></div>
            <p class="group-hint">{{tr('使用启用 JSON 输出的 SearXNG 服务；不使用 Trae 原生搜索或其他平台账号。')}}</p>
            <label class="check"><input id="sTRSearch" type="checkbox">{{tr('启用此平台的联网搜索')}}</label>
          </div>
          <div class="settings-group">
            <h3>TeleAgent</h3>
            <label class="check"><input id="sTASearch" type="checkbox">{{tr('启用联网搜索')}}</label>
          </div>
          <div class="settings-group">
            <h3>MobileClaw</h3>
            <label class="check"><input id="sMCSearch" type="checkbox">{{tr('启用联网搜索')}}</label>
          </div>
        </section>
        <section id="maintenance" class="card settings-section" tabindex="-1">
          <h2>{{tr('维护与安全')}}</h2>
          <div class="settings-group">
            <h3>{{tr('存储与刷新')}}</h3>
            <div class="field-grid">
              <div class="field">
                <label for="sLogKeep">{{tr('日志保留条数')}}</label>
                <input id="sLogKeep" type="number" min="1">
              </div>
              <div class="field">
                <label for="sLiveTTL">{{tr('IDE 会话重读间隔（秒）')}}</label>
                <input id="sLiveTTL" type="number" min="1">
              </div>
              <div class="field">
                <label for="sUserData">{{tr('CodeArts Agent User Data 目录')}}</label>
                <input id="sUserData" placeholder="%APPDATA%\codearts-agent">
                <span class="field-hint">{{tr('留空自动探测。')}}</span>
              </div>
              <div class="field">
                <label for="sLoginPort">{{tr('浏览器登录回调端口')}}</label>
                <input id="sLoginPort" type="number" min="0" max="65535" placeholder="0">
                <span class="field-hint">{{tr('0=随机；远端部署建议固定，如 64361。')}}</span>
              </div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('网络')}}</h3>
            <div class="field-grid">
              <div class="field">
                <label for="sCors">{{tr('CORS 允许来源')}}</label>
                <input id="sCors" placeholder="http://192.168.1.10:8080">
                <span class="field-hint">{{tr('逗号分隔；留空=仅同源。')}}</span>
              </div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('活动福利自动领取')}}</h3>
            <label class="check" for="sAutoClaim">
              <input type="checkbox" id="sAutoClaim">
              <span>{{tr('每天自动领取码道福利及 WorkBuddy / Trae / TeleAgent 每日积分')}}</span>
            </label>
            <div class="row mt-12">
              <span class="field-label">{{tr('每日领取时刻')}}</span>
              <input class="w-hour" id="sClaimHour" type="number" min="0" max="23" :aria-label="tr('领取小时')">
              <span class="sep muted">:</span>
              <input class="w-hour" id="sClaimMinute" type="number" min="0" max="59" :aria-label="tr('领取分钟')">
            </div>
            <p class="hint">{{tr(' 运营活动的权益按自然日刷新，所以默认 00:05 领。WorkBuddy / Trae / TeleAgent 按 UTC+8 日期去重，失败后等待 30 分钟再试；本地记录和上游复查共同避免重复提交。')}}<br>{{tr(' 仅接入每日签到及码道已支持的活动；邀请、成长任务与学生认证须满足真实条件，不代为伪造任务。 ')}}</p>
          </div>
          <div class="settings-group">
            <h3>{{tr('凭据续期')}}</h3>
            <label class="check" for="sAutoRefresh">
              <input type="checkbox" id="sAutoRefresh">
              <span>{{tr('过期时自行用 refresh_token 续期')}}</span>
            </label>
            <label class="check mt-12" for="sWriteBack">
              <input type="checkbox" id="sWriteBack">
              <span>{{tr('续期后回写 state.vscdb（让 IDE 复用）')}}</span>
            </label>
            <p class="hint">{{tr(' IDE 运行时它会自己续期，网关会跟随读取；只有 IDE 关闭且凭据过期时才会用到这里的续期能力。')}}<br>{{tr(' 回写仅在长度完全一致时做原地字节覆写，并在写入前备份 ')}}<code>state.vscdb.codearts2api.bak</code>。
            </p>
          </div>
          <div class="settings-group">
            <h3>{{tr('上游身份头')}}</h3>
            <p class="group-hint">{{tr('留空使用与 CodeArts Agent 26.9.902 对齐的缺省值。')}}</p>
            <div class="field-grid">
              <div class="field">
                <label for="sPluginName">plugin-name</label>
                <input id="sPluginName">
              </div>
              <div class="field">
                <label for="sPluginVersion">plugin-version</label>
                <input id="sPluginVersion">
              </div>
              <div class="field">
                <label for="sIDEName">ide-name</label>
                <input id="sIDEName">
              </div>
              <div class="field">
                <label for="sIDEVersion">ide-version</label>
                <input id="sIDEVersion">
              </div>
            </div>
          </div>
          <div class="settings-group">
            <h3>{{tr('管理密码')}}</h3>
            <p class="group-hint">{{tr('留空保留当前管理密码。')}}</p>
            <div class="row">
              <input class="w-280" id="sPw" type="password" :placeholder="tr('不修改请留空')" autocomplete="new-password"
                     :aria-label="tr('新的管理密码')">
            </div>
          </div>
          <div class="settings-group"><button class="btn danger" id="clearStats">{{tr('重置统计')}}</button></div>
        </section>
      </div>
      <SearchServices />
      <div id="settingsVersion" tabindex="-1" v-once class="card">
          <div class="card-head"><div><h2>{{tr('版本与更新')}}</h2><p class="card-sub">{{tr('当前运行版本 ')}}<strong id="runningVersion">{{tr('读取中')}}</strong></p></div><button class="btn" id="checkVersion"><UiIcon name="refresh" />{{tr('检查更新')}}</button></div>
          <div class="settings-group version-controls">
            <p id="versionMessage" role="status" aria-live="polite"></p>
            <div class="actions">
              <button id="prepareUpdate" class="btn primary" hidden>{{tr('升级')}}</button>
              <button id="restartPanel" class="btn" hidden>{{tr('立即重启')}}</button>
              <a id="releaseLink" href="https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases" target="_blank" rel="noopener noreferrer">{{tr('查看发布说明')}}</a>
            </div>
            <p id="maintenanceMessage" class="hint" role="status" aria-live="polite"></p>
          </div>
        </div>
    </div>
  </div>
</section>
</template>

<style scoped>
.version-controls [hidden], #maintenanceMessage:empty {display:none}
.version-controls .actions {display:flex;flex-wrap:wrap;align-items:center;gap:12px}.version-controls p {margin:0}.version-controls {display:grid;gap:12px;border-top:0}
.settings-layout { display: grid; grid-template-columns: 165px minmax(0, 1fr); gap: 24px; align-items: start }
.settings-index { position: sticky; top: 80px; display: grid; gap: 3px; padding: 12px 0 }
.settings-index h2 { font-size: 12px; color: var(--text-3); margin: 0 12px 8px }
.settings-index button, .settings-index a { padding: 9px 12px; text-align: start; font: inherit; font-size: 14px; color: var(--text-2); background: transparent; border: 0; border-radius: 6px; cursor: pointer }
.settings-index button:hover, .settings-index button:focus-visible, .settings-index a:hover { background: var(--surface-2); color: var(--text) }
.settings-index .settings-index-link {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 9px;
  background: var(--surface-2);
  text-decoration: none;
}
.settings-index .settings-index-link:is(:hover, :focus-visible) { background: var(--surface-3); color: var(--text) }
.settings-content { min-width: 0 }
.settings-toolbar { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px; padding: 12px 0; margin-bottom: 6px; position: sticky; top: var(--shell-header-height); z-index: 2; background: var(--bg) }
.settings-toolbar .actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap }
.settings-toolbar h2 { margin: 0; font-size: 22px }
.settings-section { padding: clamp(16px, 2vw, 26px) }
.settings-section > h2 { font-size: 19px; margin: 0 0 19px }
.settings-section .settings-group { margin: 20px 0 0; padding-top: 20px }
.settings-section h2 + .settings-group { border: 0; padding: 0; margin: 0 }
.settings-section h3 { font-size: 14px; color: var(--text-2); margin-bottom: 12px }
.settings-section .field-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 22px }
.settings-section .field { min-width: 0 }
.settings-section .check + .field-grid, .settings-section .field-grid + .row { margin-top: 12px }
.settings-section, #settingsVersion, :deep(#externalSearch) { scroll-margin-top: 130px }
@media (max-width: 1000px) {
  .settings-layout { display: block }
  .settings-index { position: static; display: flex; align-items: center; flex-wrap: wrap; gap: 4px; padding: 0 0 12px; border-bottom: 1px solid var(--line) }
  .settings-index .settings-index-link { margin-top: 0; }
  .settings-index h2 { width: 100%; margin: 0 0 4px }
  .settings-index button, .settings-index a { padding: 6px 9px; background: var(--surface); border: 1px solid var(--line); border-radius: 6px; margin: 0; font-size: 13px }
}
@media (max-width: 760px) {
  .settings-toolbar { top: 64px }
  .settings-section .field-grid { grid-template-columns: minmax(0, 1fr) }
}
</style>
