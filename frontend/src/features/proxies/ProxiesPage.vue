<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import ProxyIcon from './ProxyIcon.vue';
import { api, isAbortError } from '../../api/client';
import type { components } from '../../api/generated/admin';
import { t, dateLocale } from '../../i18n';
import {
  address,
  proxyURL,
  schemes,
  parseLines,
  dateField,
  stamp,
  type ProxyRow,
  type Transfer,
} from './catalog';

type Catalog = components['schemas']['ProxyCatalog'];
type Test = components['schemas']['ProxyTest'];
const path = '/admin/api/proxies';
const data = ref<Catalog>(),
  busy = ref(false),
  error = ref(''),
  notice = ref('');
const search = ref(''),
  scheme = ref(''),
  status = ref(''),
  page = ref(1);
const size = ref(Number(localStorage.getItem('proxy-page-size')) || 20);
const sort = ref<keyof ProxyRow>('created_at'),
  direction = ref(-1);
const chosen = ref<string[]>([]),
  revealed = ref<Record<string, string>>({});
const copyMenu = ref('');
const qualityStatus: Record<string, string> = {
  pass: '通过',
  warn: '告警',
  challenge: '验证挑战',
  fail: '失败',
};
const modeLabels = {
  create: '创建代理',
  edit: '编辑代理',
  quality: '质量检测报告',
  accounts: '关联账号',
  delete: '删除代理',
  export: '导出代理',
  import: '导入代理',
};
const dialog = ref<HTMLDialogElement>(),
  mode = ref<'edit' | 'create' | 'import' | 'accounts' | 'quality' | 'export' | 'delete'>('create'),
  batch = ref(false);
const lines = ref(''),
  parsed = computed(() => parseLines(lines.value));
const fresh = () => ({
  id: '',
  name: '',
  protocol: 'http' as ProxyRow['protocol'],
  host: '',
  port: 8080,
  username: '',
  password: '',
  enabled: true,
  password_set: false,
  clear: false,
  date: '',
  fallback: 'none',
  backup: '',
  created_at: 0,
  expires_at: 0,
  expiry_warn_days: 7,
});
const form = ref(fresh()),
  showPassword = ref(false),
  probe = ref<Test>(),
  title = ref(''),
  members = ref<Catalog['accounts']>([]),
  targetIds = ref<string[]>([]),
  importRows = ref<Transfer[]>([]),
  filename = ref('');
