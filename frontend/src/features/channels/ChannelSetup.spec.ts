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
