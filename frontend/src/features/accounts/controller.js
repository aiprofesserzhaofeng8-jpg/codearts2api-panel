import { mountProtocolSettings, openProtocolSettings } from "./protocol-settings";
import { appendRewardHistory, latestRewardQuery } from './reward-history';
import { brandName } from './brands';
import { t as tr } from '../../i18n';
import { copyText, downloadText } from '../../shared/dom';
import { btn, busyable, cell, emptyRow, mk, on, pill, row } from '../../components/controls';
import { serverState } from '../../shared/read-model';
import { isAbortError } from '../../api/client';
// Native DOM controller: this feature exclusively owns its static Vue subtree.
import { domState, fmtDur, fmtTime, toast } from '../../shared/dom';
import { usageSVG } from '../usage/controller';
import { cleanup, listen } from '../../shared/lifecycle';
import { checkin, claim, startVerification, rewardMessage, syncRaccoonReward } from '../jobs/welfare';
import { accountPlanName, creditCell, openGrowth, openGrowthAccounts, invalidateCredit, refreshAccountCredit, ensureCredits, cancelCreditReads, creditClaim } from './credits';
import { api } from '../../api/client';
import { refresh } from '../../shared/refresh';
import { readPreferences, savePreferences, optionalColumns, pageSizes, paginateAccounts, sortAccounts, runSelected } from './table';
export const accountsState = {};
const preferences = readPreferences();
const selected = new Set();
const expandedAccounts = new Set();
let visibleAccounts = [], bulkBusy = false, bulkPlan = null, mounted = false, lifetime = 0;
let accountPage = 1, accountFilterSignature = '';
const rewardQueries = new Map();
function refreshCredentialLabel(a) {
    if (a.non_expiring || a.permanent) return tr('无需续期');
    return a.has_refresh === true ? tr('有刷新凭据') : a.has_refresh === false ? tr('无刷新凭据') : tr('刷新凭据未知');
}
const columnNames = { platform: tr('平台'), capacity: tr('并发'), status: tr('状态'), quota: tr('额度与用量'), credential: tr('凭据'), reward: tr('奖励'), lastUsed: tr('最近使用') };
function updateSelection() {
    domState.$('.account-bulk-bar').hidden = selected.size === 0 && !bulkBusy;
    const all = domState.$('#accountSelectAll');
    all.checked = visibleAccounts.length > 0 && visibleAccounts.every(a => selected.has(a.id));
    all.indeterminate = selected.size > 0 && !all.checked;
    domState.$('#accountSelectionCount').textContent = tr('已选择 ') + selected.size;
    domState.$('#accountBulkStart').disabled = bulkBusy || selected.size === 0;
    domState.$('#accountClearSelection').disabled = bulkBusy || selected.size === 0;
    all.disabled = bulkBusy || !visibleAccounts.length;
    const mobile = domState.$('#accountSelectAllMobile');
    mobile.checked = all.checked; mobile.indeterminate = all.indeterminate; mobile.disabled = all.disabled;
    const custom = selected.size === 1 && visibleAccounts.some(a => selected.has(a.id) && a.provider === 'custom');
    const exportButton = domState.$('#accountToolsExport');
    exportButton.disabled = bulkBusy || selected.size !== 1 || custom;
    exportButton.title = custom ? tr('自定义渠道的密钥不可导出') : selected.size === 1 ? '' : tr('请先勾选一个账号');
}
function applyColumns() {
    document.querySelectorAll('.account-table [data-column]').forEach(el => { el.hidden = preferences.hidden.includes(el.dataset.column); });
}
function saveTablePreferences() {
    if (!savePreferences(preferences)) toast(tr('显示偏好仅在本次页面生效'), 'warn');
}

function goToAccountPage(page) {
    if (bulkBusy) return;
    accountPage = page; selected.clear();
    const restorePageFocus = domState.$('#accountPageNumbers').contains(document.activeElement);
    if (serverState.data) renderAccounts(serverState.data);
    domState.$('.account-table-wrap').scrollTop = 0;
    if (restorePageFocus) domState.$('#accountPageNumbers [aria-current="page"]')?.focus({ preventScroll: true });
}

function renderAccountPagination(pagination) {
    domState.$('#accountFilterCount').textContent = tr('显示 {from} 至 {to}，共 {total} 条结果').replace('{from}', pagination.from).replace('{to}', pagination.to).replace('{total}', pagination.total);
    domState.$('#accountPrevPage').disabled = bulkBusy || pagination.page === 1;
    domState.$('#accountNextPage').disabled = bulkBusy || pagination.page === pagination.pages;
    domState.$('#accountPageSize').disabled = bulkBusy;
    const numbers = domState.$('#accountPageNumbers'); numbers.textContent = '';
    pagination.links.forEach(n => {
        if (typeof n !== 'number') { numbers.appendChild(mk('span', 'account-page-gap', '…')); return; }
        const button = btn(String(n), '', () => goToAccountPage(n));
        button.setAttribute('aria-label', tr('第 {page} 页').replace('{page}', n));
        if (n === pagination.page) button.setAttribute('aria-current', 'page');
        button.disabled = bulkBusy; numbers.appendChild(button);
    });
}

accountsState.accountFilter = "all";

accountsState.accountMenuTrigger = null;

export function closeAccountMenu(restoreFocus) {
    var trigger = accountsState.accountMenuTrigger, menu = domState.$("#accountActionMenu");
    if (menu.matches(":popover-open"))
        menu.hidePopover();
    if (restoreFocus && trigger && trigger.isConnected)
        trigger.focus();
}

