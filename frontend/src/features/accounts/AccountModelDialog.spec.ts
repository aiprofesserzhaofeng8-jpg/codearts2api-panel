// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';
import AccountModelDialog from './AccountModelDialog.vue';
import { configureClient } from '../../api/client';
import { disposeToast } from '../../shared/dom';

it('previews without saving, discards on close, retries a failed save without another sync', async () => {
  configureClient(vi.fn());
  document.body.innerHTML = '<div id="toast"></div>';
  const app = mount(AccountModelDialog, {attachTo:document.body});
  const dialog = app.element as HTMLDialogElement;
  dialog.showModal = () => { dialog.open = true; };
  dialog.close = () => { dialog.open = false; };
  const models = [{id:'one',name:'One'},{id:'two',name:'Two'}];
  const reply = (preview = false) => Response.json({
    preview_id: preview ? 'draft' : undefined,
    snapshot:{list:{models:preview ? models : models.slice(0,1), observed_at:'2026-12-14T12:00:00Z', kind:'configured'},
      first:false, delta:{retained:['one']}},
  });
  const fetch = vi.fn().mockResolvedValueOnce(reply()).mockResolvedValueOnce(reply(true))
    .mockResolvedValueOnce(reply()).mockResolvedValueOnce(reply(true))
    .mockResolvedValueOnce(Response.json({error:{message:'failed'}},{status:502})).mockResolvedValueOnce(reply(true));
  vi.stubGlobal('fetch', fetch);
  const open = async () => {
    window.dispatchEvent(new CustomEvent('account-model-list', {detail:{id:'a', name:'Alpha', enabled:true}}));
    await flushPromises();
  };
  try {
    await open();
    expect(app.get('h2').text()).toBe('Alpha');
    expect(app.find('details').exists()).toBe(false);
    expect(app.get('.primary').attributes('disabled')).toBeDefined();
    expect(app.get('.sync').text()).toBe('同步');
    expect(app.get('.primary').text()).toBe('保存');
    await app.get('.sync').trigger('click');
    await flushPromises();
    expect(fetch.mock.calls[1]![0]).toBe('/admin/api/accounts/models?id=a&action=preview');
    expect(dialog.open).toBe(true);
    expect(app.get('[role=status]').text()).toBe('2 个模型');
    await app.get('.danger').trigger('click');
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(app.get('li').text()).toContain('Two');
    await app.get('.restore').trigger('click');
    expect(app.get('[role=status]').text()).toBe('2 个模型');
    await app.get('.close-button').trigger('click');
    await open();
    expect(app.get('[role=status]').text()).toBe('1 个模型');
    expect(app.get('.primary').attributes('disabled')).toBeDefined();
    await app.get('.sync').trigger('click');
    await flushPromises();
    await app.get('.danger').trigger('click');
    await app.get('.primary').trigger('click');
    await flushPromises();
    expect(dialog.open).toBe(true);
    expect(app.get('[role=alert]').text()).toBe('failed');
    expect(app.get('li').text()).toContain('Two');
    await app.get('.primary').trigger('click');
    await flushPromises();
    expect(dialog.open).toBe(false);
    expect(fetch).toHaveBeenCalledTimes(6);
    for (const [path,options] of fetch.mock.calls.slice(4)) {
      expect(path).toBe('/admin/api/accounts/models?id=a&action=save');
      expect(JSON.parse(options.body)).toEqual({preview_id:'draft',remove_ids:['one']});
    }
  } finally {
    disposeToast();
    app.unmount();
    vi.unstubAllGlobals();
    document.body.textContent = '';
  }
});
