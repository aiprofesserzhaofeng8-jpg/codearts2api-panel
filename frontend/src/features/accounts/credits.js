import { dateLocale, t as tr } from '../../i18n';
import { appendQuota, balanceLine } from './quota';
import { cleanup } from '../../shared/lifecycle';
import { btn, cell, mk, on, pill } from '../../components/controls';
import { refresh } from '../../shared/refresh';
// Native DOM controller: this feature exclusively owns its static Vue subtree.
import { api, isAbortError } from '../../api/client';
import { fmtNum, toast } from '../../shared/dom';
import { renderAccountCredit, currentAccountPage } from './controller';
import { createGrowth } from '../jobs/growth';
const balances = new Map();
const generations = new Map();
const jobs = new Map();
const snapshots = new Set();
const claiming = new Map();
let recovering;
// The initial job read and the page snapshot run in parallel. Only defer the
// ordinary recheck, before taking a slot, while a receipt may supersede it.
export function recoverClaimStatus(ids, pending) {
    recovering = { ids: new Set(ids), pending };
    pending.finally(() => {
        if (recovering?.pending === pending) recovering = undefined;
    });
}
let growthTasks;
const ttl = 60_000;
const balanceTime = new Intl.DateTimeFormat(dateLocale, {hour: '2-digit', minute: '2-digit', hourCycle: 'h23'});

function setBalance(id, credit) {
    const now = Date.now();
    balances.set(id, {ok: true, credit, observed: now, loadedAt: now});
}
const liveJob = id => jobs.has(id) && !jobs.get(id).controller.signal.aborted;

// The same four slots serve automatic, manual and post-claim reads.
const waiting = new Set();
let active = 0;
function withSlot(signal, read) {
    return new Promise((resolve, reject) => {
        function start() {
            waiting.delete(start);
            signal.removeEventListener('abort', cancel);
            active++;
            read().then(resolve, reject).finally(() => {
                active--;
                waiting.values().next().value?.();
            });
        }
        function cancel() {
            waiting.delete(start);
            resolve();
        }
        if (active < 4) start();
        else {
            waiting.add(start);
            signal.addEventListener('abort', cancel, { once: true });
        }
    });
}

const generation = id => generations.get(id) || 0;
const expired = id => !balances.get(id)?.loadedAt || Date.now() - balances.get(id).loadedAt > ttl;
const pageIDs = () => currentAccountPage().filter(a => a.provider !== 'custom').map(a => a.id);

export function cancelCreditReads(keep = []) {
    const visible = new Set(keep);
    for (const batch of snapshots) {
        if (!batch.controller.signal.aborted && batch.ids.some(id => !visible.has(id))) {
            batch.controller.abort();
            for (const id of batch.ids) jobs.get(id)?.controller.abort();
        }
    }
    for (const [id, job] of jobs) if (!visible.has(id)) job.controller.abort();
}

/** @param {Iterable<string>} [ids] */
export function pendingCredits(ids = jobs.keys()) {
    return Promise.all(Array.from(ids, id => jobs.get(id)?.done));
}

function readSnapshots(ids) {
    const batch = { ids, controller: new AbortController() };
    snapshots.add(batch);
    const query = new URLSearchParams({snapshot: '1'});
    ids.forEach(id => query.append('id', id));
    return api('/admin/api/credits?' + query, {signal: batch.controller.signal})
        .then(data => new Map(data.accounts.map(row => [row.id, row])))
        .finally(() => snapshots.delete(batch));
}

