// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vitest';
import App from './ConsoleApplication.vue';
import { expireSession } from './authentication';

afterEach(() => { vi.unstubAllGlobals(); document.body.textContent = ''; });

it.each([false, true])('counts credit requests on the mounted account page (warm cache: %s)', async warm => {
  expireSession();
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); };
  HTMLElement.prototype.hidePopover = () => {};
  location.hash = 'accounts';
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const accounts = ['a','b'].map(id => ({ id, name: id, provider: 'codearts', enabled: true }));
  const cached = new Set(warm ? accounts.map(a => a.id) : []);
  const forced: string[][] = [];
  let requests = 0, upstream = 0;
  vi.stubGlobal('fetch', async (path: string) => {
    const url = new URL(path, location.href);
    let body: unknown = {};
    if (path === '/auth/session') body = { authenticated: true, user: { id:'admin', username:'admin', role:'admin' } };
    if (path === '/admin/api/state') body = { accounts, keys:[], models:[], settings:{pool:{}}, stats:{} };
    if (url.pathname === '/admin/api/claim') {
      cached.clear();
      body = { results: accounts.map(({id}) => ({id, ok:true, message:'claimed'})) };
    }
    if (url.pathname === '/admin/api/credits') {
      requests++;
      if (url.searchParams.get('fresh') === '1') forced.push(url.searchParams.getAll('id'));
      body = { accounts: url.searchParams.getAll('id').map(id => {
        if (url.searchParams.has('snapshot') && !cached.has(id)) return {id, ok:false, missing:true, stale:false};
        if (!url.searchParams.has('snapshot') && (!cached.has(id) || url.searchParams.has('fresh'))) upstream++;
        cached.add(id);
        return {id, ok:true, credit:{available:true, remaining:123}, observed_at:new Date().toISOString(), stale:false};
      }) };
    }
    return new Response(JSON.stringify(body));
  });
  const wrapper = mount(App,{attachTo:document.body});
  try {
    await flushPromises();
    expect(wrapper.get('#accounts').text()).toContain('123');
    const counts = [[requests, upstream]];
    for (const button of ['#refreshCredits','#claimAll']) {
      requests = upstream = 0;
      await wrapper.get(button).trigger('click');
      await flushPromises();
      counts.push([requests, upstream]);
    }
    expect(counts).toEqual([warm ? [1,0] : [3,2], [2,2], [2,2]]);
    expect(forced).toEqual([['a'], ['b'], ['a'], ['b']]);
  } finally { wrapper.unmount(); }
});

it('aborts account reads on navigation, preserves the submitted claim, and refreshes the balance on return', async () => {
  expireSession();
  location.hash = 'accounts';
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); };
  HTMLElement.prototype.hidePopover = () => {};
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const id = 'target';
  let completeClaim!: () => void, completeOldRead!: () => void;
  let readSignal: AbortSignal | undefined, writeSignal: AbortSignal | undefined;
  let ordinary = 0;
  vi.stubGlobal('fetch', async (path: string, options: RequestInit) => {
    const url = new URL(path, location.href);
    let body: unknown = {};
    if (path === '/auth/session') body = {authenticated:true, user:{id:'admin',username:'admin',role:'admin'}};
    if (path === '/admin/api/state') body = {accounts:[{id,name:id,enabled:true}],keys:[],models:[],settings:{pool:{}},stats:{}};
    if (path === '/admin/api/claim') {
      writeSignal = options.signal ?? undefined;
      await new Promise<void>(done => { completeClaim = done; });
      body = {results:[{id,ok:true}]};
    }
    if (url.pathname === '/admin/api/credits') {
      if (url.searchParams.has('snapshot')) {
        body = {accounts:[{id,ok:true,stale:true,observed_at:new Date(Date.now()-120000).toISOString(),credit:{available:true,remaining:45}}]};
      } else {
        expect(url.searchParams.has('fresh')).toBe(false);
        ordinary++;
        if (ordinary === 1) {
          readSignal = options.signal!;
          await new Promise<void>(done => { completeOldRead = done; });
        }
        body = {accounts:[{id,ok:true,credit:{available:true,remaining:ordinary === 1 ? 999 : 72}}]};
      }
    }
    return new Response(JSON.stringify(body));
  });
  const wrapper = mount(App,{attachTo:document.body});
  try {
    await flushPromises();
    const balance = wrapper.get('#accounts [data-column="quota"]');
    expect(balance.text()).toContain('45');
    await wrapper.get('#claimAll').trigger('click');
    await wrapper.get('#nav-keys').trigger('click');
    expect(readSignal?.aborted).toBe(true);
    expect(writeSignal?.aborted).toBeFalsy();
    completeOldRead(); completeClaim(); await flushPromises();
    expect(ordinary).toBe(1);
    expect(wrapper.get('#accounts').text()).not.toContain('999');
    await wrapper.get('#nav-accounts').trigger('click'); await flushPromises();
    expect(ordinary).toBe(2);
    expect(wrapper.get('#accounts').text()).toContain('72');
  } finally { wrapper.unmount(); }
});
