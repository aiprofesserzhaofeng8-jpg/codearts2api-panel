<script setup lang="ts">
import { computed, ref } from 'vue';
import type { components } from '../api/generated/admin';
import { t } from '../i18n';
import UiIcon from '../components/UiIcon.vue';
import CloseButton from '../components/CloseButton.vue';

const props = defineProps<{ account: components['schemas']['User']; busy?: boolean }>();
const emit = defineEmits<{ profile: []; logout: [] }>();
const menu = ref<HTMLElement>();
const profile = ref<HTMLDialogElement>();
const admin = computed(() => props.account.role === 'admin');
const roleLabel = computed(() => t(admin.value ? '管理员' : '用户'));
const displayName = computed(() => props.account.username.split('@', 1)[0] || props.account.username);
const initial = computed(() => Array.from(displayName.value.trim())[0]?.toUpperCase());
function openProfile() {
  menu.value?.hidePopover();
  if (admin.value) profile.value?.showModal();
  else emit('profile');
}
</script>

<template>
  <div class="account-menu">
    <button id="accountMenuToggle" type="button" popovertarget="accountMenuPanel"
            :aria-label="displayName + ' · ' + roleLabel" :title="displayName" class="identity-trigger">
      <span class="identity-avatar"><img v-if="account.avatar" :src="account.avatar" alt=""><span v-else>{{initial}}</span></span>
      <span class="identity-text"><strong>{{displayName}}</strong><small>{{roleLabel}}</small></span>
      <UiIcon name="chevron-down" />
    </button>
    <div id="accountMenuPanel" ref="menu" popover="auto" class="identity-menu">
      <div class="identity-summary"><strong>{{displayName}}</strong><small>{{account.email && account.email !== account.username ? account.email : roleLabel}}</small></div>
      <button type="button" @click="openProfile"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="7" r="3.5"/><path d="M4 21v-2a8 8 0 0 1 16 0v2Z"/></svg>{{t('个人资料')}}</button>
      <a v-if="admin" href="https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel" target="_blank" rel="noopener noreferrer" @click="menu?.hidePopover()">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .8a11.3 11.3 0 0 0-3.57 22.02c.56.1.77-.24.77-.54v-2.1c-3.14.68-3.8-1.33-3.8-1.33-.51-1.3-1.25-1.64-1.25-1.64-1.03-.7.08-.69.08-.69 1.14.08 1.73 1.17 1.73 1.17 1.02 1.73 2.65 1.23 3.3.94.1-.73.4-1.23.72-1.51-2.51-.29-5.15-1.26-5.15-5.6 0-1.23.45-2.24 1.17-3.03-.12-.29-.51-1.44.11-3 0 0 .96-.31 3.1 1.16a10.8 10.8 0 0 1 5.64 0c2.16-1.47 3.1-1.16 3.1-1.16.62 1.56.23 2.71.11 3 .74.79 1.17 1.8 1.17 3.03 0 4.35-2.65 5.3-5.18 5.58.41.36.77 1.05.77 2.12v3.06c0 .3.2.65.78.54A11.31 11.31 0 0 0 12 .8Z"/></svg>GitHub
      </a>
      <div class="identity-signout">
        <button :id="admin ? 'forgetPw' : 'userLogout'" type="button" :disabled="busy" @click="menu?.hidePopover(); emit('logout')"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M9 4H5v16h4m-1-8h13m-5-5 5 5-5 5"/></svg>{{t('退出登录')}}</button>
      </div>
    </div>
    <dialog v-if="admin" ref="profile" class="modal identity-profile" aria-labelledby="identityProfileTitle">
      <div class="modal-head"><h2 id="identityProfileTitle">{{t('个人资料')}}</h2><CloseButton @click="profile?.close()" /></div>
      <dl class="modal-body"><dt>{{t('用户名')}}</dt><dd>{{account.username}}</dd><dt>{{t('账号类型')}}</dt><dd>{{roleLabel}}</dd><template v-if="account.email"><dt>{{t('邮箱')}}</dt><dd>{{account.email}}</dd></template></dl>
    </dialog>
  </div>
</template>

<style scoped>
.identity-trigger{display:flex;align-items:center;gap:8px;max-width:100%;background:transparent;border:0;border-radius:10px;padding:4px 6px;cursor:pointer;color:var(--text);font:inherit;text-align:start}
.identity-trigger:hover,.identity-trigger:focus-visible,.account-menu:has(:popover-open) .identity-trigger{background:var(--surface-3)}
.identity-avatar{display:grid;place-items:center;flex:none;width:32px;height:32px;border-radius:10px;background:var(--accent-solid);color:var(--accent-on-solid);font-size:15px;font-weight:650;overflow:hidden}
.identity-avatar img{width:100%;height:100%;object-fit:cover}
.identity-text{display:grid;min-width:0;gap:1px;line-height:1.25}
.identity-text strong{max-width:16ch;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:13px}
.identity-text small,.identity-summary small,.identity-trigger>.ui-icon{color:var(--text-3)}
.identity-text small,.identity-summary small{font-size:12px}
.identity-menu{position:fixed;inset:56px 12px auto auto;margin:0;width:min(224px,calc(100vw - 24px));padding:4px;border:1px solid var(--line);border-radius:12px;background:var(--surface);color:var(--text);box-shadow:var(--pop)}
@supports(position-area:bottom span-left){.identity-menu{inset:auto;position-area:bottom span-left;justify-self:end;margin-block-start:6px}}
.identity-summary{display:grid;gap:3px;padding:9px 10px 12px;margin-bottom:4px;border-bottom:1px solid var(--line);overflow-wrap:anywhere;font-size:14px}
.identity-menu button,.identity-menu a{display:flex;align-items:center;gap:10px;width:100%;min-height:36px;border:0;background:transparent;border-radius:6px;padding:6px 10px;font:inherit;font-size:14px;color:var(--text-2);text-decoration:none;cursor:pointer}
.identity-menu :is(button,a):is(:hover,:focus-visible){background:var(--surface-3)}
.identity-menu .ico{width:16px;height:16px}
.identity-signout{border-top:1px solid var(--line);padding-top:4px;margin-top:4px}
.identity-signout button{color:var(--err)}
.identity-profile{width:min(370px,calc(100vw - 32px))}
.identity-profile dl{margin:0;display:grid;grid-template-columns:auto 1fr;gap:12px 20px;font-size:14px}
.identity-profile dt{color:var(--text-2)}.identity-profile dd{margin:0;overflow-wrap:anywhere}
@media(max-width:640px){.identity-text,.identity-trigger>.ui-icon{display:none}}
@media(prefers-reduced-motion:no-preference){.identity-menu:popover-open{animation:select-reveal .16s ease}}
</style>