function schedule(id, force, snapshot) {
    const previous = jobs.get(id);
    if (previous && !previous.controller.signal.aborted) {
        previous.force ||= force;
        return previous;
    }
    const job = { controller: new AbortController(), force };
    const revision = generation(id);
    const current = () => !job.controller.signal.aborted && generation(id) === revision;
    async function read() {
        try {
            const [rows] = await Promise.all([snapshot, previous?.done]);
            if (rows) {
                const row = rows.get(id);
                if (!current()) return;
                if (row?.ok) {
                    const observed = Date.parse(row.observed_at);
                    balances.set(id, {ok: true, credit: row.credit, observed, stale: row.stale,
                        loadedAt: row.stale ? 0 : Math.min(Date.now(), observed)});
                    renderAccountCredit(id);
                    if (!job.force && !row.stale) return true;
                }
            }
            if (!job.force && recovering?.ids.has(id)) await recovering.pending;
            if (!current()) return;
            return await withSlot(job.controller.signal, async () => {
                // A manual refresh may join an ordinary read already on the wire.
                // In that case serialize its forced read on this account's slot.
                while (current()) {
                    const fresh = job.force;
                    const url = '/admin/api/credits?id=' + encodeURIComponent(id) + (fresh ? '&fresh=1' : '');
                    let data;
                    try {
                        data = await api(url, { signal: job.controller.signal });
                    } catch (error) {
                        if (current() && !fresh && job.force && !isAbortError(error)) continue;
                        throw error;
                    }
                    if (!current()) return;
                    if (!fresh && job.force) continue;
                    const row = data.accounts?.find(x => x.id === id);
                    if (!row?.ok) throw new Error(row?.error || tr('查询结果未确认'));
                    setBalance(id, row.credit);
                    renderAccountCredit(id);
                    return true;
                }
            });
        } catch (error) {
            if (!current() || isAbortError(error)) return;
            const old = balances.get(id);
            const loadedAt = Date.now();
            balances.set(id, old?.ok
                ? {...old, loadedAt, refreshError: {message: error.message, at: loadedAt}}
                : {ok: false, error: error.message, loadedAt});
            renderAccountCredit(id);
            return error;
        }
    }
    // A job waiting on a shared snapshot can retire without cancelling its peers.
    // The slot itself stays occupied until the underlying request settles.
    let retire;
    const retired = new Promise(resolve => {
        retire = () => resolve();
        job.controller.signal.addEventListener('abort', retire, {once: true});
    });
    job.done = Promise.race([read(), retired]).finally(() => {
        job.controller.signal.removeEventListener('abort', retire);
        if (jobs.get(id) === job) jobs.delete(id);
    });
    jobs.set(id, job);
    return job;
}

async function readPage(ids, force) {
    const missing = ids.filter(id => !force && !balances.has(id) && !liveJob(id));
    const snapshot = missing.length ? readSnapshots(missing) : null;
    const group = ids.map(id => schedule(id, force, missing.includes(id) ? snapshot : null));
    for (const id of missing) renderAccountCredit(id);
    const results = await Promise.all(group.map(job => job.done));
    const visible = new Set(pageIDs());
    const finished = results.filter((result, index) => result !== undefined && visible.has(ids[index]));
    if (finished.length && finished.every(result => result instanceof Error) && group.some(job => !job.reported)) {
        for (const job of group) job.reported = true;
        toast(tr('查询积分额度失败：') + finished[0].message, 'err');
    }
}

export function ensureCredits() {
    const ids = pageIDs();
    cancelCreditReads(ids);
    const needed = ids.filter(id => expired(id) && !liveJob(id) && !claiming.has(id));
    const existing = ids.filter(liveJob);
    return Promise.all([pendingCredits(existing), readPage(needed, false)]);
}

export async function refreshAccountCredit(id) {
    if (!pageIDs().includes(id)) throw new DOMException('Page changed', 'AbortError');
    const result = await schedule(id, true).done;
    if (result instanceof Error) throw result;
    if (!result) throw new DOMException('Page changed', 'AbortError');
}

export function invalidateCredit(id) {
    generations.set(id, generation(id) + 1);
    jobs.get(id)?.controller.abort();
    claiming.delete(id);
    balances.delete(id);
}

// A receipt invalidates only its own accounts. Keep the previous balance
// visible until a post-claim observation replaces it.
export function creditClaim() {
    const token = Symbol();
    const owned = new Set();
    const release = () => {
        for (const id of owned) if (claiming.get(id) === token) claiming.delete(id);
    };
    function begin(ids) {
        for (const id of ids) {
            owned.add(id);
            claiming.set(id, token);
            generations.set(id, generation(id) + 1);
        }
    }
    async function finish(ids) {
        begin(ids.filter(id => !owned.has(id) && !claiming.has(id)));
        const affected = [...new Set(ids)].filter(id => claiming.get(id) === token);
        for (const id of affected) {
            generations.set(id, generation(id) + 1);
            jobs.get(id)?.controller.abort();
            const old = balances.get(id);
            if (old) old.loadedAt = 0;
        }
        await pendingCredits(affected);
        await refresh({skipCredits: true});
        const visible = new Set(pageIDs());
        const targets = affected.filter(id => visible.has(id) && claiming.get(id) === token);
        release();
        await readPage(targets, true);
    }
    return { begin, finish, release };
}

export function accountPlanName(account) {
    const snapshot = balances.get(account.id);
    if (account.provider === 'qoder' || !snapshot?.ok || !snapshot.credit?.available) return '';
    const plan = snapshot.credit.package_name?.trim() || '';
    return /^免费\s*Token\s*额度$/i.test(plan) ? '' : plan;
}

