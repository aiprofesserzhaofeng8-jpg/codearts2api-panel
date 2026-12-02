import { reactive } from 'vue';
import { t as tr, dateLocale } from '../../i18n';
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
  maintenance: { phase: 'disabled' } as Maintenance,
  url: '',
});
export const requestVersionAction = (action: 'update' | 'restart' | 'rollback' | 'check', target = '') =>
  window.dispatchEvent(new CustomEvent('panel-version-action', { detail: { action, target } }));
const base = 'https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases';
const messages: Record<string, string> = {
  preparing: '正在下载并校验新版，当前服务继续运行。',
  ready: '新版已准备好，点击立即重启以启用。',
  restarting: '正在重启，服务恢复后将自动刷新。',
  failed: '维护操作失败。请检查维护服务日志后重试。',
  disabled: '此安装使用服务器工具升级和重启。',
  unavailable: '维护服务暂时不可用。',
  done: '服务已重启。',
};

export function mountVersion(): void {
  const button = document.querySelector<HTMLButtonElement>('#checkVersion');
  const current = document.querySelector<HTMLElement>('#runningVersion');
  const message = document.querySelector<HTMLElement>('#versionMessage');
  const link = document.querySelector<HTMLAnchorElement>('#releaseLink');
  if (!button || !current || !message || !link) return;
  const update = document.querySelector<HTMLButtonElement>('#prepareUpdate');
  const restart = document.querySelector<HTMLButtonElement>('#restartPanel');
  const detail = document.querySelector<HTMLElement>('#maintenanceMessage');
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
    const enabled = !['disabled', 'unavailable'].includes(phase);
    Object.assign(versionView, { latest, busy, maintenance });
    button!.disabled = busy;
    if (update) {
      update.hidden = !enabled || !latest || phase === 'ready';
      update.disabled = busy;
      update.textContent = tr('升级') + ' ' + latest;
    }
    if (restart) {
      restart.hidden = !enabled;
      restart.disabled = busy;
      restart.classList.toggle('primary', phase === 'ready');
    }
    if (detail)
      detail.textContent =
        (maintenance.target ? maintenance.target + ' · ' : '') +
        tr(maintenance.message || messages[phase] || '');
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
        maintenance = { phase: 'unavailable' };
        render();
        if (detail) detail.textContent = tr('未能确认服务状态，请刷新页面或查看维护日志。');
        return;
      }
    }
    schedule();
  }
  async function load(check: boolean) {
    reading = true;
    render();
    message!.textContent = tr(check ? '正在检查更新…' : '正在读取运行版本…');
    try {
      const info = await api<VersionStatus>('/admin/api/version' + (check ? '?check=1' : ''));
      current!.textContent = info.current || tr('未知');
      instance = info.instance;
      latest = info.state === 'available' ? (info.latest ?? '') : '';
      maintenance = info.maintenance ?? { phase: 'disabled' };
      message!.textContent =
        (info.latest ? tr('最新正式版 ') + info.latest + ' · ' : '') +
        tr(info.message) +
        (info.checked_at ? '（' + new Date(info.checked_at).toLocaleString(dateLocale) + '）' : '');
      link!.href =
        info.url === base ||
        new RegExp('^' + base.replaceAll('.', '\\.') + '/tag/v[0-9]+\\.[0-9]+\\.[0-9]+$').test(info.url)
          ? info.url
          : base;
      Object.assign(versionView, {
        root: info.root || '',
        current: info.current,
        state: info.state,
        message: info.message,
        url: link!.href,
      });
      deadline = Date.now() + 300000;
      schedule();
    } catch (error) {
      if (!isAbortError(error)) {
        versionView.state = 'unavailable';
        versionView.message = message!.textContent = tr('无法读取版本信息，请稍后重试');
      }
    } finally {
      reading = false;
      if (!lifetime.signal.aborted) render();
    }
  }
  async function submit(action: 'update' | 'restart' | 'rollback', rollbackTarget = '') {
    if (writing) return;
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
          versionView.message = message!.textContent = (error as Error).message;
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
  listen(button, 'click', () => {
    void load(true);
  });
  if (update)
    listen(update, 'click', () => {
      void submit('update');
    });
  if (restart)
    listen(restart, 'click', () => {
      void submit('restart');
    });
  void load(false);
}
