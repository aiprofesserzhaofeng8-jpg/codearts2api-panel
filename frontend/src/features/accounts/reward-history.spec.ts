import { describe, expect, it } from 'vitest';
import { t as tr } from '../../i18n';
import { appendRewardHistory, latestRewardQuery } from './reward-history';

const failed = { provider: 'trae', last_claim_state: 'failed', last_claim_at: 1797252000, last_claim_err: 'Trae 上游请求失败（HTTP 200，业务码 9095）' };

describe('account reward history', () => {
  it.each([
    ['trae', failed.last_claim_err, tr('疑似重复签到') + ' · 9095'],
    ['trae', '业务码 19095）', tr('查看失败原因')],
    ['teleagent', 'TeleAgent 网络请求失败（connection_error）', tr('网络连接异常')],
    ['teleagent', 'TeleAgent 查询签到状态失败（dns_error）', tr('签到查询失败')],
    ['teleagent', 'TeleAgent 提交领取失败（eof）', tr('提交领取失败')],
    ['teleagent', 'TeleAgent 已提交领取，复查失败（tls_error）', tr('领取后复查失败')],
    ['other', '<img src=x>', tr('查看失败原因')],
  ])('summarizes %s %s and retains plain text', (provider, message, label) => {
    const cell = document.createElement('td');
    appendRewardHistory(cell, { ...failed, provider, last_claim_err: message });
    expect(cell.querySelector('summary')?.textContent).toBe(label);
    expect(cell.querySelector('details div')?.textContent).toBe(message);
    expect(cell.querySelector('img')).toBeNull();
    expect(cell.title).toContain(message);
    expect(cell.querySelector('.reward-time')?.textContent).toMatch(/^\d\d-\d\d \d\d:\d\d$/);
  });

  it('clears stale reasons during a fresh status check, then prefers a later claim', () => {
    const query = { state: 'claimable', message: 'new', at: Date.now(), claimAt: failed.last_claim_at };
    const cell = document.createElement('td');
    appendRewardHistory(cell, failed, latestRewardQuery(failed, query));
    expect(cell.title).toContain('new');
    expect(cell.title).not.toContain('9095');
    expect(cell.querySelector('details')).toBeNull();
    expect(latestRewardQuery(failed, { ...query, at: query.at - 300000 })).toBeUndefined();
    expect(latestRewardQuery({ ...failed, last_claim_at: failed.last_claim_at + 1 }, query)).toBeUndefined();
  });

  it('keeps unsupported rows and accounts without history free of timestamps', () => {
    for (const account of [{ ...failed, daily_claim_supported: false }, { provider: 'teleagent' }]) {
      const cell = document.createElement('td');
      appendRewardHistory(cell, account);
      expect(cell.childElementCount).toBe(0);
    }
  });
});
