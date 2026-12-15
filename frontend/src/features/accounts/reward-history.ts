import type { components } from '../../api/generated/admin';
import { mk } from '../../components/controls';
import { t as tr } from '../../i18n';
import { fmtTime } from '../../shared/dom';

type History = Pick<components['schemas']['Account'], 'provider' | 'last_claim_state' | 'last_claim_at' | 'last_claim_msg' | 'last_claim_err' | 'claimed_today' | 'daily_claim_supported'>;
type Query = { at: number; state: string; message?: string; claimAt?: number };

// Compare server timestamps with one another. A bulk claim may have completed
// after a row check, even while its five-minute display window is still open.
export function latestRewardQuery(a: History, query?: Query) {
  if (!query || Date.now() - query.at >= 300000 || query.claimAt !== a.last_claim_at) return;
  return query;
}

function failureSummary(provider: string, message: string) {
  if (provider === 'trae' && /业务码 9095）/.test(message)) return tr('疑似重复签到') + ' · 9095';
  if (provider === 'teleagent') {
    if (message.startsWith('TeleAgent 查询签到状态失败')) return tr('签到查询失败');
    if (message.startsWith('TeleAgent 提交领取失败')) return tr('提交领取失败');
    if (message.startsWith('TeleAgent 已提交领取')) return tr('领取后复查失败');
    if (message.includes('connection_error')) return tr('网络连接异常');
  }
  return tr('查看失败原因');
}

export function appendRewardHistory(cell: HTMLElement, a: History, query?: Query, expanded = false) {
  if (a.daily_claim_supported === false) return;
  if (query) {
    cell.title = [query.message, tr('查询于') + ' ' + fmtTime(query.at / 1000)].filter(Boolean).join(' · ');
    return;
  }
  const time = a.last_claim_at ? fmtTime(a.last_claim_at) : '';
  const message = a.last_claim_err || a.last_claim_msg || '';
  cell.title = [time, message].filter(Boolean).join(' · ');
  if (time) cell.append(mk('span', 'sub reward-time', time.slice(5, 16)));
  if (a.last_claim_state !== 'failed' || a.claimed_today || !message) return;

  const details = mk('details', 'reward-error');
  details.open = expanded;
  details.append(mk('summary', '', failureSummary(a.provider, message)), mk('div', '', message));
  cell.append(details);
}
