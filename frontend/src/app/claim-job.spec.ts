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
