// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { cancelPageQueries, configureClient, disposeClient } from '../../api/client';
import ChannelSetup from './ChannelSetup.vue';

const info = {
  revision: 5, channels: [], names: ['taken'],
  groups: [{ id: 'group', name: 'Research', revision: 2, allowlist_enabled: true }],
};
const request = vi.fn();
beforeEach(() => {
  configureClient(vi.fn());
  vi.stubGlobal('fetch', request);
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
});
afterEach(() => {
  disposeClient();
  request.mockReset();
  vi.unstubAllGlobals();
});
async function open() {
  const editor = mount(ChannelSetup, { props: { directory: info } });
  await editor.get('input[maxlength="80"]').setValue('Team');
  await editor.get('input[type=password]').setValue('fixture');
  await editor.get('input[type=url]').setValue('https://example.invalid/v1');
  await editor.get('.choice input[type=checkbox]').setValue(true);
  return editor;
}
it('accepts manual IDs without discovery and does not cancel a committed write on navigation', async () => {
  const form = await open();
  await form.get('.model-tools input').setValue('org/alpha,beta');
  await form.get('.model-tools input').trigger('keydown.enter');
  expect(request).not.toHaveBeenCalled();
  expect(form.get('button[type=submit]').attributes('disabled')).toBeDefined();
  await form.get('.group input').setValue(true);
  await form.get('.mapping input').setValue('Taken');
  expect(form.get('button[type=submit]').attributes('disabled')).toBeDefined();
  await form.get('.mapping input').setValue('team-chat');
  request.mockResolvedValueOnce(Response.json({ account_id: 'id' }));
  await form.get('form').trigger('submit');
  cancelPageQueries();
  await flushPromises();
  expect(request).toHaveBeenCalledTimes(1);
  const [url, options] = request.mock.calls[0]!;
  expect(url).toBe('/admin/api/channels');
  expect(options.signal).toBeUndefined();
  expect(JSON.parse(options.body)).toMatchObject({
    mappings: [{model: 'org/alpha', public: 'team-chat'}, {model:'beta', public:'beta'}],
    revision: 5, groups: [{ id:'group', revision:2 }],
  });
  expect(form.emitted('saved')).toEqual([['id']]);
  form.unmount();
});
it('discards a previous destination and requires confirmation again, aborting only the directory read', async () => {
  const form = await open();
  request.mockResolvedValueOnce(Response.json({ models: ['org/a'] }));
  await form.get('.model-tools button').trigger('click');
  await flushPromises();
  expect(form.find('.mapping input').exists()).toBe(true);
  await form.get('input[type=url]').setValue('https://second.invalid/v1');
  expect(form.find('.mapping input').exists()).toBe(false);
  expect(form.get('.model-tools button').attributes('disabled')).toBeDefined();
  await form.get('.choice input[type=checkbox]').setValue(true);
  request.mockImplementationOnce((_url, options) => new Promise((_resolve, reject) => {
    options.signal.addEventListener('abort', () => reject(new DOMException('Abort','AbortError')));
  }));
  await form.get('.model-tools button').trigger('click');
  form.unmount();
  expect(request.mock.calls[1]![1].signal.aborted).toBe(true);
  await flushPromises();
});
it('keeps the draft after a stale group and requires a new selection', async () => {
  const form = await open();
  await form.get('.model-tools input').setValue('alpha');
  await form.get('.model-tools input').trigger('keydown.enter');
  await form.get('.group input').setValue(true);
  request.mockResolvedValueOnce(Response.json({error:{message:'changed'}},{status:409}));
  await form.get('form').trigger('submit');
  await flushPromises();
  expect(form.emitted('saved')).toBeUndefined();
  await form.setProps({directory:{...info,revision:6}});
  expect(form.get('.mapping input').element).toHaveProperty('value','alpha');
  expect(form.get('.group input').element).toHaveProperty('checked',false);
  expect(form.get('button[type=submit]').attributes('disabled')).toBeDefined();
  form.unmount();
});
it('masks pasted keys, previews only the first and rejects duplicate batch members', async () => {
  const form = await open();
  const paste = new Event('paste', { cancelable: true });
  Object.defineProperty(paste, 'clipboardData', { value: { getData: () => 'key-one\nkey-two\nkey-two\n' } });
  form.get('input[type=password]').element.dispatchEvent(paste);
  await flushPromises();
  expect(paste.defaultPrevented).toBe(true);
  expect(form.findAll('input[type=password]')).toHaveLength(3);
  expect(form.text()).not.toContain('key-two');
  request.mockResolvedValueOnce(Response.json({models:['alpha']}));
  await form.get('.model-tools button').trigger('click');
  await flushPromises();
  expect(request.mock.calls[0]![1].body).not.toContain('key-two');
  await form.get('.group input').setValue(true);
  expect(form.get('button[type=submit]').attributes('disabled')).toBeDefined();
  await form.get('.extra button').trigger('click');
  request.mockResolvedValueOnce(Response.json({account_id:'a',account_ids:['a','b']}));
  await form.get('form').trigger('submit');
  await flushPromises();
  expect(JSON.parse(request.mock.calls[1]![1].body)).toMatchObject({api_key:'key-one',additional_keys:['key-two']});
  form.unmount();
});

it('keeps manually entered mappings while filling in the connection and clears them on host change after confirmation', async () => {
  const form = mount(ChannelSetup, { props: { directory: info } });
  await form.get('.model-tools input').setValue('org/alpha');
  await form.get('.model-tools input').trigger('keydown.enter');
  await form.get('input[type=password]').setValue('fixture');
  await form.get('input[type=url]').setValue('https://example.invalid/v1');
  await form.get('.choice input[type=checkbox]').setValue(true);
  expect(form.get('.mapping input').element).toHaveProperty('value', 'org-alpha');
  await form.get('input[type=url]').setValue('https://second.invalid/v1');
  expect(form.find('.mapping').exists()).toBe(false);
  expect(form.get('.choice input[type=checkbox]').element).toHaveProperty('checked', false);
  form.unmount();
});
