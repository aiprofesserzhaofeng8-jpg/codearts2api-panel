// @vitest-environment jsdom
import { flushPromises } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { configureClient } from '../../api/client';
import { beginLifetime, endLifetime } from '../../shared/lifecycle';
import { registerRefresh } from '../../shared/refresh';
import { t as tr } from '../../i18n';
import { cancelCreditReads, creditCell, creditClaim, ensureCredits, invalidateCredit,
  mountCredits, pendingCredits, refreshAccountCredit } from './credits';

const fixture = vi.hoisted(() => ({
  balance: undefined as undefined | ((id: string, balance: unknown) => void),
  ids: [] as string[], render: vi.fn(), toast: vi.fn(),
}));
vi.mock('../jobs/growth', () => ({ createGrowth: (ui: {onBalance: typeof fixture.balance}) => {
  fixture.balance = ui.onBalance;
  return { dispose() {} };
} }));
vi.mock('./controller', () => ({
  currentAccountPage: () => fixture.ids.map(id => ({id})), renderAccountCredit: fixture.render,
}));
vi.mock('../../shared/dom', async original => ({
  ...await original<object>(), toast: fixture.toast,
}));

type Read = { ids: string[], fresh: boolean, snapshot: boolean, signal: AbortSignal,
  reply: (rows: unknown[]) => void, fail: () => void };
let reads: Read[];
const row = (id: string, remaining: number) => ({ id, ok: true, credit: {available:true, remaining} });
const missing = (id: string) => ({ id, ok:false, missing:true, stale:false });
const cell = (id: string) => creditCell({id}).textContent;
const ordinary = () => reads.filter(r => !r.snapshot && !r.fresh);

beforeEach(() => {
  reads = [];
  fixture.ids = ['a','b'];
  fixture.render.mockReset(); fixture.toast.mockReset();
  document.body.innerHTML = '<button id="refreshCredits"></button>';
  configureClient(() => {});
  beginLifetime(); mountCredits();
  vi.stubGlobal('fetch', (url: string, {signal}: RequestInit) => {
    const q = new URL(url, location.href).searchParams;
    // Deliberately allow late replies after abort: the client must discard them.
    return new Promise<Response>((resolve, reject) => reads.push({
      ids:q.getAll('id'), snapshot:q.has('snapshot'), fresh:q.has('fresh'), signal:signal!,
      reply: accounts => resolve(new Response(JSON.stringify({accounts}))),
      fail: () => reject(new TypeError('disconnected')),
    }));
  });
});
afterEach(() => { endLifetime(); registerRefresh(); vi.unstubAllGlobals(); });

it('shares one snapshot, limits account reads to four and renders each completed balance immediately', async () => {
  fixture.ids.push('c','d','e','f');
  const runs = [ensureCredits(), ensureCredits(), ensureCredits()];
  expect(reads).toHaveLength(1);
  expect(reads[0]?.ids).toEqual(fixture.ids);
  const observed = new Date(Date.now()-120000).toISOString();
  reads[0]!.reply(fixture.ids.map(id => id === 'a' ? {...row(id,47), stale:true, observed_at:observed,
    credit:{available:true, kind:'credits', updated_at:Date.now()/1000, windows:[{id:'w',name:'w',remaining:47,unit:'credits'}]}} : missing(id)));
  await flushPromises();
  expect(ordinary()).toHaveLength(4);
  expect(cell('a')).toContain('47');
  expect(cell('a')).toContain(tr('缓存于 {minutes} 分钟前').replace('{minutes}', '2'));
  expect(cell('a')).not.toContain(tr('更新于 '));
  expect(cell('b')).toBe(tr('查询中…'));
  ordinary()[1]!.reply([row('b',88)]);
  await pendingCredits(['b']);
  expect(cell('b')).toContain('88');
  expect(cell('a')).toContain('47');
  await flushPromises();
  expect(ordinary()).toHaveLength(5);
  ordinary()[0]!.reply([row('a',49)]);
  await flushPromises();
  expect(ordinary().map(r => r.ids)).toEqual(fixture.ids.map(id => [id]));
  for (const r of ordinary().slice(2)) r.reply([row(r.ids[0]!,1)]);
  await Promise.all(runs);
  await ensureCredits();
  expect(reads).toHaveLength(7);
});

