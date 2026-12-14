// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vitest';
import App from './ConsoleApplication.vue';
import { expireSession } from './authentication';
import * as dom from '../shared/dom';
import * as credits from '../features/accounts/credits';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.textContent = '';
});

it('renders restored balances while recovering a receipt without a second query for the claimed account', async () => {
  expireSession();
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); };
  HTMLElement.prototype.hidePopover = () => {};
  history.replaceState(null, '', '#accounts');
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const accounts = ['target','other'].map(id => ({id, name:id, provider:'codearts', enabled:true, daily_claim_supported:id === 'target'}));
  const reads: string[] = [];
  let resume!: () => void;
  const receipt = new Promise<void>(resolve => { resume = resolve; });
  vi.stubGlobal('fetch', async (path:string) => {
    const url = new URL(path, location.href);
    if (path === '/auth/session') return Response.json({authenticated:true, user:{id:'admin', username:'admin', role:'admin'}});
    if (path === '/admin/api/state') return Response.json({accounts, keys:[], models:[], settings:{pool:{}}, stats:{}});
    if (path === '/admin/api/claim/job') {
      await receipt;
      return Response.json({job_id:'restored',status:'completed',done:1,total:1,succeeded:1,
        results:[{id:'target',name:'target',ok:true,message:'claimed'}]});
    }
    if (url.pathname === '/admin/api/credits') {
      const q = url.searchParams;
      const snapshot = q.has('snapshot');
      reads.push(snapshot ? 'snapshot' : q.get('id') + (q.has('fresh') ? ':fresh' : ''));
      return Response.json({accounts:q.getAll('id').map(id => ({
        id, ok:true, stale:snapshot, observed_at:new Date().toISOString(),
        credit:{available:true,remaining:snapshot ? 42 : q.has('fresh') ? 85 : 65},
      }))});
    }
    return Response.json({});
  });
  const app = mount(App, {attachTo:document.body});
  const balance = (id:string) => app.get(`[data-account-id="${id}"] .quota-balance-number`).text();
  try {
    await flushPromises();
    expect(reads).toEqual(['snapshot','other']);
    expect(balance('target')).toBe('42');
    expect(balance('other')).toBe('65');
    resume();
    await flushPromises();
    await flushPromises();
    expect(balance('target')).toBe('85');
    expect(reads).toEqual(['snapshot','other','target:fresh']);
  } finally {
    resume();
    app.unmount();
  }
});

it.each([true, false])('resumes a batch and reports it once (completed while away: %s)', async away => {
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']});
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); };
  HTMLElement.prototype.hidePopover = () => {};
  history.replaceState(null, '', '#accounts');
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const toast = vi.spyOn(dom, 'toast');
  const finish = vi.fn();
  const original = credits.creditClaim;
  vi.spyOn(credits, 'creditClaim').mockImplementation(() => {
    const claim = original();
    return {...claim, finish(ids: string[]) { finish(ids); return claim.finish(ids); }};
  });
  const accounts = ['a', 'b'].map(id => ({id, name:id, provider:'codearts', enabled:true, daily_claim_supported:true}));
  const writes: string[] = [];
  const reads: AbortSignal[] = [];
  let done = -1;
  let hold = false;
  let resume!: () => void;
  const result = () => done < 0 ? {job:null} : {
    job_id:'job-'+away, status:done === 2 ? 'completed' : 'running', done, total:2, succeeded:done,
    results:accounts.slice(0,done).map(({id}) => ({id, name:id, ok:true, message:'claimed'}))
  };
  vi.stubGlobal('fetch', async (path:string, options:RequestInit) => {
    let body: unknown = {};
    if (path === '/auth/session') body = {authenticated:true, user:{id:'admin', username:'admin', role:'admin'}};
    if (path === '/admin/api/state') body = {accounts, keys:[], models:[], settings:{pool:{}}, stats:{}};
    if (path.startsWith('/admin/api/credits?')) body = {accounts:accounts.map(({id}) => ({
      id, ok:true, observed_at:new Date().toISOString(), credit:{available:true, remaining:5}
    }))};
    if (options.method !== 'GET') writes.push(path);
    if (path === '/admin/api/claim') {
      done = 0;
      return Response.json(result(), {status:202});
    }
    if (path === '/admin/api/claim/job') {
      reads.push(options.signal!);
      if (hold) await new Promise<void>(resolve => { resume = resolve; });
      body = result();
    }
    return Response.json(body);
  });
  function open() {
    expireSession();
    return mount(App, {attachTo:document.body});
  }
  let app = open();
  try {
    await flushPromises();
    await app.get('#claimAll').trigger('click');
    await flushPromises();
    expect(app.get('#claimProgress').text()).toBe('领取中 0/2');
    done = 1;
    await vi.advanceTimersByTimeAsync(1000);
    expect(app.get('#claimProgress').text()).toBe('领取中 1/2');
    hold = true;
    await vi.advanceTimersByTimeAsync(1000);
    const pending = reads.at(-1)!;
    expect(pending.aborted).toBe(false);
    app.unmount();
    expect(pending.aborted).toBe(true);
    const count = reads.length;
    hold = false;
    if (away) done = 2;
    resume();
    await vi.advanceTimersByTimeAsync(4000);
    expect(reads).toHaveLength(count);
    expect(finish).not.toHaveBeenCalled();
    app = open();
    await flushPromises();
    if (!away) {
      expect(app.get('#claimProgress').text()).toBe('领取中 1/2');
      done = 2;
      await vi.advanceTimersByTimeAsync(1000);
    }
    expect(app.get('#claimProgress').attributes('hidden')).toBeDefined();
    await app.get('#nav-keys').trigger('click');
    await app.get('#nav-accounts').trigger('click');
    await flushPromises();
    expect(toast.mock.calls.filter(([msg]) => msg.startsWith('领取完成：2/2'))).toHaveLength(1);
    expect(finish).toHaveBeenCalledExactlyOnceWith(['a','b']);
    expect(writes).toEqual(['/admin/api/claim']);
  } finally {
    app.unmount();
  }
});

