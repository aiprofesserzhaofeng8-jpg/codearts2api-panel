// Serve frontend/dist locally. API calls are intercepted before reaching the server.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

const base = new URL(process.env.CODEARTS_TEST_BASE || 'http://127.0.0.1:18647');
const accounts = ['slow', 'fast'].map(id => ({
  id, name: id, provider: 'teleagent', scope: 'cn', enabled: true, status: 'ok',
}));
const balance = (id, remaining) => ({
  id, ok: true, credit: { available: true, kind: 'credits', updated_at: Math.floor(Date.now()/1000),
    windows: [{ id: 'balance', name: '积分余额', remaining, unit: 'credits' }] },
});

async function check(browser, locale) {
  const ctx = await browser.newContext({locale, viewport: {width: 1440, height: 950}});
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  const errors = [], reads = [];
  page.on('pageerror', e => errors.push(e.message));
  const pending = new Map();
  await ctx.route('**/*', async route => {
    const {origin, pathname, searchParams} = new URL(route.request().url());
    if (origin !== base.origin) return route.abort();
    const reply = json => route.fulfill({json});
    if (pathname === '/setup/status') return reply({ready: true});
    if (pathname === '/auth/session') return reply({authenticated: true, user: {id: 'admin', role: 'admin', username: 'admin'}});
    if (pathname === '/admin/api/state') return reply({accounts, models: [], keys: [], stats: {}, settings: {pool: {}}});
    if (pathname === '/admin/api/credits') {
      const ids = searchParams.getAll('id');
      if (searchParams.get('snapshot') === '1') {
        reads.push('snapshot');
        return reply({accounts: ids.map(id => ({
          ...balance(id, id === 'slow' ? 0 : 42), stale: true, observed_at: new Date().toISOString(),
        }))});
      }
      const [id] = ids;
      reads.push((searchParams.has('fresh') ? 'fresh:' : '') + ids.join(','));
      if (searchParams.has('fresh')) return reply({accounts: [balance(id, 99)]});
      const row = await new Promise(resolve => pending.set(id, resolve));
      return reply({accounts: [row]});
    }
    if (pathname === '/health' || pathname.startsWith('/admin/api/')) return reply({ok: true});
    return route.continue();
  });
  await page.goto(new URL('/#accounts', base).href);
  const quota = id => page.locator('#accounts tr[data-state]').filter({hasText: id}).locator('[data-column="quota"]');
  const slow = quota('slow'), fast = quota('fast');
  const zh = locale === 'zh-CN';
  await slow.getByText(zh ? '刚刚缓存，正在复核' : 'Cached just now. Refreshing…', {exact: true}).waitFor();
  assert.equal(await slow.locator('.quota-balance-number').innerText(), '0');
  assert.equal(await fast.locator('.quota-balance-number').innerText(), '42');
  assert.doesNotMatch(await slow.innerText(), /更新于|Updated at/);
  assert.deepEqual(reads.slice().sort(), ['fast', 'slow', 'snapshot']);
  pending.get('fast')(balance('fast', 75));
  await fast.getByText('75', {exact: true}).waitFor();
  assert.equal(await slow.locator('.quota-updated').count(), 1);
  pending.get('slow')({id: 'slow', ok: false, error: 'offline'});
  await slow.getByText(zh ? /刷新失败/ : /Refresh failed/).waitFor();
  assert.equal(await slow.locator('.quota-balance-number').innerText(), '0');
  assert.equal(await slow.locator('.quota-updated').count(), 0);
  await page.locator('#refreshCredits').click();
  for (const cell of [slow, fast]) await cell.getByText('99', {exact: true}).waitFor();
  assert.equal(await slow.locator('.quota-query-error').count(), 0);
  assert.deepEqual(reads.slice(3).sort(), ['fresh:fast', 'fresh:slow']);
  assert.deepEqual(errors, []);
  await ctx.close();
  console.log('PASS', locale, 'restored balances, independent rechecks, failure and forced refresh');
}

(async () => {
  const browser = await chromium.launch({channel: process.env.CODEARTS_TEST_BROWSER || 'chrome'});
  try {
    for (const locale of ['zh-CN', 'en-US']) await check(browser, locale);
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