it('discards pre-claim balances and waits for just the claimed account', async () => {
  const run = ensureCredits();
  reads[0]!.reply(fixture.ids.map(id => ({...row(id,50), stale:true, observed_at:new Date().toISOString()})));
  await flushPromises();
  const claim = creditClaim();
  claim.begin(['a']);
  const refresh = vi.fn(async () => {}); registerRefresh(refresh);
  const finish = claim.finish(['a']);
  ordinary()[0]!.reply([row('a',999)]);
  await flushPromises();
  expect(refresh).toHaveBeenCalledWith({skipCredits:true});
  expect(cell('a')).toContain('50');
  expect(reads.filter(r => r.fresh).map(r => r.ids)).toEqual([['a']]);
  reads.at(-1)!.reply([row('a',75)]);
  await finish;
  claim.release();
  expect(cell('a')).toContain('75');
  ordinary()[1]!.reply([row('b',10)]);
  await run;
});

it('keeps off-page claim results until revisited and forgets deleted accounts', async () => {
  const run = ensureCredits();
  reads[0]!.reply(fixture.ids.map(id => ({...row(id,80), stale:false, observed_at:new Date().toISOString()})));
  await run;
  const claim = creditClaim(); claim.begin(fixture.ids);
  fixture.ids = ['b'];
  const finish = claim.finish(['a','b']);
  await flushPromises();
  expect(reads).toHaveLength(2);
  expect(reads[1]!.ids).toEqual(['b']);
  reads[1]!.reply([row('b',81)]); await finish; claim.release();
  fixture.ids = ['a'];
  const revisit = ensureCredits(); await flushPromises();
  expect(ordinary().map(r => r.ids)).toEqual([['a']]);
  expect(cell('a')).toContain('80');
  invalidateCredit('a');
  ordinary()[0]!.reply([row('a',90)]); await revisit;
  expect(cell('a')).toBe('—');
});

it('cancels out-of-scope reads and ignores late success or failure', async () => {
  const run = ensureCredits();
  reads[0]!.reply(fixture.ids.map(missing)); await flushPromises();
  fixture.ids = ['b'];
  const filter = ensureCredits();
  expect(ordinary()[0]!.signal.aborted).toBe(true);
  expect(ordinary()[1]!.signal.aborted).toBe(false);
  cancelCreditReads(); // tab exit
  expect(ordinary()[1]!.signal.aborted).toBe(true);
  ordinary()[0]!.reply([row('a',555)]); ordinary()[1]!.fail();
  await Promise.all([run,filter]);
  expect(cell('a')).toBe('—'); expect(cell('b')).toBe('—');
  const next = ensureCredits();
  const snap = reads.at(-1)!;
  endLifetime();
  expect(snap.signal.aborted).toBe(true);
  snap.reply([row('b',777)]); await next;
  expect(cell('b')).toBe('—');
  expect(fixture.toast).not.toHaveBeenCalled();
});

it('reports a group failure once and isolates partial failures', async () => {
  const run = ensureCredits();
  reads[0]!.reply(fixture.ids.map(missing)); await flushPromises();
  ordinary()[0]!.fail(); ordinary()[1]!.reply([row('b',7)]);
  await run;
  expect(fixture.toast).not.toHaveBeenCalled();
  expect(cell('a')).toContain('disconnected');
  document.querySelector<HTMLButtonElement>('#refreshCredits')!.click(); await flushPromises();
  reads.filter(r => r.fresh).forEach(r => r.fail());
  await pendingCredits(); await flushPromises();
  expect(fixture.toast).toHaveBeenCalledTimes(1);
});