it('reports pending verification once and only refreshes the newly confirmed Raccoon account', async () => {
  expireSession();
  history.replaceState(null, '', '#accounts');
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const toast = vi.spyOn(dom, 'toast');
  const fresh: string[] = [];
  let confirmed = false;
  const target = {id:'rc', provider:'raccoon', name:'rc', enabled:true, daily_claim_supported:true};
  vi.stubGlobal('fetch', async (path:string) => {
    const url = new URL(path, location.href);
    if (path === '/auth/session') return Response.json({authenticated:true, user:{id:'admin', username:'admin', role:'admin'}});
    if (path === '/admin/api/state') return Response.json({accounts:[
      {...target, last_claim_state:confirmed ? 'already_claimed' : 'verification_required', claimed_today:confirmed},
      {...target, id:'other', name:'other', last_claim_state:'reauth_required'},
    ], keys:[], models:[], settings:{pool:{}}, stats:{}});
    if (path === '/admin/api/claim/job') return Response.json({job_id:'pending-rc', status:'completed',
      done:1,total:1,succeeded:0,results:[{...target,ok:false,state:'verification_required',message:'verify'}]});
    if (path === '/admin/api/welfare?id=rc') {
      confirmed = true;
      return Response.json({...target, campaigns:[],daily_status:'already_claimed'});
    }
    if (url.pathname === '/admin/api/credits') {
      if (url.searchParams.has('fresh')) fresh.push(...url.searchParams.getAll('id'));
      return Response.json({accounts:url.searchParams.getAll('id').map(id => ({
        id,ok:true,credit:{available:true,remaining:42},observed_at:new Date().toISOString(),
      }))});
    }
    return Response.json({});
  });
  const app = mount(App, {attachTo:document.body});
  try {
    await flushPromises();
    expect(fresh).toEqual([]);
    expect(app.get('[data-account-id="other"]').text()).toContain('需重新授权');
    const row = app.get('[data-account-id="rc"]');
    expect(row.text()).toContain('待验证');
    await row.findAll('button').find(b => b.text() === '刷新领取状态')!.trigger('click');
    await flushPromises();
    expect(app.get('[data-account-id="rc"]').text()).toContain('已领');
    expect(fresh).toEqual(['rc']);
    expect(toast.mock.calls.filter(([msg]) => msg.includes('0/1 成功，待验证 1 个'))).toHaveLength(1);
  } finally { app.unmount(); }
});

it('binds the rewards button to a loaded account and only checks a pending verification', async () => {
  expireSession();
  history.replaceState(null, '', '#accounts');
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const target = {id:'rc', provider:'raccoon', name:'rc', enabled:true, daily_claim_supported:true};
  const reads: string[] = [], writes: string[] = [];
  vi.stubGlobal('fetch', async (path:string, options:RequestInit) => {
    if (path === '/auth/session') return Response.json({authenticated:true, user:{id:'admin', username:'admin', role:'admin'}});
    if (path === '/admin/api/state') return Response.json({accounts:[target], keys:[], models:[], settings:{pool:{}}, stats:{}});
    if (path.startsWith('/admin/api/welfare')) {
      reads.push(path);
      return Response.json({...target, accounts:[target], daily_status:'verification_required', campaigns:[]});
    }
    if (options?.method === 'POST') writes.push(path);
    return Response.json({});
  });
  const app = mount(App, {attachTo:document.body});
  try {
    await flushPromises();
    const button = app.get('#claimWelfareNow');
    expect(button.attributes('disabled')).toBeDefined();
    await app.get('#loadWelfare').trigger('click');
    await flushPromises();
    expect(button.text()).toBe('刷新领取状态');
    await button.trigger('click');
    await flushPromises();
    expect(reads).toEqual(['/admin/api/welfare', '/admin/api/welfare?id=rc']);
    expect(writes).toEqual([]);
  } finally { app.unmount(); }
});

it('dismisses a mixed claim receipt after eight seconds and keeps unrelated errors visible', async () => {
  vi.useFakeTimers({toFake:['setTimeout','clearTimeout']});
  expireSession();
  history.replaceState(null, '', '#accounts');
  vi.stubGlobal('matchMedia', () => ({ matches:false, addEventListener() {}, removeEventListener() {} }));
  vi.stubGlobal('fetch', async (path:string) => {
    if (path === '/auth/session') return Response.json({authenticated:true,user:{id:'admin',username:'admin',role:'admin'}});
    if (path === '/admin/api/state') return Response.json({accounts:[],keys:[],models:[],settings:{pool:{}},stats:{}});
    if (path === '/admin/api/claim/job') return Response.json({job_id:'mixed',status:'completed',done:2,total:2,succeeded:1,
      results:[{id:'a',name:'A',ok:true,message:'ok'},{id:'b',name:'B',ok:false,message:'failed'}]});
    return Response.json({});
  });
  const app = mount(App,{attachTo:document.body});
  try {
    await flushPromises();
    const notice = app.get('#toast');
    expect(notice.text()).toContain('领取完成：1/2');
    expect(notice.classes()).toContain('err');
    await vi.advanceTimersByTimeAsync(7999);
    expect(notice.classes()).toContain('show');
    await vi.advanceTimersByTimeAsync(1);
    expect(notice.classes()).not.toContain('show');
    dom.toast('save failed','err');
    await vi.advanceTimersByTimeAsync(10000);
    expect(notice.classes()).toContain('show');
  } finally { app.unmount(); }
});
