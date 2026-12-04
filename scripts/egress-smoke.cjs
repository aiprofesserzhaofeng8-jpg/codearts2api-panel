const {openFieldMenu}=require('./select-popup-helper.cjs');
// Real admin CRUD and account binding against the isolated frontend_e2e gateway.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
(async () => {
  const browser = await chromium.launch({ channel: process.env.CODEARTS_TEST_BROWSER || 'chrome' });
  try {
    const base = process.env.CODEARTS_TEST_BASE,
      ctx = await browser.newContext({ locale: 'zh-CN', viewport: { width: 1280, height: 820 } });
    const http = ctx.request;
    assert.equal(
      (
        await http.post(base + '/auth/login', {
          data: { username: 'admin', password: process.env.CODEARTS_TEST_ADMIN_PASSWORD },
        })
      ).status(),
      200,
    );
    const added = await http.post(base + '/admin/api/accounts', {
      data: {
        action: 'manual',
        name: 'Egress fixture',
        access_key: 'egress-fixture',
        secret_key: 'test-only',
        credential_kind: 'aksk',
      },
    });
    assert.equal(added.status(), 200);
    const { id } = await added.json();
    const page = await ctx.newPage();
    await page.goto(base + '/#proxies');
    const area = page.locator('#egressProxies'),
      row = area.locator('tbody tr').filter({ hasText: 'Local edge' });
    const dialog = area.locator('dialog').first();
    await area.getByRole('button', { name: '创建代理', exact: true }).first().click();
    await dialog.getByLabel('名称').fill('Local edge');
    await dialog.getByLabel('主机').fill('127.0.0.1');
    await dialog.getByLabel('端口').fill('1');
    await dialog.getByLabel('用户名', { exact: true }).fill('demo');
    await dialog.getByLabel('密码', { exact: true }).fill('test-fixture-only');
    await dialog.getByRole('button', { name: '保存' }).click();
    await row.waitFor();
    await row.getByRole('button', { name: '显示密码' }).click();
    await row.getByText('test-fixture-only').waitFor();
    await row.getByRole('button', { name: '隐藏密码' }).click();
    await area.getByRole('button', { name: '导出', exact: true }).click();
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      dialog.getByRole('button', { name: '导出', exact: true }).click(),
    ]);
    const file = await download.path();
    const bundle = JSON.parse(fs.readFileSync(file, 'utf8'));
    assert.equal(bundle.proxies[0].password, 'test-fixture-only');
    await area.getByRole('button', { name: '导入', exact: true }).click();
    await dialog
      .locator('input[type=file]')
      .setInputFiles({ name: 'proxies.json', mimeType: 'application/json', buffer: fs.readFileSync(file) });
    await dialog.getByRole('button', { name: '导入', exact: true }).click();
    await area.getByText(/已跳过 1/).waitFor();
    await row.getByRole('button', { name: '质检', exact: true }).click();
    await dialog.getByText('IP', { exact: true }).waitFor();
    await dialog.getByRole('button', { name: '关闭' }).click();
    await row.getByRole('button', { name: '测试', exact: true }).click();
    await row.getByText(/测试失败/).waitFor();
    const change = async (selectProxy) => {
      await page.goto(base + '/#accounts');
      await page.waitForLoadState('networkidle');
      const account = page.locator('#accounts tr[data-account-id="' + id + '"]');
      await account.getByRole('button', { name: /更多/ }).click();
      await page.locator('#accountActionMenu').getByRole('button', { name: '出站代理', exact: true }).click();
      const picker = page.locator('dialog[aria-labelledby="account-proxy-title"]');
      await picker.waitFor();
      await picker.locator('option').filter({ hasText: 'Local edge' }).waitFor({ state: 'attached' });
      const select = picker.locator('select');
      if (selectProxy) {
        assert.equal(await select.inputValue(), '');
        await picker.getByText('Egress fixture', {exact:true}).waitFor();
        fs.mkdirSync('artifacts/egress', {recursive:true});
        await picker.screenshot({path:'artifacts/egress/account-proxy-dialog.png'});
        await select.selectOption({ label: 'Local edge · HTTP' });
        await picker.getByText('http://127.0.0.1:1', {exact:true}).waitFor();
      } else {
        assert.notEqual(await select.inputValue(), '');
        await select.selectOption('');
      }
      await picker.getByRole('button', { name: '保存' }).click();
      await picker.waitFor({ state: 'hidden' });
      await page.goto(base + '/#proxies');
      await row.waitFor();
    };
    await area.getByRole('button', { name: '创建代理', exact: true }).click();
    await dialog.getByRole('button', { name: '批量添加' }).click();
    await dialog.locator('textarea').fill('socks5://127.0.0.1:1081\nsocks5://127.0.0.1:1081\nnot-a-proxy');
    await dialog.getByText(/有效 1 · 重复 1 · 无效 1/).waitFor();
    await dialog.getByRole('button', { name: '导入', exact: true }).click();
    const batchRow = area.locator('tbody tr').filter({ hasText: '127.0.0.1:1081' });
    await batchRow.waitFor();
    const protocolFilter=area.getByLabel('筛选协议');await (await openFieldMenu(protocolFilter)).getByRole('option',{name:await protocolFilter.locator('option[value=socks5]').textContent(),exact:true}).click();
    assert.equal(await row.count(), 0);
    await batchRow.getByRole('checkbox').check();
    await area.getByRole('button', { name: '批量删除' }).click();
    await dialog.getByRole('button', { name: '删除', exact: true }).click();
    await batchRow.waitFor({ state: 'detached' });
    await area.getByLabel('筛选协议').selectOption('');
    await change(true);
    await row.getByRole('button', { name: /关联账号.*1/ }).click();
    await area.locator('dialog[open]').getByText('Egress fixture').waitFor();
    await area.getByRole('button', { name: '关闭' }).click();
    fs.mkdirSync('artifacts/egress', { recursive: true });
    await page.screenshot({ path: 'artifacts/egress/proxies.png' });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await row.getByRole('button', { name: '编辑', exact: true }).click();
    await dialog.getByLabel('到期策略').selectOption('direct');
    await dialog.screenshot({ path: 'artifacts/egress/edit-proxy.png' });
    await dialog.getByRole('button', { name: '保存' }).click();
    await dialog.waitFor({ state: 'hidden' });
    await change(false);
    await row.getByRole('button', { name: '删除' }).click();
    await dialog.getByRole('button', { name: '删除', exact: true }).click();
    await row.waitFor({ state: 'detached' });
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