it('writes the manual single-account load time', async () => {
  fixture.ids = ['a'];
  const run = refreshAccountCredit('a'); await flushPromises();
  reads[0]!.reply([row('a',5)]); await run;
  await ensureCredits();
  expect(reads).toHaveLength(1);
});

it('treats the growth balance as a just-loaded observation', async () => {
  fixture.ids = ['a'];
  fixture.balance!('a', {available:true, remaining:42});
  await ensureCredits();
  expect(cell('a')).toContain('42');
  expect(reads).toHaveLength(0);
});

it('coalesces a forced refresh joining an ordinary read, including the failure toast', async () => {
  fixture.ids = ['a'];
  const run = ensureCredits();
  reads[0]!.reply([missing('a')]); await flushPromises();
  document.querySelector<HTMLButtonElement>('#refreshCredits')!.click();
  expect(reads).toHaveLength(2);
  ordinary()[0]!.fail(); await flushPromises();
  expect(reads.map(r => r.fresh)).toEqual([false,false,true]);
  reads[2]!.fail(); await run; await flushPromises();
  expect(fixture.toast).toHaveBeenCalledTimes(1);
});

it('retires only the claimed read before its 15-second late reply', async () => {
  vi.useFakeTimers();
  try {
    const run = ensureCredits();
    reads[0]!.reply(fixture.ids.map(missing));
    await vi.advanceTimersByTimeAsync(0);
    const [old, other] = ordinary();
    setTimeout(() => old!.reply([row('a', 999)]), 15_000);
    const claim = creditClaim(); claim.begin(['a']);
    const finish = claim.finish(['a']);
    await vi.advanceTimersByTimeAsync(0);
    expect(old!.signal.aborted).toBe(true);
    expect(other!.signal.aborted).toBe(false);
    const fresh = reads.find(r => r.fresh);
    expect(fresh?.ids).toEqual(['a']);
    fresh!.reply([row('a', 71)]);
    await finish;
    other!.reply([row('b', 32)]); await run;
    await vi.advanceTimersByTimeAsync(15_000);
    expect(cell('a')).toContain('71');
    expect(cell('a')).not.toContain('999');
    expect(cell('b')).toContain('32');
  } finally { vi.useRealTimers(); }
});

it('keeps the observed balance and time after a failed refresh until the next success', async () => {
  vi.useFakeTimers();
  try {
    fixture.ids = ['a'];
    const observed = new Date(2026, 11, 10, 9, 37);
    vi.setSystemTime(observed);
    fixture.balance!('a', {available:true, remaining:42});
    vi.setSystemTime(observed.getTime() + 61_000);
    const failed = ensureCredits();
    await vi.advanceTimersByTimeAsync(0);
    ordinary()[0]!.fail(); await failed;
    const hint = creditCell({id:'a'}).querySelector('.quota-query-error');
    expect(cell('a')).toContain('42');
    expect(hint?.textContent).toBe(tr('刷新失败，显示的是 {time} 的值').replace('{time}', '09:37'));
    expect(hint?.getAttribute('title')).toBe('disconnected');
    await ensureCredits();
    expect(ordinary()).toHaveLength(1);
    vi.advanceTimersByTime(60_001);
    const next = ensureCredits();
    await vi.advanceTimersByTimeAsync(0);
    ordinary()[1]!.reply([row('a',65)]); await next;
    expect(cell('a')).toContain('65');
    expect(creditCell({id:'a'}).querySelector('.quota-query-error')).toBeNull();
  } finally { vi.useRealTimers(); }
});

it('shows the query error when there has never been a successful balance', async () => {
  fixture.ids = ['a'];
  const run = ensureCredits();
  reads[0]!.reply([missing('a')]); await flushPromises();
  ordinary()[0]!.reply([{id:'a', ok:false, error:'fixture unavailable'}]);
  await run;
  expect(cell('a')).toContain(tr('查询失败'));
  expect(cell('a')).toContain('fixture unavailable');
});
