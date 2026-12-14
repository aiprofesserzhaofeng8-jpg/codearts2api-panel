// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';
import AccountModelDialog from './AccountModelDialog.vue';
import { configureClient } from '../../api/client';
import { disposeToast } from '../../shared/dom';

it('shows one count, persists removal and closes only on successful sync', async () => {
  configureClient(vi.fn());
  document.body.innerHTML = '<div id="toast"></div>';
  const app = mount(AccountModelDialog, {attachTo:document.body});
  const dialog = app.element as HTMLDialogElement;
  dialog.showModal = () => { dialog.open = true; };
  dialog.close = () => { dialog.open = false; };
  const models = [{id:'one',name:'One'},{id:'two',name:'Two'}];
  const reply = (removed = false) => Response.json({snapshot:{
    list:{models:removed ? models.slice(1) : models, observed_at:'2026-12-14T12:00:00Z', kind:'configured'},
    excluded:removed ? ['one'] : [], first:false, delta:{retained:['two']},
  }});
  const fetch = vi.fn().mockResolvedValueOnce(reply()).mockResolvedValueOnce(reply(true))
    .mockResolvedValueOnce(Response.json({error:{message:'failed'}},{status:502})).mockResolvedValueOnce(reply(true));
  vi.stubGlobal('fetch', fetch);
  vi.stubGlobal('confirm', vi.fn().mockReturnValueOnce(false).mockReturnValue(true));
  try {
    window.dispatchEvent(new CustomEvent('account-model-list', {detail:{id:'a', name:'Alpha', enabled:true}}));
    await flushPromises();
    expect(app.get('h2').text()).toBe('Alpha');
    expect(app.find('details').exists()).toBe(false);
    expect(app.get('[role=status]').text()).toBe('2 个模型');
    await app.get('.danger').trigger('click');
    expect(fetch).toHaveBeenCalledTimes(1);
    await app.get('.danger').trigger('click');
    await flushPromises();
    expect(fetch.mock.calls[1]![0]).toBe('/admin/api/accounts/models?id=a&action=remove');
    expect(JSON.parse(fetch.mock.calls[1]![1].body)).toEqual({model_id:'one',observed_at:'2026-12-14T12:00:00Z'});
    expect(app.get('[role=status]').text()).toBe('1 个模型');
    expect(app.get('li').text()).toContain('Two');
    await app.get('.primary').trigger('click');
    await flushPromises();
    expect(dialog.open).toBe(true);
    expect(app.get('[role=alert]').text()).toBe('failed');
    await app.get('.primary').trigger('click');
    await flushPromises();
    expect(dialog.open).toBe(false);
  } finally {
    disposeToast();
    app.unmount();
    vi.unstubAllGlobals();
    document.body.textContent = '';
  }
});