export function accountMenuButton(label, account, items) {
    var trigger = btn(label, "xs account-menu-trigger", function (event) {
        event.preventDefault();
        var menu = domState.$("#accountActionMenu"), same = accountsState.accountMenuTrigger === trigger && menu.matches(":popover-open");
        closeAccountMenu(false);
        if (same)
            return;
        menu.textContent = "";
        menu.setAttribute("aria-label", (account.name || tr("未命名账号")) + " · " + label);
        items.forEach(function (item) {
            var action = btn(item.label, "account-menu-item" + (item.danger ? " danger" : ""), function () {
                closeAccountMenu(true);
                return busyable(trigger, async () => { try { await item.run(); } catch (e) { if (!isAbortError(e)) toast(tr('失败：') + e.message, 'err'); } })();
            });
            if (item.danger)
                action.classList.add("account-menu-danger");
            menu.appendChild(action);
        });
        accountsState.accountMenuTrigger = trigger;
        trigger.classList.add("account-menu-open");
        trigger.setAttribute("aria-expanded", "true");
        menu.showPopover({ source: trigger });
        menu.querySelector("button").focus();
    });
    trigger.type = "button";
    trigger.setAttribute("aria-expanded", "false");
    trigger.setAttribute("aria-controls", "accountActionMenu");
    // Associate the invoker so native light-dismiss does not close the menu
    // before this button's click handler decides whether to toggle it shut.
    trigger.popoverTargetElement = domState.$("#accountActionMenu");
    var chevron = usageSVG("svg", { viewBox: "0 0 24 24", class: "ico", "aria-hidden": "true" });
    chevron.appendChild(usageSVG("path", { d: "m6 9 6 6 6-6" }));
    trigger.appendChild(chevron);
    return trigger;
}

function accountIconButton(label, path, action, danger = false) {
    const button = btn('', 'xs account-icon-action' + (danger ? ' danger' : ''), action);
    button.title = label; button.setAttribute('aria-label', label);
    const icon = usageSVG('svg', { viewBox: '0 0 24 24', class: 'ico', 'aria-hidden': 'true' });
    icon.appendChild(usageSVG('path', { d: path })); button.append(icon, mk('span', '', label));
    return button;
}

