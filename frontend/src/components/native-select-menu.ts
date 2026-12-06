// Keep each form's select as the value/validation owner, including dynamically populated options.
import { createApp } from 'vue';
import SearchableSelect from './SearchableSelect.vue';

export function installSelectMenus(root: HTMLElement) {
  let closeCurrent: (() => void) | undefined;
  let pressedOpenControl: HTMLSelectElement | null = null;

  function controlFor(event: Event) {
    const el = event.target;
    return el instanceof HTMLSelectElement && !el.multiple && el.size < 2 && !el.matches(':disabled') ? el : null;
  }

  function show(control: HTMLSelectElement) {
    closeCurrent?.();
    const host = document.createElement('div');
    (control.closest('dialog[open], [popover]:popover-open') ?? document.body).append(host);
    const label = control.getAttribute('aria-label') || control.labels?.[0]?.firstChild?.textContent?.trim() || control.selectedOptions[0]?.label || '';
    const app = createApp(SearchableSelect, {
      id: 'panel-select-menu', label, placeholder: '', externalControl: control,
    });
    const menu = app.mount(host) as unknown as { showExternal(): void };
    const popup = host.querySelector<HTMLElement>('[popover]')!;
    const rowActions = !!control.closest('.row-more');
    if (rowActions) popup.classList.add('row-actions-popup');
    const observer = new ResizeObserver(position);
    function position() {
      if (!control.isConnected || !control.getClientRects().length || control.matches(':disabled')) {
        close();
        return;
      }
      const rect = control.getBoundingClientRect();
      if (rowActions) {
        const gutter = 8;
        const viewport = document.documentElement.clientWidth;
        const left = Math.min(rect.right, viewport - gutter) - popup.offsetWidth;
        popup.style.left = Math.max(gutter, left) + 'px';
      } else {
        popup.style.width = rect.width + 'px';
        popup.style.left = rect.left + 'px';
      }
      const below = window.innerHeight - rect.bottom - 6;
      const above = rect.top - 6;
      const upwards = below < Math.min(322, control.options.length * 39 + 10) && above > below;
      popup.style.maxHeight = Math.max(0, upwards ? above : below) + 'px';
      popup.style.top = upwards ? 'auto' : rect.bottom + 5 + 'px';
      popup.style.bottom = upwards ? window.innerHeight - rect.top + 5 + 'px' : 'auto';
    }
    function close() {
      if (closeCurrent !== close) return;
      closeCurrent = undefined;
      observer.disconnect();
      document.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('resize', position);
      control.removeAttribute('aria-controls');
      control.removeAttribute('aria-expanded');
      app.unmount();
      host.remove();
    }
    function onScroll(event: Event) {
      if (!(event.target instanceof Node && popup.contains(event.target))) position();
    }
    closeCurrent = close;
    control.focus({ preventScroll: true });
    control.setAttribute('aria-expanded', 'true');
    control.setAttribute('aria-controls', popup.id);
    popup.addEventListener('toggle', () => { if (!popup.matches(':popover-open')) close(); });
    observer.observe(control);
    if (rowActions) observer.observe(popup);
    window.addEventListener('resize', position);
    document.addEventListener('scroll', onScroll, true);
    position();
    menu.showExternal();
  }

  // Light dismiss can close the popup on pointerup, before the trigger's click runs.
  root.addEventListener('pointerdown', event => {
    const control = controlFor(event);
    pressedOpenControl = control?.getAttribute('aria-expanded') === 'true' ? control : null;
  });
  root.addEventListener('pointercancel', () => { pressedOpenControl = null; });
  root.addEventListener('mousedown', event => {
    if (event.button === 0 && controlFor(event)) event.preventDefault();
  });
  root.addEventListener('click', event => {
    const control = controlFor(event);
    const wasOpen = event.detail > 0 && control === pressedOpenControl;
    pressedOpenControl = null;
    if (!control) return;
    event.preventDefault();
    if (wasOpen || control.getAttribute('aria-expanded') === 'true') {
      closeCurrent?.();
      control.focus({ preventScroll: true });
    } else {
      show(control);
    }
  });
  root.addEventListener('keydown', event => {
    const control = controlFor(event);
    if (!control || !['Enter', ' ', 'ArrowDown', 'ArrowUp', 'F4'].includes(event.key)) return;
    event.preventDefault();
    show(control);
  });
}
