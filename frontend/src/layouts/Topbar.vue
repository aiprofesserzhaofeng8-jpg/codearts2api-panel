<script setup lang="ts">
import { t as tr } from '../i18n';

import ThemeToggle from './ThemeToggle.vue';
import LocaleSwitcher from './LocaleSwitcher.vue';
import AdminHeading from './AdminHeading.vue';
import AccountMenu from './AccountMenu.vue';
import { logoutAdmin } from '../app/session';
import { principal } from '../app/authentication';
defineProps<{role: 'admin' | 'user'; open: boolean}>();
defineEmits<{menu: []}>();
</script>
<template>
  <header class="topbar">
    <button id="consoleMenuToggle" class="btn ghost console-menu-toggle" :aria-label="tr('打开导航')" :aria-expanded="open" aria-controls="consoleSidebar" @click="$emit('menu')"><svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg></button>
    <AdminHeading v-if="role === 'admin'" />
    <div v-else class="page-head"><slot name="heading" /></div>
    <div class="topbar-actions">
      <LocaleSwitcher />
      <ThemeToggle />
      <slot name="identity" />
      <AccountMenu v-if="role === 'admin' && principal" :account="principal" @logout="logoutAdmin" />
      <slot v-else name="actions" />
    </div>
  </header>
</template>
