<script setup lang="ts">
import { computed, nextTick, ref } from 'vue';
import { t } from '../i18n';

const props = defineProps<{
  id: string;
  label: string;
  placeholder: string;
  searchable?: boolean;
  externalControl?: HTMLSelectElement;
  defaultValue?: string;
  options?: { id: string; name: string }[];
  caption?: string;
}>();

const select = ref<HTMLSelectElement>();
const popup = ref<HTMLElement>();
const search = ref<HTMLInputElement>();
const list = ref<HTMLElement>();
const selected = ref(props.placeholder);
const value = ref(props.defaultValue ?? '');
const query = ref('');
const open = ref(false);
const active = ref(-1);
const keyboardHighlight = ref(false);
const available = ref<{ id: string; name: string; disabled: boolean }[]>([]);
function control() { return props.externalControl ?? select.value!; }
defineExpose({ showExternal: () => popup.value?.showPopover() });
const matches = computed(() => {
  const filter = query.value.trim().toLowerCase();
  return available.value.filter(option => option.name.toLowerCase().includes(filter) || option.id.toLowerCase().includes(filter));
});
const popupId = props.id + '-popup';
const listId = props.id + '-options';

function sync() {
  value.value = control().value;
  selected.value = control().selectedOptions[0]?.text ?? props.placeholder;
}

async function toggle(event: ToggleEvent) {
  open.value = event.newState === 'open';
  if (!open.value) {
    if (props.externalControl && popup.value?.contains(document.activeElement)) props.externalControl.focus({ preventScroll: true });
    return;
  }
  sync();
  available.value = Array.from(control().options)
    .filter(option => !option.hidden)
    .map(option => ({ id: option.value, name: option.label, disabled: option.matches(':disabled') }));
  query.value = '';
  keyboardHighlight.value = false;
  active.value = props.searchable ? -1 : available.value.findIndex(option => option.id === value.value);
  await nextTick();
  if (list.value) list.value.scrollTop = 0;
  if (props.searchable) search.value?.focus();
  else {
    list.value?.focus({ preventScroll: true });
    list.value?.children[active.value]?.scrollIntoView({ block: 'nearest' });
  }
}

function choose(id: string) {
  const control = props.externalControl ?? select.value!;
  if (control.matches(':disabled') || !Array.from(control.options).some(option => option.value === id && !option.matches(':disabled'))) return;
  if (control.value !== id) {
    control.value = id;
    control.dispatchEvent(new Event('input', { bubbles: true }));
    control.dispatchEvent(new Event('change', { bubbles: true }));
  }
  popup.value?.hidePopover();
  props.externalControl?.focus({ preventScroll: true });
}

async function navigate(event: KeyboardEvent) {
  if (event.isComposing) return;
  if (event.key === 'Tab' && props.externalControl) {
    popup.value?.hidePopover();
    props.externalControl.focus({ preventScroll: true });
    return;
  }
  const count = matches.value.length;
  if ((event.key === 'Enter' || (!props.searchable && event.key === ' ')) && count) {
    event.preventDefault();
    choose(matches.value[Math.max(0, active.value)].id);
  } else if (count && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
    event.preventDefault();
    keyboardHighlight.value = true;
    const step = event.key === 'ArrowDown' ? 1 : -1;
    let index = active.value < 0 && step < 0 ? 0 : active.value;
    for (let visited = 0; visited < count; visited++) {
      index = (index + step + count) % count;
      if (!matches.value[index].disabled) { active.value = index; break; }
    }
    await nextTick();
    list.value?.children[active.value]?.scrollIntoView({ block: 'nearest' });
  }
}
</script>

<template>
  <div class="searchable-select">
    <template v-if="!externalControl">
    <span v-if="caption" class="searchable-select-caption">{{ caption }}</span>
    <!-- The legacy filters still read the value and, for usage history, add options here. -->
    <select v-once :id="id" ref="select" hidden @change="sync" @input="sync">
      <option :value="defaultValue ?? ''">{{ placeholder }}</option>
      <slot />
      <option v-for="option in options" :key="option.id" :value="option.id">{{ option.name }}</option>
    </select>
    <button :id="id + '-trigger'" type="button" class="searchable-select-trigger"
            :aria-label="label + ' · ' + selected" :aria-expanded="open"
            :aria-controls="popupId" :popovertarget="popupId">
      <span>{{ selected }}</span>
      <svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>
    </button>
    </template>
    <div :class="{'external-select-popup': externalControl}" :id="popupId" ref="popup" class="searchable-select-popup" popover="auto" @beforetoggle="toggle">
      <div v-if="searchable" class="searchable-select-search">
        <span class="filter-search-icon" aria-hidden="true"></span>
        <input ref="search" v-model="query" role="combobox" aria-autocomplete="list" :aria-expanded="open"
               :aria-controls="listId" :aria-activedescendant="active < 0 ? undefined : listId + '-' + active"
               :aria-label="t('搜索上游')" :placeholder="t('搜索上游…')" autocomplete="off"
               @input="active = -1; if (list) list.scrollTop = 0" @keydown="navigate">
      </div>
      <div :id="listId" ref="list" class="searchable-select-options" role="listbox" :aria-label="label"
           :tabindex="searchable ? undefined : -1"
           :aria-activedescendant="!searchable && active >= 0 ? listId + '-' + active : undefined"
           @keydown="navigate">
        <div v-for="(option, index) in matches" :id="listId + '-' + index" :key="option.id" role="option"
             :aria-disabled="option.disabled || undefined" :aria-selected="option.id === value" :class="{ 'is-active': keyboardHighlight && active === index }"
             @pointerdown.prevent @click="choose(option.id)">
          <span>{{ option.name }}</span>
          <svg v-if="option.id === value" class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12 4 4L19 6"/></svg>
        </div>
      </div>
      <p v-if="!matches.length" class="searchable-select-empty" role="status">{{ t('没有匹配的上游') }}</p>
    </div>
  </div>
</template>