export function renderAccounts(d, {skipCredits = false} = {}) {
    closeAccountMenu(false);
    const body = domState.$("#accounts");
    const openErrors = new Set(Array.from(body.querySelectorAll('.reward-error[open]'), el => el.closest('tr').dataset.accountId));
    const tb = document.createDocumentFragment();
    const commitRows = () => {
        const scroller = domState.$('.account-table-wrap');
        const top = scroller.scrollTop, left = scroller.scrollLeft;
        body.replaceChildren(tb);
        applyColumns();
        scroller.scrollTop = top; scroller.scrollLeft = left;
    };
    var accts = d.accounts || [];
    const accountIDs = new Set(accts.map(a => a.id));
    expandedAccounts.forEach(id => { if (!accountIDs.has(id)) expandedAccounts.delete(id); });
    domState.$("#accountGrowth").classList.toggle("hidden", domState.$("#accountProvider").value !== "workbuddy");
    domState.$("#accountGrowth").disabled = !accts.some(function (a) { return a.provider === "workbuddy" && a.growth_tasks_supported; });
    var counts = { ready: 0, cooling: 0, paused: 0, disabled: 0, busy: 0 };
    var inFlight = 0;
    accts.forEach(function (a) {
        var status = accountState(a);
        counts[status] = (counts[status] || 0) + 1;
        inFlight += a.pool ? a.pool.in_flight || 0 : 0;
    });
    domState.$("#navAccountCount").textContent = accts.length;
    domState.$("#accountCount").textContent = accts.length + tr(" 个账号");
    var stats = domState.$("#poolStats");
    stats.textContent = "";
    [
        { label: tr("账号总数"), value: accts.length },
        { label: tr("可调度"), value: counts.ready, tone: "good" },
        { label: tr("冷却中"), value: counts.cooling, tone: "warning" },
        { label: tr("暂停 / 停用"), value: counts.paused + " / " + counts.disabled },
        { label: tr("在途请求"), value: inFlight },
        { label: tr("调度策略"), value: ({ least_inflight: tr("最少并发"), round_robin: tr("轮询"), sequential_exhaust: tr("顺序耗尽") })[((d.settings || {}).pool || {}).strategy] || "—", text: true }
    ].forEach(function (item) {
        var stat = mk("div", "pool-stat");
        if (item.tone)
            stat.classList.add(item.tone);
        stat.appendChild(mk("div", item.text ? "stat-value text-value" : "stat-value", item.value));
        stat.appendChild(mk("div", "stat-label", item.label));
        stats.appendChild(stat);
    });
    var query = domState.$("#accountSearch").value.trim().toLowerCase();
    var visible = accts.filter(function (a) {
        return (!domState.$("#accountProvider").value || (a.provider || "codearts") === domState.$("#accountProvider").value) && (accountsState.accountFilter === "all" || accountState(a) === accountsState.accountFilter) &&
            (!query || [a.name, a.source, sourceName(a.source), brandName(a.provider || "codearts"), a.provider, a.scope].join(" ").toLowerCase().indexOf(query) !== -1);
    });
    const signature = JSON.stringify([query, domState.$('#accountProvider').value, accountsState.accountFilter, preferences.sort]);
    if (signature !== accountFilterSignature) {
        accountPage = 1; accountFilterSignature = signature;
        domState.$('.account-table-wrap').scrollTop = 0;
    }
    const pagination = paginateAccounts(sortAccounts(visible, preferences.sort), accountPage, preferences.pageSize);
    if (accountPage !== pagination.page) domState.$('.account-table-wrap').scrollTop = 0;
    accountPage = pagination.page; visible = pagination.items;
    const changedPage = visibleAccounts.map(a => a.id).join('\0') !== visible.map(a => a.id).join('\0');
    visibleAccounts = visible;
    if (changedPage) {
        cancelCreditReads(currentAccountPage().map(a => a.id));
        if (!skipCredits) queueMicrotask(() => { if (mounted) ensureCredits(); });
    }
    // Selection is scoped to the current page, never to unseen matching accounts.
    const visibleIDs = new Set(visible.map(a => a.id));
    selected.forEach(id => { if (!visibleIDs.has(id)) selected.delete(id); });
    updateSelection();
    renderAccountPagination(pagination);
    applyColumns();
    if (!accts.length) {
        const empty = emptyRow(10, tr("还没有上游账号"));
        empty.cells[0].append(" ", btn(tr("添加账号"), "xs", () => domState.$("#addAccount").click()));
        tb.appendChild(empty);
        commitRows(); return;
    }
    if (!visible.length) {
        tb.appendChild(emptyRow(10, tr("没有符合条件的账号，请更换筛选条件。")));
        commitRows(); return;
    }
    visible.forEach(function (a) {
        var statusCell = cell("");
        const state = accountState(a);
        const labels = { ready: tr('可调度'), paused: tr('已暂停选号'), cooling: tr('冷却中'), busy: tr('并发已满'), disabled: tr('已停用'), unknown: tr('待检查') };
        statusCell.appendChild(mk('span', 'record-status record-' + (Object.hasOwn(labels,state)?state:'unknown'), labels[state] || tr('待检查')));
        if (a.pool?.cooldown_remaining_sec > 0) statusCell.appendChild(mk('div', 'sub', tr('剩余 ') + fmtDur(a.pool.cooldown_remaining_sec)));
        if (a.last_err) statusCell.appendChild(mk('div', 'sub err-text account-last-error', a.last_err));
        else if (a.status === 'error') statusCell.appendChild(mk('div', 'sub err-text', tr('最近检查失败')));
        if (a.failures > 0) statusCell.appendChild(mk('div', 'sub', tr('失败次数：') + a.failures));
        statusCell.title = tr('调度状态来自账号池，不代表所有模型或额度窗口均可用') + (a.cooldown_reason ? ' · ' + a.cooldown_reason : '');
        const capacity = cell(a.pool ? a.pool.in_flight + " / " + a.pool.max_in_flight : "—", "mono");
        capacity.title = tr("在途请求") + " / " + tr("并发上限");
        statusCell.title = (a.max_in_flight > 0 ? tr("独立并发上限：") + a.max_in_flight : tr("并发上限使用全局默认值")) + (statusCell.title ? "；" + statusCell.title : "");
        var expCell = cell("", "cell-stack");
        if (a.non_expiring) {
            expCell.appendChild(mk("span", "mono", tr("长期密钥")));
            expCell.appendChild(mk("span", "sub", tr("有效性以上游为准")));
        }
        else if (a.permanent) {
            // 永久 AK/SK：没有过期时间，也不参与续期。
            expCell.appendChild(mk("span", "mono", tr("永不过期")));
            expCell.appendChild(mk("span", "sub", "IAM AK/SK"));
        }
        else if (a.expires_at) {
            expCell.title = fmtTime(a.expires_at);
            var left = mk('span', 'mono', a.expires_in <= 0 ? tr('已过期') : fmtDur(a.expires_in) + tr('后到期'));
            if (a.expires_in !== undefined && a.expires_in <= 300)
                left.classList.add("warn-text");
            expCell.appendChild(left);
        }
        else {
            expCell.appendChild(mk("span", "mono", "—"));
        }
        expCell.appendChild(mk('span', 'sub', refreshCredentialLabel(a)));
        var claimCell = cell("", "cell-stack");
        const queried = latestRewardQuery(a, rewardQueries.get(a.id));
        const rewardState = queried?.state;
        const manual = a.provider === 'raccoon' && !a.claimed_today &&
            ['verification_required', 'reauth_required', 'unavailable'].includes(rewardState || a.last_claim_state);
        if (a.daily_claim_supported === false) {
            claimCell.appendChild(mk("span", "muted", "—"));
            claimCell.title = tr("未提供签到接口");
        }
        else if (rewardState === 'claimed' || rewardState === 'already_claimed' || ((!rewardState || a.provider === 'raccoon') && a.claimed_today)) {
            claimCell.appendChild(pill(tr("已领"), "ok"));
        }
        else if (rewardState === 'claimable') claimCell.appendChild(pill(tr('可领取'), 'ok'));
        else {
            claimCell.appendChild(pill(({ verification_required: tr('待验证'), reauth_required: tr('需重新授权'), unavailable: tr("暂不可领"), unknown: tr("待确认"), failed: queried ? tr("领取失败") : tr("上次失败") })[rewardState || a.last_claim_state] || tr("待查询"), "warn"));
        }
        if (manual && a.enabled && (rewardState || a.last_claim_state) === 'verification_required') {
            claimCell.appendChild(btn(tr('验证领取'), 'xs primary', () => startVerification([a.id])));
        }
        appendRewardHistory(claimCell, a, queried, openErrors.has(a.id));
        var ops = cell("", "actions-cell"), actions = mk("div", "account-actions");
        actions.appendChild(accountIconButton(tr("并发设置"), "M12 3v18M3 12h18", () => openAccountConcurrency(a)));
        actions.appendChild(accountIconButton(tr("探活"), "m3 12 4 0 3-8 4 16 3-8h4", () => checkin(a.id)));
        if (manual && a.enabled && a.daily_claim_supported !== false) {
            actions.appendChild(btn(tr('刷新领取状态'), 'xs claim-status-action', async () => {
                try { toast((await queryRewards(a)).message); }
                catch (e) { if (!isAbortError(e)) toast(e.message, 'err'); }
            }));
        }
        if (rewardState === 'claimable' && a.daily_claim_supported !== false)
            actions.appendChild(btn(a.provider && a.provider !== "codearts" ? tr("每日签到") : tr("领福利"), "xs", async function () { rewardQueries.delete(a.id); await claim(a.id); }));
        var more = [
            ...(a.provider === 'custom'
              ? [{label: tr('更换渠道密钥'), run: () => window.dispatchEvent(new CustomEvent('account-channel', {detail:{id:a.id, name:a.name, base:a.channel_base_url}}))}]
              : [{label: tr('出站代理'), run: () => window.dispatchEvent(new CustomEvent('account-egress', {detail:a.id}))}]),
            { label: tr('并发设置'), run: () => openAccountConcurrency(a) },
            { label: tr('模型健康'), run: () => openModelHealth(a) },
            ...(a.provider === 'custom' ? [] : [
              { label: tr('刷新额度'), run: () => refreshAccountCredit(a.id) },
              { label: tr("导出"), run: () => exportSession(a.id) },
            ]),
            { label: a.enabled ? tr("停用") : tr("启用"), run: function () { return accountOp("toggle", { id: a.id }); } },
            { label: a.paused ? tr("恢复选号") : tr("暂停选号"), run: function () { return accountOp(a.paused ? "resume" : "pause", { id: a.id }); } }
        ];
        more.unshift({label: tr('同步上游模型'), run: () => window.dispatchEvent(new CustomEvent('account-model-list', { detail: { id: a.id, name: a.name || a.id, enabled: a.enabled } }))});
        if (a.api_protocol_options?.length) more.unshift({label: tr('API 协议'), run: () => openProtocolSettings(a)});
        if (a.daily_claim_supported !== false) {
            more.unshift({ label: tr('查询奖励'), run: () => queryRewards(a) });
            if (!manual) more.push({ label: tr('领取可领奖励'), run: async () => { rewardQueries.delete(a.id); await claim(a.id); } });
        }
        if (a.growth_tasks_supported)
            more.unshift({ label: tr("成长任务"), run: function () { return openGrowth(a); } });
        if (a.source === "desktop")
            more.push({ label: tr("重读"), run: function () { return accountOp("reimport", { id: a.id }); } });
        if (a.failures > 0 || (a.pool && a.pool.cooldown_remaining_sec > 0) || Object.keys(a.model_health || {}).some(function (m) { return a.model_health[m].failures > 0; }))
            more.push({ label: tr("解除冷却 / 清错"), run: function () { return accountOp("clear-errors", { id: a.id }); } });
        more.push({ label: tr("删除"), danger: true, run: function () { showDeleteAccount(a); } });
        actions.appendChild(btn(tr("删除"), "xs account-icon-action danger row-action row-delete", () => showDeleteAccount(a)));
        const menuButton = accountMenuButton(tr("更多"), a, more); menuButton.classList.add("account-icon-action"); actions.appendChild(menuButton);
        if (bulkBusy) actions.querySelectorAll('button').forEach(b => { b.disabled = true; });
        ops.appendChild(actions);
        var identity = cell("", "account-identity");
        var who = mk("div", "account-who");
        const select = document.createElement('input'); select.type = 'checkbox'; select.checked = selected.has(a.id); select.disabled = bulkBusy;
        select.setAttribute('aria-label', tr('选择账号：') + (a.name || a.id));
        select.onchange = () => { if (select.checked) selected.add(a.id); else selected.delete(a.id); updateSelection(); };
        const selectionCell = cell("", "account-selection"); selectionCell.appendChild(select);

        var info = mk("div", "account-name");
        info.appendChild(mk("strong", "account-title", a.name || tr("未命名账号")));
        const platform = cell("", "account-platform-cell");
        platform.appendChild(pill(brandName(a.provider || 'codearts') + (a.scope && a.provider !== 'custom' ? ' · ' + (a.provider === 'opencode' ? (a.scope === 'go' ? 'Go' : 'Zen') : ['workbuddy', 'qoder', 'trae', 'teleagent', 'mobileclaw', 'officeace', 'raccoon'].includes(a.provider) ? (a.scope === 'global' ? tr('国际') : tr('国内')) : a.scope) : '')));
        const plan = accountPlanName(a);
        if (plan) platform.appendChild(pill(plan, 'account-platform-plan'));
        info.appendChild(mk("span", "account-caption", a.channel_base_url ? new URL(a.channel_base_url).host : sourceName(a.source)));
        who.appendChild(info);
        identity.appendChild(who);
        const quota = creditCell(a);
        var r = row([selectionCell, identity, platform, statusCell, capacity, quota, expCell, claimCell, cell(fmtTime(a.last_used), 'muted nowrap'), ops]);
        r.dataset.state = accountState(a);
        r.dataset.accountId = a.id;
        const toggle = btn('', 'xs account-summary-toggle', () => {
            if (expandedAccounts.has(a.id)) expandedAccounts.delete(a.id); else expandedAccounts.add(a.id);
            syncDisclosure();
        });
        function syncDisclosure() {
            const open = expandedAccounts.has(a.id);
            r.dataset.expanded = String(open);
            toggle.setAttribute('aria-expanded', String(open));
            toggle.textContent = open ? tr('收起详情') : tr('展开详情');
        }
        syncDisclosure();
        selectionCell.prepend(toggle);
        const columns = ['select', 'identity', 'platform', 'status', 'capacity', 'quota', 'credential', 'reward', 'lastUsed', 'actions'];
        const labelsForCells = [tr('选择账号'), tr('名称'), tr('平台'), tr('状态'), tr('并发'), tr('额度与用量'), tr('凭据有效期'), tr('奖励'), tr('最近使用'), tr('操作')];
        Array.from(r.children).forEach(function (td, i) { td.dataset.label = labelsForCells[i]; td.dataset.column = columns[i]; });
        if (a.last_err)
            r.title = a.last_err;
        tb.appendChild(r);
    });
    commitRows();
}

