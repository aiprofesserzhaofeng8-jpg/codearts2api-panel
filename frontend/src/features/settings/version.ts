import { reactive } from 'vue';
import { t as tr } from '../../i18n';
import { api, isAbortError } from '../../api/client';
import { cleanup, listen } from '../../shared/lifecycle';
import type { components } from '../../api/generated/admin';

type Maintenance = components['schemas']['MaintenanceState'];
interface VersionStatus {
  current: string;
  latest?: string;
  state: string;
  url: string;
  checked_at?: string;
  message: string;
  root?: string;
  instance: string;
  maintenance?: Maintenance;
}
export const versionView = reactive({
  root: '',
  current: '',
  latest: '',
  state: 'unchecked',
  message: '',
  busy: false,
  checking: false,
  maintenance: { phase: 'disabled' } as Maintenance,
  url: '',
});
export const requestVersionAction = (action: 'update' | 'restart' | 'rollback' | 'check', target = '') =>
  window.dispatchEvent(new CustomEvent('panel-version-action', { detail: { action, target } }));
const base = 'https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases';
export function mountVersion(): void {
  let maintenance: Maintenance = { phase: 'disabled' },
    latest = '',
    instance = '',
    reading = false,
    writing = false;
  let timer: ReturnType<typeof setTimeout>,
    deadline = 0;
  const lifetime = new AbortController();
  cleanup(() => {
    lifetime.abort();
    clearTimeout(timer);
  });
  function render() {
    const phase = maintenance.phase;
    const busy = reading || writing || phase === 'restarting' || phase === 'preparing';
    Object.assign(versionView, { latest, busy, checking: reading, maintenance });
  }
  function schedule() {
    clearTimeout(timer);
    if (!lifetime.signal.aborted && ['preparing', 'restarting'].includes(maintenance.phase)) {
      timer = setTimeout(() => {
        void refreshOperation();
      }, 2000);
    }
  }
  async function refreshOperation() {
    try {
      if (maintenance.phase === 'restarting') {
        const res = await fetch('/health', { cache: 'no-store', signal: lifetime.signal });
        const boot = res.headers.get('X-Panel-Instance');
        if (res.ok && boot && boot !== instance) {
          if (maintenance.target && res.headers.get('X-Panel-Version') !== maintenance.target) {
            maintenance = { phase: 'failed', target: maintenance.target };
            render();
            return;
          }
          location.reload();
          return;
        }
        if (!res.ok) throw new Error();
      }
      const info = await api<VersionStatus>('/admin/api/version');
      if (maintenance.phase==='restarting' && maintenance.target && info.current===maintenance.target && info.instance!==instance) {
        location.reload();return;
      }
      maintenance = info.maintenance ?? { phase: 'disabled' };
      if (maintenance.phase === 'done') latest = '';
      render();
    } catch (error) {
      if (isAbortError(error) || lifetime.signal.aborted) return;
      if (Date.now() > deadline) {
        maintenance = { phase: 'unavailable', message: tr('未能确认服务状态，请刷新页面或查看维护日志。') };
        render();
        return;
      }
    }
    schedule();
  }
  async function load(check: boolean) {
    reading = true;
    render();
    try {
      const info = await api<VersionStatus>('/admin/api/version' + (check ? '?check=1' : ''));
      instance = info.instance;
      latest = info.state === 'available' ? (info.latest ?? '') : '';
      maintenance = info.maintenance ?? { phase: 'disabled' };
      const url =
        info.url === base ||
        new RegExp('^' + base.replaceAll('.', '\\.') + '/tag/v[0-9]+\\.[0-9]+\\.[0-9]+$').test(info.url)
          ? info.url
          : base;
      Object.assign(versionView, {
        root: info.root || '',
        current: info.current,
        state: info.state,
        message: info.message,
        url,
      });
      deadline = Date.now() + 300000;
      schedule();
    } catch (error) {
      if (!isAbortError(error)) {
        versionView.state = 'unavailable';
        versionView.message = tr('无法读取版本信息，请稍后重试');
      }
    } finally {
      reading = false;
      if (!lifetime.signal.aborted) render();
    }
  }
  async function submit(action: 'update' | 'restart' | 'rollback', rollbackTarget = '') {
    if (writing || (action === 'restart' && (maintenance.phase !== 'ready' || !maintenance.target))) return;
    const target =
      action === 'rollback'
        ? rollbackTarget
        : action === 'update'
          ? latest
          : maintenance.phase === 'ready'
            ? maintenance.target
            : '';
    writing = true;
    render();
    try {
      maintenance = await api<Maintenance>('/admin/api/version/' + action, {
        method: 'POST',
        body: { target: target ?? '' },
      });
      deadline = Date.now() + 300000;
      schedule();
    } catch (error) {
      if (!isAbortError(error)) {
        // Recover an accepted operation whose acknowledgement was lost.
        await load(false);
        if (!['preparing', 'restarting', 'ready'].includes(maintenance.phase))
          maintenance = { ...maintenance, message: (error as Error).message };
      }
    } finally {
      writing = false;
      if (!lifetime.signal.aborted) render();
    }
  }
  listen(window, 'panel-version-action', (event) => {
    const { action, target } = (event as CustomEvent).detail;
    if (versionView.busy) return;
    if (action === 'check') void load(true);
    else if (['update', 'restart', 'rollback'].includes(action)) void submit(action, target);
  });
  void load(false);
}
