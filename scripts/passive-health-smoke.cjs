// Run against TestPassiveHealthBrowser's isolated application and retained B1 data.
const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const base=process.env.CODEARTS_TEST_BASE;
 assert.ok(base.startsWith('http://127.0.0.1:'));
 const browser=await chromium.launch({headless:true,channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});
 try {
  const ctx=await browser.newContext({locale:'zh-CN',reducedMotion:'reduce',viewport:{width:1440,height:1000}});
  const login=await ctx.request.post(base+'/auth/login',{data:{username:'admin',password:process.env.CODEARTS_TEST_ADMIN_PASSWORD}});
  assert.equal(login.status(),200);
  const page=await ctx.newPage();
  const issues=[];page.on('pageerror',e=>issues.push(e.message));
  await page.goto(base+'/#logs');
  const panel=page.locator('.passive-health');
  const visible=t=>panel.getByText(t,{exact:true}).first().waitFor();
  await visible('60% (3/5)');await visible('50% (2/4)');
  const metrics=()=>panel.locator('dd').allTextContents();
  assert.deepEqual(await metrics(),['5','60% (3/5)','50% (2/4)','5','1','1']);
  for(const text of ['100 ms','400 ms','500 ms','1200 ms','33.3% (1/3)','100% (2/2)']) await visible(text);
  const out='artifacts/passive-health';fs.mkdirSync(out,{recursive:true});
  await page.screenshot({path:out+'/logs.png',animations:'disabled'});
  const group=panel.getByLabel('账号分组');
  await group.selectOption({label:'G1'});await visible('50% (1/2)');
  assert.deepEqual(await metrics(),['2','100% (2/2)','50% (1/2)','3','1','0']);
  await group.selectOption('@unknown');await visible('0% (0/1)');
  await group.selectOption('');await visible('60% (3/5)');
  const window=panel.getByLabel('统计时间范围');
  await window.selectOption('1');await visible('暂无来源样本');
  assert.deepEqual(await metrics(),['0','—','—','0','0','0']);
  await window.selectOption('168');await panel.getByText('样本已被保留上限截断',{exact:false}).waitFor();
  const original=await metrics();
  await panel.getByLabel('下一页').click();assert.deepEqual(await metrics(),original);
  await panel.getByRole('button',{name:'刷新'}).click();await panel.getByRole('cell',{name:'A/cn/shared',exact:true}).waitFor();
  assert.deepEqual(await metrics(),original);
  await panel.getByRole('combobox',{name:'上游',exact:true}).selectOption('B');
  assert.equal(await panel.locator('table').last().locator('tbody tr').count(),1);
  assert.deepEqual(await metrics(),original);
  assert.deepEqual(issues,[]);
 } finally {await browser.close();}
})().catch(err=>{console.error(err);process.exitCode=1;});