export function accountState(a) {
    if (!a.enabled)
        return "disabled";
    if (a.paused)
        return "paused";
    return a.pool?.state || "unknown";
}

export function sourceName(source) { return ({ browser: tr("浏览器登录"), desktop: tr("桌面端导入"), manual: tr("手工录入"), session: tr("会话导入") })[source] || source || "—"; }

export function accountOp(action, extra) {
    var body = { action: action };
    if (extra)
        for (var k in extra)
            body[k] = extra[k];
    return api("/admin/api/accounts", { method: "POST", body: body }).then(function () {
        toast(tr("操作成功"), "ok");
        return refresh();
    }).catch(function (e) { if (isAbortError(e)) return; toast(tr("失败：") + e.message, "err"); });
}

export function exportSession(id) {
    toast(tr("导出中…"));
    return api("/admin/api/accounts", { method: "POST", body: { action: "export", id: id } }).then(function (r) {
        const name = (r.name || id).replace(/[<>:"/\\|?*\x00-\x1f]/g, "_").slice(0, 80);
        downloadText("account-" + name + ".json", r.session_json, "application/json;charset=utf-8");
        toast(tr("已导出登录凭据，请勿外传"), "ok");
    }).catch(function (e) { if (isAbortError(e)) return; toast(tr("导出失败：") + e.message, "err"); });
}

accountsState.deletingAccount = null;

accountsState.deleteBusy = false;

export function showDeleteAccount(account) {
    accountsState.deletingAccount = account;
    domState.$("#deleteAccountName").textContent = account.name || account.id;
    domState.$("#deleteAccountError").classList.add("hidden");
    domState.$("#deleteAccountConfirm").disabled = false;
    if (!domState.$("#deleteAccountDialog").open)
        domState.$("#deleteAccountDialog").showModal();
}

accountsState.concurrencyAccountID = "";

accountsState.concurrencySaving = false;

export function openAccountConcurrency(a) {
    accountsState.concurrencyAccountID = a.id;
    var defaults = ((serverState.data || {}).settings || {}).pool || {};
    var fallback = defaults.max_in_flight || 2;
    domState.$("#accountConcurrencyName").textContent = a.name || tr("未命名账号");
    domState.$("#accountConcurrencyDefault").checked = !(a.max_in_flight > 0);
    domState.$("#accountConcurrencyDefaultHint").textContent = tr("当前全局默认值：") + fallback;
    domState.$("#accountConcurrencyLimit").value = a.max_in_flight > 0 ? a.max_in_flight : fallback;
    domState.$("#accountConcurrencyLimit").disabled = domState.$("#accountConcurrencyDefault").checked;
    domState.$("#accountConcurrencyError").textContent = "";
    domState.$("#accountConcurrencyDialog").showModal();
}

export function closeAccountConcurrency() { if (!accountsState.concurrencySaving) {
    domState.$("#accountConcurrencyDialog").close();
    accountsState.concurrencyAccountID = "";
} }

export function openModelHealth(a) {
    var tb = domState.$("#modelHealthRows");
    tb.textContent = "";
    Object.keys(a.model_health || {}).sort().forEach(function (model) { var v = a.model_health[model]; var remaining = Math.max(0, v.cooldown_until - Math.floor(Date.now() / 1000)); tb.appendChild(row([cell(model, "mono"), cell(v.failures), cell(remaining ? tr("冷却 ") + remaining + tr(" 秒") : tr("可调度")), cell(fmtTime(v.updated_at)), cell(v.last_error || "—", "muted")])); });
    if (!tb.children.length)
        tb.appendChild(emptyRow(5, tr("暂无模型请求记录")));
    domState.$("#modelHealthDialog").showModal();
}

export function mountAccounts() {
mountProtocolSettings();
mounted = true; lifetime++;
cleanup(() => { mounted = false; lifetime++; visibleAccounts = []; selected.clear(); expandedAccounts.clear(); rewardQueries.clear(); bulkPlan = null; bulkBusy = false; accountPage = 1; accountFilterSignature = ''; });
domState.$('#accountSort').value = preferences.sort;
domState.$('#accountSort').dispatchEvent(new Event('input'));
listen(domState.$('#accountSort'), 'change', e => { preferences.sort = e.target.value; saveTablePreferences(); if (serverState.data) renderAccounts(serverState.data); });
domState.$('#accountPageSize').value = String(preferences.pageSize);
listen(domState.$('#accountPageSize'), 'change', e => {
    if (bulkBusy) return;
    const size = Number(e.target.value); if (!pageSizes.includes(size)) return;
    preferences.pageSize = size; saveTablePreferences(); goToAccountPage(1);
});
on('#accountPrevPage', () => goToAccountPage(accountPage - 1));
on('#accountNextPage', () => goToAccountPage(accountPage + 1));
on('#verifyRaccoonQueue', () => {
    const targets = (serverState.data?.accounts || []).filter(a => {
        if (a.provider !== 'raccoon' || !a.enabled || a.claimed_today) return false;
        const checked = rewardQueries.get(a.id);
        const state = checked && checked.at >= (a.last_claim_at || 0) * 1000 ? checked.state : a.last_claim_state;
        return state === 'verification_required';
    });
    startVerification(targets.map(a => a.id));
});
const toolsMenu = domState.$('#accountToolsMenu');
listen(toolsMenu, 'beforetoggle', e => domState.$('#accountToolsToggle').setAttribute('aria-expanded', String(e.newState === 'open')));
listen(toolsMenu, 'toggle', e => { if (e.newState === 'open') toolsMenu.querySelector('button:not(:disabled)')?.focus({ preventScroll: true }); });
listen(toolsMenu, 'click', e => { if (e.target.closest('.account-tools-item')) toolsMenu.hidePopover(); });
listen(toolsMenu, 'keydown', e => {
    const buttons = Array.from(toolsMenu.querySelectorAll('button:not(:disabled)'));
    const index = buttons.indexOf(document.activeElement);
    const next = e.key === 'ArrowDown' ? (index + 1) % buttons.length : e.key === 'ArrowUp' ? (index - 1 + buttons.length) % buttons.length : e.key === 'Home' ? 0 : e.key === 'End' ? buttons.length - 1 : -1;
    if (next >= 0) { e.preventDefault(); buttons[next].focus(); }
});
on('#accountToolsImport', () => { toolsMenu.hidePopover(); domState.$('#addAccount').click(); domState.$('#accountMethodImport').click(); });
on('#accountToolsExport', () => { if (bulkBusy || selected.size !== 1) return; const account = visibleAccounts.find(a => selected.has(a.id)); if (account) return exportSession(account.id); });
const columnOptions = domState.$('#accountColumnOptions'); columnOptions.textContent = '';
optionalColumns.forEach(key => {
    const button = btn('', 'account-column-option', () => {
        preferences.hidden = preferences.hidden.includes(key) ? preferences.hidden.filter(x => x !== key) : [...preferences.hidden, key];
        button.setAttribute('aria-checked', String(!preferences.hidden.includes(key))); saveTablePreferences(); applyColumns();
    });
    button.dataset.columnOption = key; button.setAttribute('role', 'checkbox'); button.setAttribute('aria-checked', String(!preferences.hidden.includes(key)));
    const tick = usageSVG('svg', { viewBox: '0 0 24 24', class: 'ico', 'aria-hidden': 'true' }); tick.appendChild(usageSVG('path', { d: 'm5 12 4 4L19 6' }));
    button.append(mk('span', '', columnNames[key]), tick); columnOptions.appendChild(button);
});
['#accountSelectAll', '#accountSelectAllMobile'].forEach(selector => listen(domState.$(selector), 'change', e => { visibleAccounts.forEach(a => { if (e.target.checked) selected.add(a.id); else selected.delete(a.id); }); if (serverState.data) renderAccounts(serverState.data); }));
on('#accountClearSelection', () => { selected.clear(); if (serverState.data) renderAccounts(serverState.data); });
listen(domState.$('#accountStatusFilter'), 'change', e => { accountsState.accountFilter = e.target.value; if (serverState.data) renderAccounts(serverState.data); });
on('#accountBulkStart', prepareBulk);
listen(domState.$('#accountBulkConfirm'), 'click', executeBulk);
on('#accountBulkClose', () => { if (!bulkBusy) domState.$('#accountBulkDialog').close(); });
listen(domState.$('#accountBulkDialog'), 'cancel', e => { if (bulkBusy) e.preventDefault(); });

listen(domState.$("#accountActionMenu"), "beforetoggle", function (event) {
    if (event.newState === "closed" && accountsState.accountMenuTrigger) {
        accountsState.accountMenuTrigger.classList.remove("account-menu-open");
        accountsState.accountMenuTrigger.setAttribute("aria-expanded", "false");
        accountsState.accountMenuTrigger = null;
    }
});
listen(domState.$("#accountActionMenu"), "keydown", function (event) {
    if (event.key === "Escape") {
        event.preventDefault();
        closeAccountMenu(true);
        return;
    }
    var buttons = Array.from(this.querySelectorAll("button")), index = buttons.indexOf(document.activeElement);
    if (event.key === "ArrowDown")
        index = (index + 1) % buttons.length;
    else if (event.key === "ArrowUp")
        index = (index - 1 + buttons.length) % buttons.length;
    else if (event.key === "Home")
        index = 0;
    else if (event.key === "End")
        index = buttons.length - 1;
    else
        return;
    event.preventDefault();
    buttons[index].focus();
});
listen(domState.$("#accountActionMenu"), "focusout", function (event) {
    if (event.relatedTarget && !this.contains(event.relatedTarget) && event.relatedTarget !== accountsState.accountMenuTrigger)
        closeAccountMenu(false);
});
listen(domState.$("#accountProvider"), "change", function () { if (serverState.data)
    renderAccounts(serverState.data); });
on("#accountGrowth", function () {
    return openGrowthAccounts(((serverState.data && serverState.data.accounts) || []).filter(function (a) { return a.provider === "workbuddy" && a.growth_tasks_supported; }));
});
listen(domState.$("#accountSearch"), "input", function () { if (serverState.data)
    renderAccounts(serverState.data); });
function cancelDeleteAccount() {
    if (accountsState.deleteBusy) return;
    domState.$("#deleteAccountDialog").close();
    accountsState.deletingAccount = null;
}
on("#deleteAccountClose", cancelDeleteAccount);
on("#deleteAccountCancel", cancelDeleteAccount);
listen(domState.$("#deleteAccountDialog"), "cancel", function (e) { if (accountsState.deleteBusy)
    e.preventDefault();
else
    accountsState.deletingAccount = null; });
on("#deleteAccountConfirm", function () {
    if (!accountsState.deletingAccount || accountsState.deleteBusy)
        return;
    var id = accountsState.deletingAccount.id;
    accountsState.deleteBusy = true;
    domState.$("#deleteAccountCancel").disabled = domState.$("#deleteAccountClose").disabled = true;
    domState.$("#deleteAccountError").classList.add("hidden");
    return api("/admin/api/accounts", { method: "POST", body: { action: "remove", id: id } }).then(function (r) {
        if (!r.ok || r.removed_id !== id)
            throw new Error(tr("删除未完成，请刷新后重试"));
        invalidateCredit(id);
        accountsState.deletingAccount = null;
        domState.$("#deleteAccountDialog").close();
        toast(tr("账号已删除"), "ok");
        return refresh();
    }).catch(function (e) { if (isAbortError(e)) return; domState.$("#deleteAccountError").textContent = e.message; domState.$("#deleteAccountError").classList.remove("hidden"); })
        .finally(function () { accountsState.deleteBusy = false; domState.$("#deleteAccountCancel").disabled = domState.$("#deleteAccountClose").disabled = false; });
});
listen(domState.$("#accountConcurrencyDefault"), "change", function () { domState.$("#accountConcurrencyLimit").disabled = this.checked; });
on("#accountConcurrencyClose", closeAccountConcurrency);
on("#accountConcurrencyCancel", closeAccountConcurrency);
listen(domState.$("#accountConcurrencyDialog"), "cancel", function (e) { e.preventDefault(); closeAccountConcurrency(); });
on("#accountConcurrencySave", function () {
    if (accountsState.concurrencySaving || !accountsState.concurrencyAccountID)
        return;
    var useDefault = domState.$("#accountConcurrencyDefault").checked, input = domState.$("#accountConcurrencyLimit"), value = useDefault ? 0 : Number(input.value);
    if (!useDefault && (!input.value.trim() || !input.checkValidity() || !Number.isInteger(value) || value < 1 || value > 32)) {
        domState.$("#accountConcurrencyError").textContent = tr("请填写 1–32 的整数并发上限");
        return;
    }
    accountsState.concurrencySaving = true;
    domState.$("#accountConcurrencyError").textContent = "";
    ["#accountConcurrencyDefault", "#accountConcurrencyLimit", "#accountConcurrencyCancel", "#accountConcurrencyClose"].forEach(function (id) { domState.$(id).disabled = true; });
    var id = accountsState.concurrencyAccountID;
    return api("/admin/api/accounts", { method: "POST", body: { action: "concurrency", id: id, max_in_flight: value } }).then(function (r) {
        if (!r.ok || r.id !== id || r.max_in_flight !== value)
            throw new Error(tr("保存结果未确认，请刷新账号列表核对"));
        domState.$("#accountConcurrencyDialog").close();
        accountsState.concurrencyAccountID = "";
        toast(tr("并发设置已保存"), "ok");
        return refresh();
    }).catch(function (e) { if (isAbortError(e)) return; domState.$("#accountConcurrencyError").textContent = tr("保存失败：") + e.message; }).finally(function () {
        accountsState.concurrencySaving = false;
        ["#accountConcurrencyDefault", "#accountConcurrencyCancel", "#accountConcurrencyClose"].forEach(function (id) { domState.$(id).disabled = false; });
        domState.$("#accountConcurrencyLimit").disabled = domState.$("#accountConcurrencyDefault").checked;
    });
});
on("#modelHealthClose", function () { domState.$("#modelHealthDialog").close(); });
on("#copyBaseURL", function () { return copyText(location.origin + "/v1", tr("API 地址已复制")); });
domState.$("#apiBaseURL").textContent = location.origin + "/v1";
}

async function queryRewards(a) {
    const r = await api('/admin/api/welfare?id=' + encodeURIComponent(a.id));
    if (r.id !== a.id || !Array.isArray(r.campaigns)) throw new Error(tr('查询结果未确认'));
    const state = r.daily_status || (r.claimable_count > 0 ? 'claimable' : 'unknown');
    rewardQueries.set(a.id, { state, at: Date.now(), claimAt: a.last_claim_at, message: r.message });
    await syncRaccoonReward(r);
    if (serverState.data) renderAccounts(serverState.data);
    const message = r.provider === 'raccoon' ? rewardMessage(state, r.message) : r.message;
    return { state, message: message || tr('奖励查询完成') };
}

function prepareBulk() {
    if (bulkBusy) return;
    const targets = visibleAccounts.filter(a => selected.has(a.id)).map(a => ({ ...a }));
    if (!targets.length) return;
    const control = domState.$('#accountBulkAction');
    bulkPlan = { action: control.value, targets };
    domState.$('#accountBulkSummary').textContent = control.selectedOptions[0].textContent + ' · ' + targets.length + tr(' 个账号');
    const list = domState.$('#accountBulkTargets'); list.textContent = '';
    targets.forEach(a => list.appendChild(mk('li', '', (a.name || a.id) + ' · ' + (a.provider || 'codearts'))));
    domState.$('#accountBulkResults').textContent = '';
    domState.$('#accountBulkConfirm').disabled = false;
    domState.$('#accountBulkConfirm').classList.toggle('danger', control.value === 'remove');
    domState.$('#accountBulkDialog').showModal();
}

async function executeBulk() {
    if (bulkBusy || !bulkPlan) return;
    const { action, targets } = bulkPlan; bulkPlan = null; bulkBusy = true;
    domState.$('#accountBulkConfirm').disabled = true;
    domState.$('#accountBulkClose').disabled = true;
    ['#checkinAll', '#claimAll', '#refreshCredits'].forEach(id => { domState.$(id).disabled = true; });
    if (serverState.data) renderAccounts(serverState.data);
    const currentLifetime = lifetime;
    const active = () => mounted && lifetime === currentLifetime;
    const credits = action === 'claim' ? creditClaim() : null;
    const claimed = [];
    let completed = 0;
    try {
        await runSelected(targets, async a => {
            // Account disappearance never becomes an unscoped all-account request.
            if (!a.id || !(serverState.data?.accounts || []).some(current => current.id === a.id)) throw new Error(tr('账号已不存在'));
            if (a.provider === 'custom' && ['credits','rewards','claim'].includes(action)) return tr('该渠道不支持此操作');
            if (action === 'credits') { await refreshAccountCredit(a.id); return tr('额度已刷新'); }
            if (action === 'rewards' || action === 'claim') {
                if (a.daily_claim_supported === false) return tr('已跳过：未提供签到接口');
                const reward = await queryRewards(a);
                if (action === 'rewards') return reward.message;
                if (reward.state !== 'claimable') return tr('已跳过：当前未确认可领取') + ' · ' + reward.message;
            }
            if (action === 'probe' || action === 'claim') {
                credits?.begin([a.id]);
                const r = await api(action === 'probe' ? '/admin/api/checkin' : '/admin/api/claim', { method: 'POST', body: { id: a.id } });
                const entry = (r.results || []).find(x => x.id === a.id);
                if (credits && entry) claimed.push(entry.id);
                if (!entry || !entry.ok) throw new Error(entry?.err || entry?.message || tr('操作结果未确认'));
                if (action === 'claim') { rewardQueries.delete(a.id); }
                return entry.message || tr('操作成功');
            }
            if (!['pause', 'resume', 'clear-errors', 'remove'].includes(action)) throw new Error(tr('未知操作'));
            const r = await api('/admin/api/accounts', { method: 'POST', body: { action, id: a.id } });
            if (!r.ok || (action === 'remove' && r.removed_id !== a.id)) throw new Error(tr('操作结果未确认'));
            if (action === 'remove') { invalidateCredit(a.id); selected.delete(a.id); }
            return tr('操作成功');
        }, result => {
            completed++;
            if (!active()) return;
            domState.$('#accountBulkResults').appendChild(mk('p', result.ok ? 'ok-text' : 'err-text', result.name + ': ' + result.message));
        }, active);
        if (active()) {
            domState.$('#accountBulkResults').appendChild(mk('p', 'hint', tr('已处理 ') + completed + ' / ' + targets.length));
            if (credits) await credits.finish(claimed);
            else await refresh();
        }
    } catch (e) {
        if (active()) domState.$('#accountBulkResults').appendChild(mk('p', 'err-text', tr('刷新列表失败：') + e.message));
    } finally {
        credits?.release();
        if (active()) {
            bulkBusy = false;
            domState.$('#accountBulkConfirm').disabled = true;
            domState.$('#accountBulkClose').disabled = false;
            ['#checkinAll', '#claimAll', '#refreshCredits'].forEach(id => { domState.$(id).disabled = false; });
            if (serverState.data) renderAccounts(serverState.data);
        }
    }
}

export function currentAccountPage() { return mounted && domState.$('#tab-accounts')?.classList.contains('on') ? visibleAccounts.slice() : []; }

// Replace only quota content and its plan badge. Preserve the row's focus,
// selection, open controls and column visibility as other accounts finish.
export function renderAccountCredit(id) {
    const account = currentAccountPage().find(a => a.id === id);
    if (!account) return;
    const row = Array.from(domState.$('#accounts').rows).find(row => row.dataset.accountId === id);
    if (!row) return;
    const quota = row.querySelector('[data-column="quota"]');
    const updated = creditCell(account);
    quota.className = updated.className;
    quota.replaceChildren(...updated.childNodes);
    const platform = row.querySelector('[data-column="platform"]');
    platform.querySelector('.account-platform-plan')?.remove();
    const plan = accountPlanName(account);
    if (plan) platform.appendChild(pill(plan, 'account-platform-plan'));
}
