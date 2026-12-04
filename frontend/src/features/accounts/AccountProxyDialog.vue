<script setup lang="ts">
import CloseButton from '../../components/CloseButton.vue';
import ProxyIcon from '../proxies/ProxyIcon.vue';
import { address } from '../proxies/catalog';
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { api, isAbortError } from '../../api/client';
import { t } from '../../i18n';
import type { components } from '../../api/generated/admin';
const dialog = ref<HTMLDialogElement>(),
  account = ref(''),
  name = ref(''),
  selected = ref(''),
  error = ref(''),
  busy = ref(false);
const direct = ref(false);
const catalog = ref<components['schemas']['ProxyCatalog']>();
const selectedProxy = computed(() => catalog.value?.proxies.find((p) => p.id === selected.value));
async function open(e: Event) {
  if (dialog.value?.open) return;
  account.value = (e as CustomEvent<string>).detail;
  catalog.value = undefined;
  direct.value = false;
  name.value = '';
  selected.value = '';
  error.value = '';
  dialog.value?.showModal();
  try {
    const data = await api('/admin/api/proxies');
    const row = data.accounts.find((a) => a.id === account.value);
    if (!row) throw new Error(t('账号不存在'));
    name.value = row.name;
    direct.value = !!row.direct;
    selected.value = direct.value ? '@direct' : row.proxy_id;
    catalog.value = data;
  } catch (e) {
    if (!isAbortError(e)) error.value = (e as Error).message;
  }
}
async function save() {
  if (!catalog.value || busy.value) return;
  if (selected.value === '@direct') {
    dialog.value?.close();
    return;
  }
  busy.value = true;
  error.value = '';
  try {
    await api('/admin/api/proxies/binding', {
      method: 'PUT',
      body: {
        expected_revision: catalog.value.revision,
        account_id: account.value,
        proxy_id: selected.value,
      },
    });
    dialog.value?.close();
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
onMounted(() => window.addEventListener('account-egress', open));
onUnmounted(() => window.removeEventListener('account-egress', open));
</script>
<template>
  <dialog
    ref="dialog"
    class="modal modal-small account-proxy"
    aria-labelledby="account-proxy-title"
    :aria-describedby="name ? 'account-proxy-owner' : undefined"
  >
    <form @submit.prevent="save">
      <header class="proxy-heading">
        <span class="route-icon"><ProxyIcon name="network" /></span>
        <div class="heading-text">
          <h2 id="account-proxy-title">{{ t('出站代理') }}</h2>
          <p v-if="name" id="account-proxy-owner">
            <span>{{ t('账号') }}</span
            ><bdi>{{ name }}</bdi>
          </p>
        </div>
        <CloseButton :disabled="busy" @click="dialog?.close()" />
      </header>
      <div class="proxy-body">
        <label for="account-proxy-route">{{ t('网络出口') }}</label>
        <select
          id="account-proxy-route"
          v-model="selected"
          :disabled="!catalog || busy"
          :aria-describedby="catalog ? 'account-proxy-detail' : undefined"
        >
          <option v-if="direct" value="@direct">{{ t('直连（到期回退）') }}</option>
          <option value="">{{ t(catalog || error ? '跟随服务设置' : '加载中…') }}</option>
          <option
            v-for="p in catalog?.proxies.filter((p) => p.enabled || p.id === selected)"
            :key="p.id"
            :value="p.id"
            :disabled="!p.enabled"
          >
            {{ p.name }} · {{ p.enabled ? p.protocol.toUpperCase() : t('已停用') }}
          </option>
        </select>
        <p v-if="catalog" id="account-proxy-detail" class="route-detail">
          <code v-if="selectedProxy">{{ selectedProxy.protocol }}://{{ address(selectedProxy) }}</code>
          <template v-else>{{
            t(
              direct && selected === '@direct'
                ? '代理已到期，当前账号使用直连。'
                : '此账号沿用服务的默认网络出口。',
            )
          }}</template>
        </p>
        <p v-if="error" role="alert" class="proxy-error">{{ error }}</p>
      </div>
      <footer class="modal-actions">
        <button class="btn" type="button" @click="dialog?.close()" :disabled="busy">{{ t('取消') }}</button>
        <button class="btn primary" :disabled="!catalog || busy">{{ t(busy ? '保存中…' : '保存') }}</button>
      </footer>
    </form>
  </dialog>
</template>
<style scoped>
.account-proxy {
  --inset: clamp(18px, 5vw, 24px);
}
.proxy-heading {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 22px var(--inset) 0;
}
.route-icon {
  display: grid;
  place-items: center;
  flex: none;
  width: 42px;
  height: 42px;
  border-radius: 12px;
  background: var(--accent-soft);
  color: var(--accent-text);
}
.route-icon svg {
  width: 22px;
  height: 22px;
}
.heading-text {
  min-width: 0;
}
.heading-text h2 {
  margin: 0;
  font-size: 18px;
  line-height: 1.4;
}
.heading-text p {
  display: flex;
  align-items: baseline;
  gap: 7px;
  margin: 3px 0 0;
  color: var(--text-3);
  font-size: 12px;
  line-height: 1.5;
}
.heading-text p span {
  flex: none;
}
.heading-text bdi {
  color: var(--text-2);
  overflow-wrap: anywhere;
}
.proxy-body {
  padding: 22px var(--inset) 20px;
}
.proxy-body label {
  display: block;
  color: var(--text-2);
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 7px;
}
.proxy-body select {
  width: 100%;
  height: 40px;
  font-size: 14px;
}
.route-detail,
.proxy-error {
  margin: 8px 0 0;
  font-size: 12px;
  line-height: 1.6;
  overflow-wrap: anywhere;
  color: var(--text-3);
}
.route-detail code {
  padding: 0;
  background: transparent;
  font-size: inherit;
}
.proxy-error {
  color: var(--err);
}
.account-proxy .modal-actions {
  padding: 13px var(--inset);
  background: var(--surface-2);
}
.modal-actions .btn {
  min-width: 66px;
}
</style>
