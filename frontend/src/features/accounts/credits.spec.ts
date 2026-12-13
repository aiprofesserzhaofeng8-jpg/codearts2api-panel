// @vitest-environment jsdom
import { flushPromises } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { configureClient } from '../../api/client';
import { beginLifetime, endLifetime } from '../../shared/lifecycle';
import { registerRefresh } from '../../shared/refresh';
import { t as tr } from '../../i18n';
import { cancelCreditReads, creditCell, creditClaim, ensureCredits, invalidateCredit,
  mountCredits, pendingCredits, refreshAccountCredit } from './credits';

import { claim } from '../jobs/welfare';
import { serverState } from '../../shared/read-model';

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

it('rechecks a just-restored zero once, without refreshing live balances or replacing it on failure', async () => {
  fixture.ids = ['restored', 'live', 'missing', 'unsupported'];
  const run = ensureCredits();
  const observed = new Date(Date.now() - 5000).toISOString();
  reads[0]!.reply([
    {id:'restored', ok:true, stale:true, observed_at:observed, credit:{
      available:true, kind:'credits', updated_at:Date.now()/1000,
      windows:[{id:'balance', name:'积分余额', remaining:0, unit:'credits'}],
    }},
    {...row('live', 36), stale:false, observed_at:observed},
    missing('missing'),
    {id:'unsupported', ok:true, stale:false, observed_at:observed, credit:{kind:'unsupported'}},
  ]);
  await flushPromises();
  expect(ordinary().map(r => r.ids)).toEqual([['restored'], ['missing']]);
  const restored = creditCell({id:'restored'});
  expect(restored.querySelector('.quota-balance-number')?.textContent).toBe('0');
  expect(restored.querySelector('.quota-updated')?.textContent).toBe(tr('刚刚缓存，正在复核'));
  expect(restored.textContent).not.toContain(tr('更新于 '));
  expect(cell('unsupported')).toBe(tr('暂不支持查询'));
  expect(cell('live')).toContain('36');
  expect(cell('missing')).toBe(tr('查询中…'));
  ordinary()[1]!.reply([row('missing', 25)]);
  await pendingCredits(['missing']);
  expect(cell('missing')).toContain('25');
  ordinary()[0]!.reply([{id:'restored', ok:false, error:'offline'}]);
  await run;
  const failed = creditCell({id:'restored'});
  expect(failed.querySelector('.quota-balance-number')?.textContent).toBe('0');
  expect(failed.querySelector('.quota-query-error')?.getAttribute('title')).toBe('offline');
  expect(failed.querySelector('.quota-updated')).toBeNull();
  expect(failed.textContent).not.toContain(tr('更新于 '));
  await ensureCredits();
  expect(reads).toHaveLength(3);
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

it('refreshes expired non-targets during claim-all within four concurrent reads', async () => {
  fixture.ids = ['a', 'b', 'disabled', 'unsupported', 'c', 'd', 'e'];
  const previous = serverState.data;
  const accounts = fixture.ids.map((id, i) => ({
    id, name: id, enabled: i !== 2, daily_claim_supported: i < 3,
  }));
  serverState.data = {accounts} as NonNullable<typeof previous>;
  const now = Date.now();
  const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
  for (const id of fixture.ids) fixture.balance!(id, {available:true, remaining:7});
  let active = 0, peak = 0, finishWrite!: (response: Response) => void;
  const read = fetch;
  vi.stubGlobal('fetch', async (url: string, options: RequestInit) => {
    if (url === '/admin/api/claim') return new Promise<Response>(done => { finishWrite = done; });
    active++;
    peak = Math.max(active, peak);
    try { return await read(url, options); } finally { active--; }
  });
  try {
    const write = claim(null);
    clock.mockReturnValue(now + 60_001);
    const auto = ensureCredits();
    await flushPromises();
    expect(ordinary().map(r => r.ids[0])).toEqual(fixture.ids.slice(2, 6));
    ordinary()[0]!.reply([row('disabled', 62)]); await flushPromises();
    expect(cell('disabled')).toContain('62');
    expect(ordinary().at(-1)?.ids).toEqual(['e']);

    finishWrite(new Response(JSON.stringify({results: ['a','b'].map(id => ({id, ok:true}))})));
    await flushPromises();
    for (const r of ordinary().slice(1)) r.reply([row(r.ids[0]!, 63)]);
    await auto; await flushPromises();
    const forced = reads.filter(r => r.fresh);
    expect(forced.map(r => r.ids[0])).toEqual(['a','b']);
    for (const r of forced) r.reply([row(r.ids[0]!, 72)]);
    await write;
    expect(peak).toBe(4);
  } finally { clock.mockRestore(); serverState.data = previous; }
});

it.each([
  {target: null, refreshing: ['disabled', 'unsupported', 'unknown']},
  {target: 'disabled', refreshing: ['eligible', 'unsupported', 'unknown']},
  {target: 'unsupported', refreshing: ['eligible', 'disabled', 'unknown']},
])('pauses only the applicable claim targets (explicit id: $target)', async ({target, refreshing}) => {
  const previous = serverState.data;
  const accounts = [
    {id:'eligible', enabled:true, daily_claim_supported:true},
    {id:'disabled', enabled:false, daily_claim_supported:true},
    {id:'unsupported', enabled:true, daily_claim_supported:false},
    {id:'unknown', enabled:true},
  ];
  fixture.ids = accounts.map(a => a.id);
  serverState.data = {accounts} as NonNullable<typeof previous>;
  let complete!: (response: Response) => void;
  const writeResponse = new Promise<Response>(resolve => { complete = resolve; });
  const fetchRead = fetch;
  vi.stubGlobal('fetch', (url: string, options: RequestInit) =>
    url === '/admin/api/claim' ? writeResponse : fetchRead(url, options));
  try {
    const write = claim(target);
    const auto = ensureCredits();
    expect(reads[0]!.ids).toEqual(refreshing);
    reads[0]!.reply(refreshing.map(id => ({
      ...row(id,10), stale:false, observed_at:new Date().toISOString(),
    })));
    await auto;
    complete(new Response(JSON.stringify({results:[]})));
    await write;
  } finally { serverState.data = previous; }
});
