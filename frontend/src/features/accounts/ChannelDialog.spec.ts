// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vitest';
import { cancelPageQueries, configureClient, disposeClient } from '../../api/client';
import { disposeToast } from '../../shared/dom';
import ChannelDialog from './ChannelDialog.vue';

async function setup(detail?: {id:string; name:string; base:string}) {
  configureClient(vi.fn());
  document.body.innerHTML = '<div id="toast"></div>';
  const app = mount(ChannelDialog, { attachTo: document.body });
  const dialog = app.element as HTMLDialogElement;
  dialog.showModal = () => { dialog.open = true; };
  dialog.close = () => { dialog.open = false; };
  const fetch = vi.fn();
  vi.stubGlobal('fetch', fetch);
  window.dispatchEvent(new CustomEvent('account-channel', {detail}));
  await flushPromises();
  return { app, dialog, fetch, base: app.get('input[type=url]'), key: app.get('input[type=password]'),
    confirm: app.get('input[type=checkbox]'), submit: () => app.get('form').trigger('submit') };
}

afterEach(() => {
  vi.unstubAllGlobals();
  disposeClient();
  disposeToast();
  document.body.replaceChildren();
});

it('requires confirmation of the exact destination and reuses the checked preview after a failed check', async () => {
  const {app, dialog, fetch, base, key, confirm, submit} = await setup();
  const preview = vi.fn();
  window.addEventListener('account-model-list', preview);
  try {
    await app.get('input:not([type])').setValue('Research');
    await key.setValue('dummy-key');
    for (const url of ['http://example.com','https://example.com:8080','https://user@example.com',
      'https://example.com/v1?x','https://example.com/v1/models','https://example.com/v1/chat/completions']) {
      await base.setValue(url);
      expect(confirm.attributes('disabled')).toBeDefined();
    }
    await base.setValue('https://example.com/v1');
    await confirm.setValue(true);
    await base.setValue('https://API.EXAMPLE.COM:443/v1/');
    expect((confirm.element as HTMLInputElement).checked).toBe(false);
    expect(app.findAll('code').map(c => c.text())).toEqual(['https://api.example.com/v1/models','https://api.example.com/v1/chat/completions']);
    await submit();
    expect(fetch).not.toHaveBeenCalled();
    const checked = { account_id:'c_a', preview_id:'draft', snapshot:{list:{models:[{id:'org/foo'}]}} };
    fetch.mockResolvedValueOnce(Response.json({error:{message:'denied'}},{status:502})).mockResolvedValueOnce(Response.json(checked));
    await confirm.setValue(true);
    await submit();
    await flushPromises();
    expect(dialog.open).toBe(true);
    expect(app.get('[role=alert]').text()).toBe('denied');
    expect(preview).not.toHaveBeenCalled();
    await submit();
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(JSON.parse(fetch.mock.calls[1]![1].body)).toEqual({base_url:'https://api.example.com/v1',name:'Research',direct:true,api_key:'dummy-key'});
    expect(dialog.open).toBe(false);
    expect((key.element as HTMLInputElement).value).toBe('');
    expect(preview).toHaveBeenCalledTimes(1);
    expect(preview.mock.calls[0]![0].detail.preview).toEqual(checked);
  } finally {
    window.removeEventListener('account-model-list', preview);
    app.unmount();
  }
});

it('keeps key rotation bound to the original account and lets an in-flight write finish on navigation', async () => {
  const {app, dialog, fetch, base, key, confirm, submit} = await setup({id:'c_a',name:'Research',base:'https://example.com/v1'});
  try {
    expect(base.attributes('disabled')).toBeDefined();
    expect((key.element as HTMLInputElement).value).toBe('');
    await key.setValue('new-key');
    await confirm.setValue(true);
    let resolve!: (r: Response) => void;
    fetch.mockReturnValueOnce(new Promise<Response>(done => { resolve = done; }));
    await submit();
    cancelPageQueries();
    await submit();
    expect(fetch).toHaveBeenCalledTimes(1);
    const [path, options] = fetch.mock.calls[0]!;
    expect(path).toBe('/admin/api/accounts/channel');
    expect(options.signal).toBeUndefined();
    expect(JSON.parse(options.body)).toEqual({id:'c_a',direct:true,api_key:'new-key'});
    resolve(Response.json({account_id:'c_a'}));
    await flushPromises();
    expect(dialog.open).toBe(false);
    expect((key.element as HTMLInputElement).value).toBe('');
  } finally { app.unmount(); }
});
