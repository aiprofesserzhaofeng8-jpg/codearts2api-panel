// Real channel write + group grants in frontend_e2e's disposable gateway.
// Only the two calls that contact external providers are intercepted.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

(async () => {
  const base = process.env.CODEARTS_TEST_BASE;
  assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);
  const browser = await chromium.launch({ channel: process.env.CODEARTS_TEST_BROWSER || 'chrome' });
  try {
    const ctx = await browser.newContext({ locale: 'zh-CN', viewport: { width: 1340, height: 880 } });
    const login = await ctx.request.post(base + '/auth/login', {
      data: { username: 'admin', password: process.env.CODEARTS_TEST_ADMIN_PASSWORD },
    });
    assert.equal(login.status(), 200);
    const page = await ctx.newPage();
    const errors = [];
    page.on('pageerror', e => errors.push(e.name));
    page.setDefaultTimeout(7500);
    let previews = 0, tests = 0;
    await page.route('**/admin/api/channels/preview', route => {
      previews++;
      return route.fulfill({ json: { models: ['org/atlas', 'org/orbit'] } });
    });
    await page.route('**/admin/api/channels/test', route => {
      assert.equal(route.request().postDataJSON().confirm, true);
      tests++;
      return route.fulfill({ json: { duration_ms: 315 } });
    });
    const screenshot = async name => {
      if (process.env.CHANNEL_SCREENSHOTS) await page.screenshot({ path: process.env.CHANNEL_SCREENSHOTS + '/' + name + '.png' });
    };
    await page.goto(base + '/#channels');
    const area = page.locator('#tab-channels');
    const add = area.getByRole('button', { name: '添加渠道' });
    const form = area.locator('dialog.channel-setup');
    async function enter(name) {
      await add.click();
      await form.getByLabel('渠道名称').fill(name);
      await form.getByLabel('API 密钥').fill('only-a-fixture');
      await form.getByLabel('API 地址').fill('https://example.invalid/v1');
      await form.getByLabel(/我已核对/).check();
    }
    await add.waitFor();
    await screenshot('empty');
    await enter('研发服务');
    await form.getByRole('button', {name:'获取模型'}).click();
    await form.getByRole('button', {name:'org/atlas'}).click();
    await form.getByLabel('公开名 org/atlas').fill('team-chat');
    if (await form.getByText('新建分组', { exact:true }).count()) await form.getByText('新建分组', { exact:true }).click();
    await form.getByLabel('分组名称').fill('研发组');
    assert.ok(await form.locator('.mode label').evaluateAll(nodes => nodes.every(n => n.offsetHeight < 30)));
    const notice = form.getByText(/所选分组可查看/);
    const noticeBox = await notice.boundingBox();
    const footerBox = await form.locator('footer').boundingBox();
    assert.ok(noticeBox.y + noticeBox.height <= footerBox.y);
    await screenshot('setup');
    await form.getByText('保存并授权').click();
    const first = area.locator('article').filter({hasText:'研发服务'});
    await first.getByText(/研发组/).waitFor();
    await first.locator('summary').click();
    await first.getByText('team-chat').waitFor();
    await first.getByText('测试对话').click();
    assert.equal(tests,0);
    await area.getByText('发送测试').click();
    await area.getByText(/315 ms/).waitFor();
    await screenshot('probe');
    await area.getByRole('button', {name:'关闭',exact:true}).last().click();
    await enter('文档服务');
    await form.getByText('添加密钥',{exact:false}).click();
    await form.getByLabel('API 密钥 2').fill('second-fixture');
    await form.getByLabel('手动填写型号').fill('docs-v1,docs-v2');
    await form.getByRole('button',{name:'添加',exact:true}).click();
    await form.getByLabel('研发组').check();
    await page.setViewportSize({width:390,height:844});
    await form.getByLabel('研发组').scrollIntoViewIfNeeded();
    assert.ok(await form.locator('.mode label').evaluateAll(nodes => nodes.length===2 && nodes.every(n => n.offsetHeight < 30)));
    await screenshot('mobile');
    assert.equal(await form.evaluate(el => el.scrollWidth <= el.clientWidth), true);
    await form.getByText('保存并授权').click();
    const second = area.locator('article').filter({hasText:'文档服务 · 01'});
    await area.locator('article').filter({hasText:'文档服务 · 02'}).waitFor();
    await second.getByText(/研发组/).waitFor();
    await page.setViewportSize({width:1340,height:880});
    await second.getByText('调度', {exact:true}).click();
    const routing = area.getByRole('dialog',{name:'渠道调度'});
    await routing.getByLabel('优先级').fill('-1');
    await routing.getByLabel('权重').fill('3');
    await screenshot('routing');
    await routing.getByText('保存',{exact:true}).click();
    await second.getByText('优先级 -1 · 权重 3').waitFor();
    await screenshot('channels');
    await second.getByText('更换密钥').click();
    const keyDialog = page.locator('dialog.channel');
    await keyDialog.getByLabel('新 API 密钥').fill('rotated-fixture');
    await keyDialog.getByLabel(/我已核对/).check();
    await keyDialog.getByLabel(/跳过目录检查/).check();
    await keyDialog.getByText('直接更换密钥', {exact:true}).click();
    await keyDialog.waitFor({state:'hidden'});
    await second.getByText('停用', {exact:true}).click();
    await second.getByText('已停用').waitFor();
    assert.equal(await second.getByText('测试对话').isDisabled(), true);
    await page.reload();
    await second.getByText('已停用').waitFor();
    await second.getByText('优先级 -1 · 权重 3').waitFor();
    await area.getByLabel('搜索渠道').fill('team-chat');
    assert.equal(await area.locator('article').count(),1);
    await page.locator('#nav-accounts').click();
    await page.locator('#addAccount').click();
    await page.locator('#addCustomChannel').waitFor();
    assert.equal(previews,1);
    assert.equal(tests,1);
    assert.deepEqual(errors,[]);
    console.log('PASS channel setup, grants, manual models, probe confirmation, routing, toggle, reload, old account entry');
  } finally { await browser.close(); }
})().catch(err => { console.error(err); process.exitCode=1; });