// creditCell 渲染一个账号的积分额度：剩余/总量 + 进度条 + 重置日期。
export function creditCell(a) {
    if (a.provider === 'custom') return cell(tr('不支持额度查询'), 'muted');
    const c = cell("", "cell-stack");
    appendCredit(c, a);
    const state = balances.get(a.id);
    if (state?.refreshError) {
        const time = balanceTime.format(state.credit?.updated_at > 0 ? state.credit.updated_at * 1000 : state.observed);
        const hint = mk('span', 'sub quota-query-error', tr('刷新失败，显示的是 {time} 的值').replace('{time}', time));
        hint.title = state.refreshError.message;
        c.appendChild(hint);
    } else if (state?.stale) {
        const minutes = Math.floor((Date.now() - state.observed) / ttl);
        const label = minutes < 1 ? tr('刚刚缓存，正在复核')
            : tr('缓存于 {minutes} 分钟前').replace('{minutes}', String(minutes));
        c.appendChild(mk('span', 'sub quota-updated', label));
    }
    return c;
}

function appendCredit(c, a) {
    var st = balances.get(a.id);
    if (!st) {
        c.appendChild(mk("span", "muted", liveJob(a.id) ? tr("查询中…") : "—"));
        return;
    }
    if (!st.ok) {
        var bad = mk("span", "muted", tr("查询失败"));
        bad.title = st.error || "";
        c.appendChild(bad);
        if (st.error) c.appendChild(mk("span", "sub quota-query-error", st.error));
        return;
    }
    var info = st.credit || {};
    if (appendQuota(c, info, Date.now() / 1000, a.provider, !st.stale && !st.refreshError)) return;
    if (!info.available) {
        var accessDenied = a.status === "error" && String(a.last_err || "").indexOf("TM.00001005") >= 0;
        var none = mk("span", "muted", accessDenied ? tr("需开通码道权限") : (info.is_token_package ? tr("Token 套餐") : tr("额度未返回")));
        none.title = accessDenied ? tr("最近一次模型调用被上游拒绝：尚未获得此功能的访问权限。请使用该账号到码道官方页面核对开通状态。") : (info.reason || tr("上游未提供积分数据，不能据此判定没有套餐或余额"));
        c.appendChild(none);
        return;
    }
    const known = value => typeof value === 'number' && Number.isFinite(value) && value >= 0;
    const total = known(info.total) ? info.total : null;
    const remain = known(info.remaining) ? info.remaining : null;
    const used = known(info.used) ? info.used : total !== null && remain !== null ? Math.max(0, total - remain) : null;
    c.appendChild(remain !== null ? balanceLine(fmtNum(remain), total !== null ? '/ ' + fmtNum(total) : '') : mk('span', 'muted', tr('用量未知')));
    const pct = total > 0 && used !== null ? Math.max(0, Math.min(100, used / total * 100)) : null;
    if (pct !== null) {
        const bar = mk('div', 'bar credit-bar'); const fill = document.createElement('progress');
        fill.max = 100; fill.value = pct; fill.setAttribute('aria-label', tr('已用 ') + pct.toFixed(0) + '%');
        if (pct >= 95) bar.classList.add('err'); else if (pct >= 80) bar.classList.add('warn');
        bar.appendChild(fill); c.appendChild(bar);
    }
    var bits = used === null || a.provider === 'qoder' ? [] : [tr('已用 ') + fmtNum(used) + (pct !== null ? ' · ' + pct.toFixed(1) + '%' : '')];
    if (info.expiring)
        bits.push(tr("即将到期 ") + fmtNum(info.expiring));
    if (info.reset_date)
        bits.push(tr("重置 ") + info.reset_date);
    if (info.status && info.status !== "active" && info.status !== "unknown")
        bits.push(info.status);
    var sub = mk("span", "sub", bits.join(" · "));
    sub.title = a.provider === "qoder" ? "" : (info.package_name || "") + (info.spec_code ? (" / " + info.spec_code) : "");
    c.appendChild(sub);
}

export function mountCredits() {
    cleanup(() => {
        cancelCreditReads();
        balances.clear();
        generations.clear();
        claiming.clear();
        recovering = undefined;
        growthTasks.dispose();
    });
    growthTasks = createGrowth({ api, mk, btn, pill, onBalance(id, balance) {
        generations.set(id, generation(id) + 1);
        setBalance(id, balance);
        renderAccountCredit(id);
    } });
    on('#refreshCredits', () => readPage(pageIDs(), true));
}

export function openGrowth(account) { return growthTasks.open(account); }
export function openGrowthAccounts(accounts) { return growthTasks.openAccounts(accounts); }