const daysLeft = (p: ProxyRow) => Math.ceil((p.expires_at - Date.now() / 1000) / 86400);
const state = (p: ProxyRow) => (p.expired ? 'expired' : p.enabled ? 'active' : 'inactive');
const stateLabel = (p: ProxyRow) => t(p.expired ? '已过期' : p.enabled ? '已启用' : '已停用');
const rows = computed(() =>
  (data.value?.proxies || [])
    .filter(
      (p) =>
        (!scheme.value || scheme.value === p.protocol) &&
        (!status.value || status.value === state(p)) &&
        [p.name, p.host, p.username].some((v) => v.toLowerCase().includes(search.value.trim().toLowerCase())),
    )
    .sort((a, b) => {
      const x = a[sort.value],
        y = b[sort.value];
      return (
        direction.value *
        (typeof x === 'number' && typeof y === 'number'
          ? x - y
          : String(x ?? '').localeCompare(String(y ?? ''), dateLocale))
      );
    }),
);
const pages = computed(() => Math.max(1, Math.ceil(rows.value.length / size.value)));
const visible = computed(() => rows.value.slice((page.value - 1) * size.value, page.value * size.value));
const all = computed(() => !!visible.value.length && visible.value.every((p) => chosen.value.includes(p.id)));
const selection = () => (chosen.value.length ? [...chosen.value] : rows.value.map((p) => p.id));
watch([search, scheme, status, size], () => {
  page.value = 1;
});
watch(size, (v) => localStorage.setItem('proxy-page-size', String(v)));
watch(pages, (v) => {
  page.value = Math.min(page.value, v);
});
function order(key: keyof ProxyRow) {
  direction.value = sort.value === key ? -direction.value : 1;
  sort.value = key;
}
function togglePage() {
  const set = new Set(chosen.value);
  const checked = all.value;
  for (const p of visible.value) {
    if (checked) set.delete(p.id);
    else set.add(p.id);
  }
  chosen.value = [...set];
}
async function load() {
  const current = await api(path);
  data.value = current;
  chosen.value = chosen.value.filter((id) => current.proxies.some((p) => p.id === id));
  revealed.value = {};
}
async function run(work: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    await work();
  } catch (e) {
    if (!isAbortError(e)) error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
function visit() {
  if (location.hash === '#proxies') void run(load);
  else {
    revealed.value = {};
    copyMenu.value = '';
    dialog.value?.close();
  }
}
onMounted(() => {
  window.addEventListener('proxy-route', visit);
  visit();
});
onUnmounted(() => window.removeEventListener('proxy-route', visit));
function open(kind: typeof mode.value, name = '') {
  if (location.hash !== '#proxies') return;
  mode.value = kind;
  title.value = name;
  error.value = '';
  notice.value = '';
  dialog.value?.showModal();
}
function clear() {
  form.value = fresh();
  lines.value = '';
  importRows.value = [];
  filename.value = '';
  showPassword.value = false;
  batch.value = false;
}
function edit(p?: ProxyRow) {
  clear();
  if (p)
    form.value = {
      ...fresh(),
      ...p,
      password: '',
      date: dateField(p.expires_at),
      fallback: p.fallback_mode || 'none',
      backup: p.backup_proxy_id,
      expiry_warn_days: p.expiry_warn_days ?? 7,
    };
  open(p ? 'edit' : 'create');
}
const duration = computed({
  get: () =>
    form.value.date
      ? Math.max(
          0,
          Math.round((stamp(form.value.date) - (form.value.created_at || Date.now() / 1000)) / 86400),
        )
      : null,
  set: (v: number | string | null) => {
    if (v === null || v === '') form.value.date = '';
    else preset(Number(v));
  },
});
function preset(days: number) {
  const base = form.value.created_at || Math.floor(Date.now() / 1000);
  form.value.date = dateField(base + days * 86400);
}
async function save() {
  const f = form.value;
  if (batch.value && mode.value === 'create') {
    await importData(parsed.value.rows);
    return;
  }
  await api(f.id ? path + '/' + f.id : path, {
    method: f.id ? 'PUT' : 'POST',
    body: {
      name: f.name,
      protocol: f.protocol,
      host: f.host,
      port: f.port,
      username: f.username,
      enabled: f.enabled,
      ...(f.clear || f.password ? { password: f.clear ? '' : f.password } : {}),
      expiry_warn_days: f.expiry_warn_days,
      expires_at: f.date === dateField(f.expires_at) ? f.expires_at : stamp(f.date),
      fallback_mode: f.fallback,
      backup_proxy_id: f.fallback === 'proxy' ? f.backup : '',
      expected_revision: data.value?.revision,
    },
  });
  dialog.value?.close();
  await load();
}
async function readFile(e: Event) {
  error.value = '';
  importRows.value = [];
  const file = (e.target as HTMLInputElement).files?.[0];
  if (!file) return;
  filename.value = file.name;
  try {
    if (file.size > 4 * 1024 * 1024) throw Error();
    const v = JSON.parse(await file.text());
    if (
      !Array.isArray(v.proxies) ||
      v.accounts?.length ||
      (v.version && v.version !== 1) ||
      (v.type && !['sub2api-data', 'sub2api-bundle'].includes(v.type))
    )
      throw Error();
    importRows.value = v.proxies;
  } catch {
    error.value = t('请选择代理数据 JSON 文件');
  }
}
async function importData(rows: Transfer[]) {
  const result = await api('/admin/api/proxies/import', {
    method: 'POST',
    body: { expected_revision: data.value?.revision, proxies: rows },
  });
  dialog.value?.close();
  await load();
  notice.value = t('已导入') + ' ' + result.created + ' · ' + t('已跳过') + ' ' + result.skipped;
  if (result.failed) notice.value += ' · ' + t('失败') + ' ' + result.failed;
  if (result.warnings?.length) notice.value += ' · ' + result.warnings.join(' / ');
}
async function exportData() {
  const result = await api('/admin/api/proxies/export', {
    method: 'POST',
    body: { ids: targetIds.value, expected_revision: data.value?.revision },
  });
  const blob = URL.createObjectURL(new Blob([JSON.stringify(result, null, 2)], { type: 'application/json' }));
  const a = document.createElement('a');
  a.href = blob;
  a.download = 'sub2api-proxy-' + new Date().toISOString().replace(/\D/g, '').slice(0, 14) + '.json';
  a.click();
  setTimeout(() => URL.revokeObjectURL(blob), 1000);
  dialog.value?.close();
}
async function del() {
  let rev = data.value!.revision,
    deleted = 0,
    skipped = 0;
  for (const id of targetIds.value) {
    try {
      await api(path + '/' + id + '?expected_revision=' + rev, { method: 'DELETE' });
      rev++;
      deleted++;
    } catch (e) {
      if ((e as { reason?: string }).reason === 'proxy_in_use') {
        skipped++;
        continue;
      }
      throw e;
    }
  }
  dialog.value?.close();
  await load();
  notice.value = t('已删除') + ' ' + deleted + ' · ' + t('已跳过') + ' ' + skipped;
}
async function checks(ids: string[], quality = false, single = false) {
  let cursor = 0,
    failed = 0;
  let result: Test | undefined;
  await Promise.all(
    Array.from({ length: Math.min(ids.length, quality ? 3 : 5) }, async () => {
      while (cursor < ids.length) {
        const id = ids[cursor++];
        try {
          result = await api<Test>(path + '/' + id + (quality ? '/quality-check' : '/test'), {
            method: 'POST',
          });
          if (result.error || result.quality?.items.some((i) => i.status !== 'pass')) failed++;
        } catch {
          failed++;
        }
      }
    }),
  );
  await load();
  if (single && quality && result?.quality) {
    probe.value = result;
    open('quality', data.value?.proxies.find((p) => p.id === ids[0])?.name);
  } else notice.value = t('检测完成') + ' ' + ids.length + ' · ' + t('失败') + ' ' + failed;
}
async function secret(p: ProxyRow) {
  return p.password_set ? (await api<{ password: string }>(path + '/' + p.id + '/credentials')).password : '';
}
async function reveal(p: ProxyRow) {
  if (p.id in revealed.value) {
    delete revealed.value[p.id];
    return;
  }
  const pw = await secret(p);
  if (location.hash === '#proxies') revealed.value[p.id] = pw;
}
async function copy(p: ProxyRow, format: string) {
  copyMenu.value = '';
  const url = format === 'address' ? address(p) : proxyURL(p, await secret(p));
  await navigator.clipboard.writeText(format === 'auth' ? url.replace(/^\w+:\/\//, '') : url);
  notice.value = t('已复制');
}
async function accountList(p: ProxyRow) {
  members.value = (await api<{ accounts: Catalog['accounts'] }>(path + '/' + p.id + '/accounts')).accounts;
  open('accounts', p.name);
}
function confirmAction(kind: 'delete' | 'export', ids: string[]) {
  targetIds.value = ids;
  open(kind);
}
const headings: [string, keyof ProxyRow | null][] = [
  ['名称', 'name'],
  ['协议', 'protocol'],
  ['地址', null],
  ['认证', null],
  ['位置', null],
  ['关联账号', 'account_count'],
  ['延迟', null],
  ['有效期', 'expires_at'],
  ['创建时间', 'created_at'],
  ['状态', 'enabled'],
  ['操作', null],
];
</script>
<template>
  <section id="tab-proxies" role="tabpanel" aria-labelledby="nav-proxies">
    <div id="egressProxies" class="proxy-page">
      <div class="proxy-tools">
        <label class="proxy-search"
          ><ProxyIcon name="search" /><input
            v-model="search"
            type="search"
            :aria-label="t('搜索代理')"
            :placeholder="t('搜索代理')"
        /></label>
        <select v-model="scheme" :aria-label="t('筛选协议')">
          <option value="">{{ t('全部协议') }}</option>
          <option v-for="s in schemes" :key="s" :value="s">{{ s.toUpperCase() }}</option>
        </select>
        <select v-model="status" :aria-label="t('筛选状态')">
          <option value="">{{ t('全部状态') }}</option>
          <option value="active">{{ t('已启用') }}</option>
          <option value="inactive">{{ t('已停用') }}</option>
          <option value="expired">{{ t('已过期') }}</option>
        </select>
        <div class="proxy-actions">
          <button class="btn" :disabled="busy" :aria-label="t('刷新')" :title="t('刷新')" @click="run(load)">
            <ProxyIcon name="refresh" />
          </button>
          <button class="btn" :disabled="busy || !selection().length" @click="run(() => checks(selection()))">
            <ProxyIcon name="test" />{{ t('测试连接') }}
          </button>
          <button
            class="btn"
            :disabled="busy || !selection().length"
            @click="run(() => checks(selection(), true))"
          >
            <ProxyIcon name="quality" />{{ t('批量质检') }}
          </button>
          <button
            class="btn danger"
            :disabled="busy || !chosen.length"
            @click="confirmAction('delete', [...chosen])"
          >
            <ProxyIcon name="delete" />{{ t('批量删除') }}
          </button>
          <button
            class="btn"
            :disabled="busy"
            @click="
              clear();
              open('import');
            "
          >
            {{ t('导入') }}
          </button>
          <button
            class="btn"
            :disabled="busy || !selection().length"
            @click="confirmAction('export', selection())"
          >
            {{ t(chosen.length ? '导出选中' : '导出') }}
          </button>
          <button class="btn primary" :disabled="busy" @click="edit()">
            <ProxyIcon name="plus" />{{ t('创建代理') }}
          </button>
        </div>
      </div>
      <div v-if="error && !dialog?.open" role="alert" class="proxy-err">{{ error }}</div>
      <div v-if="notice || busy" role="status" class="proxy-msg">{{ busy ? t('处理中…') : notice }}</div>
      <div class="proxy-grid">
        <div class="proxy-scroll">
          <table>
            <thead>
              <tr>
                <th>
                  <input type="checkbox" :aria-label="t('选择当前页')" :checked="all" @change="togglePage" />
                </th>
                <th
                  v-for="[label, key] in headings"
                  :key="label"
                  :aria-sort="key === sort ? (direction === 1 ? 'ascending' : 'descending') : undefined"
                >
                  <button v-if="key" class="plain" @click="order(key)">
                    {{ t(label) }}
                    <span aria-hidden="true">{{
                      key === sort ? (direction === 1 ? '↑' : '↓') : '↕'
                    }}</span></button
                  ><template v-else>{{ t(label) }}</template>
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="p in visible" :key="p.id">
                <td><input v-model="chosen" type="checkbox" :value="p.id" :aria-label="p.name" /></td>
                <td>
                  <strong>{{ p.name }}</strong>
                </td>
                <td>
                  <span class="protocol">{{ p.protocol.toUpperCase() }}</span>
                </td>
                <td>
                  <div class="inline">
                    <code>{{ address(p) }}</code
                    ><button
                      class="glyph"
                      :title="t('复制代理地址')"
                      :aria-label="t('复制代理地址')"
                      @click="run(() => copy(p, 'url'))"
                      @contextmenu.prevent="copyMenu = p.id"
                    >
                      <ProxyIcon name="copy" />
                    </button>
                    <button
                      class="plain"
                      :aria-label="t('复制格式')"
                      @click="copyMenu = copyMenu === p.id ? '' : p.id"
                    >
                      ⌄
                    </button>
                  </div>
                  <div v-if="copyMenu === p.id" class="formats">
                    <button
                      v-for="[key, label] in [
                        ['address', 'host:port'],
                        ['auth', 'user:pass@host:port'],
                        ['url', 'URL'],
                      ]"
                      :key="key"
                      class="plain"
                      @click="run(() => copy(p, key!))"
                    >
                      {{ label }}
                    </button>
                  </div>
                </td>
                <td>
                  <template v-if="p.username"
                    ><span>{{ p.username }}</span>
                    <div v-if="p.password_set" class="inline">
                      <code>{{ revealed[p.id] ?? '••••••' }}</code
                      ><button
                        class="glyph"
                        :aria-label="t(p.id in revealed ? '隐藏密码' : '显示密码')"
                        @click="run(() => reveal(p))"
                      >
                        <ProxyIcon name="eye" />
                      </button></div></template
                  ><span v-else>—</span>
                </td>
                <td>
                  {{ [p.last_test?.country, p.last_test?.city].filter(Boolean).join(' · ') || '—'
                  }}<small>{{ p.last_test?.ip }}</small>
                </td>
                <td>
                  <button
                    class="link"
                    :aria-label="t('关联账号') + ' ' + p.account_count"
                    @click="run(() => accountList(p))"
                  >
                    {{ p.account_count }}
                  </button>
                </td>
                <td>
                  <span v-if="p.last_test?.error" class="failure" :title="p.last_test.error">{{
                    t('测试失败')
                  }}</span
                  ><span v-else>{{ p.last_test ? p.last_test.latency_ms + ' ms' : '—' }}</span
                  ><small v-if="p.last_test?.quality"
                    ><button
                      class="link"
                      @click="
                        probe = p.last_test;
                        open('quality', p.name);
                      "
                    >
                      {{ p.last_test.quality.grade }} · {{ p.last_test.quality.score }}/100
                    </button></small
                  >
                </td>
                <td>
                  {{ dateField(p.expires_at) || t('长期有效')
                  }}<small
                    v-if="p.expires_at && !p.expired"
                    :class="{ failure: daysLeft(p) <= 3, near: daysLeft(p) > 3 && daysLeft(p) <= 7 }"
                    >{{ Math.max(0, daysLeft(p)) }} {{ t('天后到期') }}</small
                  >
                </td>
                <td>{{ dateField(p.created_at) || '—' }}</td>
                <td>
                  <span class="status-pill" :class="state(p)">{{ stateLabel(p) }}</span>
                </td>
                <td>
                  <div class="row-actions">
                    <button
                      v-for="item in ['test', 'quality', 'edit', 'delete'] as const"
                      :key="item"
                      class="plain"
                      :disabled="busy"
                      @click="
                        item === 'test'
                          ? run(() => checks([p.id]))
                          : item === 'quality'
                            ? run(() => checks([p.id], true, true))
                            : item === 'edit'
                              ? edit(p)
                              : confirmAction('delete', [p.id])
                      "
                    >
                      <ProxyIcon :name="item" />{{
                        t({ test: '测试', quality: '质检', edit: '编辑', delete: '删除' }[item])
                      }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="!visible.length" class="proxy-empty">
          <ProxyIcon name="network" /><strong>{{
            t(busy ? '正在加载' : data?.proxies.length ? '没有匹配的代理' : '暂无代理')
          }}</strong>
          <button
            v-if="!busy"
            class="link"
            @click="data?.proxies.length ? (search = scheme = status = '') : edit()"
          >
            {{ t(data?.proxies.length ? '清除筛选' : '创建代理') }}
          </button>
        </div>
        <footer class="proxy-pages">
          <span
            >{{ t('共') }} {{ rows.length }} {{ t('个代理')
            }}<template v-if="chosen.length"> · {{ t('已选择') }} {{ chosen.length }}</template></span
          >
          <div class="inline">
            <select v-model.number="size" :aria-label="t('每页条数')">
              <option v-for="n in [10, 20, 50, 100]" :key="n" :value="n">
                {{ n }} / {{ t('页') }}
              </option></select
            ><button class="btn" :disabled="page <= 1" :aria-label="t('上一页')" @click="page--">‹</button
            >{{ page }} / {{ pages
            }}<button class="btn" :disabled="page >= pages" :aria-label="t('下一页')" @click="page++">
              ›
            </button>
          </div>
        </footer>
      </div>
      <dialog ref="dialog" class="modal proxy-modal" aria-labelledby="proxy-dialog-title" @close="clear">
        <header class="modal-head">
          <h2 id="proxy-dialog-title">
            {{ t(modeLabels[mode]) }}<template v-if="title"> · {{ title }}</template>
          </h2>
          <button class="btn" @click="dialog?.close()">{{ t('关闭') }}</button>
        </header>
        <form v-if="mode === 'edit' || mode === 'create'" @submit.prevent="run(save)">
          <div class="proxy-body">
            <div v-if="mode === 'create'" class="segments">
              <button
                v-for="[value, label] in [
                  [false, '单个添加'],
                  [true, '批量添加'],
                ] as const"
                :key="label"
                type="button"
                :aria-pressed="batch === value"
                @click="batch = value"
              >
                {{ t(label) }}
              </button>
            </div>
            <template v-if="batch"
              ><label
                >{{ t('代理 URL，每行一个')
                }}<textarea
                  v-model="lines"
                  rows="7"
                  placeholder="http://user:pass@host:8080"
                  spellcheck="false"
                />
              </label>
              <p>
                {{ t('有效') }} {{ parsed.rows.length }} · {{ t('重复') }} {{ parsed.duplicates }} ·
                {{ t('无效') }} {{ parsed.invalid }}
              </p></template
            >
            <template v-else
              ><label
                >{{ t('名称') }}<input v-model.trim="form.name" required maxlength="100" autofocus
              /></label>
              <div class="form-grid endpoint">
                <label
                  >{{ t('协议')
                  }}<select v-model="form.protocol">
                    <option v-for="s in schemes" :key="s" :value="s">{{ s.toUpperCase() }}</option>
                  </select></label
                >
                <label
                  >{{ t('主机')
                  }}<input v-model.trim="form.host" required placeholder="proxy.example.com" /></label
                ><label
                  >{{ t('端口')
                  }}<input v-model.number="form.port" required min="1" max="65535" type="number"
                /></label>
              </div>
              <div class="form-grid">
                <label>{{ t('用户名') }}<input v-model="form.username" autocomplete="off" /></label
                ><label
                  >{{ t('密码')
                  }}<input
                    v-model="form.password"
                    :type="showPassword ? 'text' : 'password'"
                    autocomplete="new-password"
                    :placeholder="form.password_set ? t('留空保留原密码') : ''"
                /></label>
              </div>
              <div class="inline">
                <label class="check"
                  ><input v-model="showPassword" type="checkbox" />{{ t('显示密码') }}</label
                ><label v-if="form.password_set" class="check"
                  ><input v-model="form.clear" type="checkbox" />{{ t('清除已保存的密码') }}</label
                >
              </div>
              <div class="form-grid">
                <label>{{ t('有效期') }}<input v-model="form.date" type="date" /></label
                ><label
                  >{{ t('到期策略')
                  }}<select v-model="form.fallback">
                    <option value="none">{{ t('保留绑定，停止使用') }}</option>
                    <option value="proxy">{{ t('切换至备用代理') }}</option>
                    <option value="direct">{{ t('改为直连') }}</option>
                  </select></label
                >
              </div>
              <div class="inline presets">
                <input
                  class="proxy-duration"
                  :aria-label="t('有效天数')"
                  :placeholder="t('有效天数')"
                  v-model.number="duration"
                  type="number"
                  min="0"
                  max="36500"
                /><button v-for="n in [7, 30, 90, 180]" :key="n" class="btn" type="button" @click="preset(n)">
                  {{ n }} {{ t('天') }}</button
                ><button class="btn" type="button" @click="form.date = ''">{{ t('长期有效') }}</button>
              </div>
              <label v-if="form.fallback === 'proxy'"
                >{{ t('备用代理')
                }}<select v-model="form.backup" required>
                  <option value="">{{ t('选择代理') }}</option>
                  <option
                    v-for="p in data?.proxies.filter((p) => p.id !== form.id)"
                    :key="p.id"
                    :value="p.id"
                  >
                    {{ p.name }}
                  </option>
                </select></label
              >
              <label class="check"
                ><input v-model="form.enabled" type="checkbox" />{{ t('启用代理') }}</label
              ></template
            >
            <p v-if="error" role="alert" class="failure">{{ error }}</p>
          </div>
          <footer class="modal-actions">
            <button type="button" class="btn" @click="dialog?.close()">{{ t('取消') }}</button
            ><button class="btn primary" :disabled="busy || (batch && !parsed.rows.length)">
              {{ t(batch ? '导入' : '保存') }}
            </button>
          </footer>
        </form>
        <template v-else
          ><div class="proxy-body">
            <template v-if="mode === 'import'"
              ><label
                >{{ t('代理数据文件') }}<input type="file" accept="application/json,.json" @change="readFile"
              /></label>
              <p v-if="filename">{{ filename }} · {{ importRows.length }} {{ t('个代理') }}</p></template
            >
            <p v-if="mode === 'export'">{{ t('导出文件包含代理的明文密码。') }} ({{ targetIds.length }})</p>
            <p v-if="mode === 'delete'">
              {{ t('删除所选代理？仍有关联的代理将保留。') }} ({{ targetIds.length }})
            </p>
            <template v-if="mode === 'accounts'"
              ><span v-if="!members.length">{{ t('暂无关联账号') }}</span>
              <ul v-else class="members">
                <li v-for="a in members" :key="a.id">
                  {{ a.name }} <small>{{ [a.platform, a.notes].filter(Boolean).join(' · ') }}</small>
                </li>
              </ul></template
            >
            <template v-if="mode === 'quality' && probe?.quality"
              ><div class="quality-result">
                <strong>{{ probe.quality.grade }}</strong>
                <div>
                  {{ probe.quality.score }} / 100<small>{{
                    [probe.ip, probe.country, probe.city].filter(Boolean).join(' · ') || probe.error
                  }}</small>
                </div>
              </div>
              <table>
                <thead>
                  <tr>
                    <th>{{ t('目标') }}</th>
                    <th>{{ t('状态') }}</th>
                    <th>HTTP</th>
                    <th>{{ t('延迟') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="i in probe.quality.items" :key="i.target">
                    <td>{{ i.target }}</td>
                    <td>{{ t(qualityStatus[i.status] || i.status) }}</td>
                    <td>{{ i.http_status || '—' }}</td>
                    <td>{{ i.latency_ms }} ms</td>
                  </tr>
                </tbody>
              </table></template
            >
            <p v-if="error" role="alert" class="failure">{{ error }}</p>
          </div>
          <footer v-if="['delete', 'export', 'import'].includes(mode)" class="modal-actions">
            <button class="btn" @click="dialog?.close()">{{ t('取消') }}</button
            ><button
              class="btn"
              :class="mode === 'delete' ? 'danger' : 'primary'"
              :disabled="busy || (mode === 'import' && !importRows.length)"
              @click="
                run(mode === 'delete' ? del : mode === 'export' ? exportData : () => importData(importRows))
              "
            >
              {{
                t({ delete: '删除', export: '导出', import: '导入' }[mode as 'delete' | 'export' | 'import'])
              }}
            </button>
          </footer>
        </template>
      </dialog>
    </div>
  </section>
</template>
<style scoped>
.proxy-page small.failure {
  color: var(--err);
}
.proxy-page small.near {
  color: var(--warn);
}
.proxy-page {
  display: grid;
  gap: 14px;
  min-width: 0;
}
.proxy-tools,
.proxy-actions,
.inline,
.row-actions,
.segments,
.proxy-pages {
  display: flex;
  align-items: center;
  gap: 8px;
}
.proxy-tools,
.proxy-actions,
.presets {
  flex-wrap: wrap;
}
.proxy-tools > select,
.proxy-pages select {
  width: auto;
}
.proxy-search {
  position: relative;
  flex: 1 1 158px;
  max-width: 256px;
}
.proxy-search input {
  width: 100%;
  padding-left: 32px;
}
.proxy-search svg {
  position: absolute;
  left: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-3);
}
.proxy-page svg {
  width: 16px;
  height: 16px;
  flex: none;
}
.proxy-actions {
  margin-left: auto;
}
.proxy-actions .btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.proxy-grid {
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--r-lg);
  background: var(--surface);
}
.proxy-scroll {
  overflow-x: auto;
}
.proxy-grid table {
  width: 100%;
  white-space: nowrap;
}
.proxy-grid th,
.proxy-grid td {
  padding: 12px 9px;
  text-align: left;
}
.proxy-grid th {
  background: var(--surface-2);
}
.proxy-grid th:first-child,
.proxy-grid td:first-child {
  padding-left: 15px;
}
.proxy-page input[type='checkbox'] {
  appearance: auto;
  width: 15px;
  height: 15px;
  min-width: 15px;
  margin: 0;
  border-radius: 3px;
  accent-color: var(--accent-solid);
}
.proxy-page input[type='checkbox']::after {
  content: none;
}
.plain,
.glyph,
.link {
  font: inherit;
  color: inherit;
  background: none;
  border: 0;
  cursor: pointer;
  padding: 0;
}
.plain:hover,
.glyph:hover,
.link {
  color: var(--accent-text);
}
th .plain span {
  color: var(--text-3);
  font-size: 10px;
}
.glyph {
  display: inline-flex;
  color: var(--text-3);
}
.row-actions {
  gap: 12px;
}
.row-actions button {
  display: grid;
  justify-items: center;
  gap: 3px;
  color: var(--text-2);
  font-size: 11px;
}
.protocol,
.status-pill {
  display: inline-flex;
  border-radius: 5px;
  padding: 3px 7px;
  background: var(--surface-3);
  color: var(--text-2);
  font-size: 11px;
  font-weight: 600;
}
.status-pill.active {
  color: var(--ok);
  background: var(--ok-soft);
}
.status-pill.expired,
.failure,
.proxy-err {
  color: var(--err);
}
.formats {
  display: grid;
  gap: 6px;
  text-align: left;
  margin-top: 6px;
}
.proxy-page small {
  display: block;
  color: var(--text-3);
}
.proxy-pages {
  justify-content: space-between;
  flex-wrap: wrap;
  padding: 10px 16px;
  border-top: 1px solid var(--line);
  font-size: 12px;
  color: var(--text-2);
}
.proxy-pages .btn {
  min-height: 30px;
  padding: 3px 9px;
}
.proxy-empty {
  display: grid;
  justify-items: center;
  gap: 8px;
  padding: 48px 16px;
  color: var(--text-2);
}
.proxy-empty svg {
  width: 32px;
  height: 32px;
  margin-bottom: 6px;
  color: var(--text-3);
}
.proxy-body {
  display: grid;
  gap: 15px;
  padding: 20px 22px;
}
.proxy-body p {
  margin: 0;
}
.proxy-body label {
  display: grid;
  gap: 6px;
  font-size: 13px;
  color: var(--text-2);
}
.proxy-body label.check {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.form-grid.endpoint {
  grid-template-columns: 1fr 2fr 1fr;
}
.proxy-body :is(input:not([type='checkbox']), select, textarea) {
  width: 100%;
  min-width: 0;
}
.segments {
  background: var(--surface-3);
  border-radius: 8px;
  padding: 3px;
  width: fit-content;
}
.segments button {
  background: transparent;
  border: 0;
  padding: 6px 12px;
  color: var(--text-2);
  border-radius: 5px;
}
.segments [aria-pressed='true'] {
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--panel-shadow);
}
.proxy-body .presets .proxy-duration {
  width: 90px;
}
.presets .btn {
  font-size: 11px;
  min-height: 25px;
  padding: 2px 7px;
}
.quality-result {
  display: flex;
  align-items: center;
  gap: 16px;
}
.quality-result strong {
  font-size: 32px;
  color: var(--accent-text);
}
.members {
  padding-left: 20px;
}
.proxy-msg,
.proxy-err {
  font-size: 13px;
}
.proxy-msg {
  color: var(--text-2);
}
@media (max-width: 650px) {
  .proxy-actions {
    margin-left: 0;
  }
  .proxy-search {
    max-width: none;
  }
  .form-grid,
  .form-grid.endpoint {
    grid-template-columns: 1fr;
  }
  .proxy-body {
    padding: 16px;
  }
}
</style>
