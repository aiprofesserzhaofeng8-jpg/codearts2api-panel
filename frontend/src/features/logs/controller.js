import { t as tr } from '../../i18n';
import { cell, emptyRow, on, pill, row } from '../../components/controls';
import { isAbortError } from '../../api/client';
// Native DOM controller: this feature exclusively owns its static Vue subtree.
import { domState, fmtTime, toast } from '../../shared/dom';
import { api } from '../../api/client';
import { sessionState } from '../../app/session';
import { reactive } from 'vue';
export const auditPager = reactive({ page: 1, size: 50, total: 0 });
let auditRequest = 0;
export function renderLogs(logs) {
    var tb = domState.$("#logs");
    tb.textContent = "";
    if (!logs || !logs.length) {
        tb.appendChild(emptyRow(9, tr("暂无日志")));
        return;
    }
    logs.forEach(function (l) {
        var st = cell("");
        st.appendChild(pill(l.status, l.status >= 500 ? "err" : (l.status >= 400 ? "warn" : "ok")));
        var errCell = cell(l.err || "", "muted trunc");
        if (l.err)
            errCell.title = l.err;
        var elapsed = cell((l.first_token_ms == null ? "—" : l.first_token_ms + "ms") + " / " + l.latency_ms + "ms", "mono");
        elapsed.title = (l.attempt_details || []).map(function (a) {
            return tr("第 ") + a.number + tr(" 次：") + (a.duration_ms == null ? "—" : a.duration_ms + "ms") +
                (a.status ? " · " + a.status : "") + (a.error_kind ? " · " + a.error_kind : "");
        }).join("\n");
        tb.appendChild(row([
            cell(fmtTime(l.time), "muted"), cell((l.requested_model && l.requested_model !== l.model ? l.requested_model + " → " : "") + l.model, "mono"), cell(l.stream ? tr("是") : tr("否"), "mono"),
            st, elapsed, cell(l.prompt_len + " / " + l.output_len, "mono"),
            cell(l.account, "mono"), cell(l.key, "mono"), errCell
        ]));
    });
}

export function refreshLogs() {
    window.dispatchEvent(new Event("logs-health-refresh"));
    var limit = domState.$("#logLimit").value;
    return api("/admin/api/logs?limit=" + encodeURIComponent(limit)).then(function (d) {
        renderLogs(d.logs);
    }).catch(function (e) { if (isAbortError(e)) return; toast(tr("日志加载失败：") + e.message, "err"); });
}

export function loadAudit(page = auditPager.page, size = auditPager.size) {
    if (!sessionState.adminAuthenticated)
        return Promise.resolve();
    const request = ++auditRequest;
    return api("/admin/api/audit?page=" + page + "&page_size=" + size).then(function (d) {
        if (request !== auditRequest) return;
        Object.assign(auditPager, { page: d.page ?? page, size: d.page_size ?? size, total: d.total || 0 });
        var tb = domState.$("#auditRows");
        tb.textContent = "";
        (d.events || []).forEach(function (e) { tb.appendChild(row([cell(fmtTime(e.time)), cell(e.actor), cell(e.operation), cell(e.path, "mono"), cell(e.peer, "mono"), cell(e.status, "mono")])); });
        if (!tb.children.length)
            tb.appendChild(emptyRow(6, tr("暂无管理记录")));
    }).catch(function (e) { if (isAbortError(e)) return; toast(e.message, "err"); });
}

export function mountLogs() {
on("#reloadLogs", refreshLogs);
on("#clearLogs", function () {
    if (!confirm(tr("确定清空全部日志？")))
        return;
    api("/admin/api/logs", { method: "DELETE" }).then(function () { toast(tr("已清空"), "ok"); return refreshLogs(); })
        .catch(function (e) { if (isAbortError(e)) return; toast(tr("失败：") + e.message, "err"); });
});
domState.$("#logLimit").onchange = refreshLogs;
Object.assign(auditPager, { page: 1, size: 50, total: 0 });
on("#reloadAudit", () => loadAudit());
}
