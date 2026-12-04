const {selectUpstream}=require('./account-onboarding-helpers.cjs');
const {installPromptFixture,checkPromptOverride}=require('./prompt-smoke-helpers.cjs');
const {selectPlatform}=require('./account-onboarding-helpers.cjs');
// Isolated TeleAgent UI acceptance; no account credentials or provider calls.
const {chromium}=require('playwright'),assert=require('node:assert/strict'),fs=require('node:fs');
(async()=>{const browser=await chromium.launch({headless:true,channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});try{for(const locale of ['zh-CN','en-US']){
 const ctx=await browser.newContext({locale,viewport:{width:1440,height:1000}}),page=await ctx.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));let accounts=[],imports=0,starts=0,saved,fail=true;
 const settings={pool:{},common_prompt:{prompt_mode:'passthrough',prompt_text:'COMMON FIXTURE',prompt_fallback:false,sanitize:false},teleagent:{prompt_mode:'passthrough',prompt_overrides:{},search_enabled:false}};
 await ctx.route('**/auth/session',r=>r.fulfill({json:{authenticated:true,user:{id:'builtin:admin',username:'admin',role:'admin'}}}));
 await ctx.route('**/admin/api/**',r=>{const req=r.request(),path=new URL(req.url()).pathname;let out={ok:true};
  if(path.endsWith('/state'))out={accounts,keys:[],models:[],settings,stats:{}};
  if(path.endsWith('/provider-login')){starts++;throw new Error('TeleAgent import attempted browser login');}
  if(path.endsWith('/provider-import')){imports++;const b=req.postDataJSON();assert.equal(b.provider,'teleagent');assert.equal(b.credentials.device_id,'fixture-device');assert.equal(b.credentials.api_key,'sk-authorized-fixture');if(fail){fail=false;return r.fulfill({status:400,json:{error:{message:'TeleAgent identity fixture denied'}}});}accounts=[{id:'teleagent-fixture',name:'TeleAgent fixture',provider:'teleagent',scope:'cn',enabled:true,status:'ok',source:'session',expires_at:2000000000}];}
  if(path.endsWith('/credits'))out={accounts:accounts.map(a=>({id:a.id,ok:true,credit:{kind:'credits',available:true,unit:'credits',windows:[{id:'balance',name:'积分余额',unit:'credits',remaining:73.25}]}}))};
  if(path.endsWith('/usage'))out={page:1,pages:1,total:0,retained:0,retention_limit:100000,stats:{},logs:[]};
  if(path.endsWith('/settings')&&req.method()==='GET')out=settings;
  if(path.endsWith('/settings')&&req.method()==='POST')saved=req.postDataJSON();return r.fulfill({json:out});
 });
 const getPrompts = await installPromptFixture(ctx, settings);
    await ctx.route('**/health',r=>r.fulfill({json:{accounts:accounts.length,ready:accounts.length,models:5}}));
 await page.goto((process.env.CODEARTS_TEST_BASE||'http://127.0.0.1:10088')+'/#accounts');
 await page.locator('#addAccount').click();await selectPlatform(page,'teleagent');assert.equal(await page.locator('#accountMethodBrowser').isDisabled(),false);assert.equal(await page.locator('#accountMethodBrowser').isVisible(),true);await page.locator('#accountMethodImport').click();await page.locator('#accountCreateNext').click();assert.equal(await page.locator('#providerBrowserFields').isVisible(),false);assert.ok((await page.locator('#providerImportHint').textContent()).includes('install_id'));
 const credentials={token:'fixture.token.signature',api_key:'sk-authorized-fixture',device_id:'fixture-device',install_id:'fixture-install',app_version:'2.7.1'};await page.locator('#providerImportJSON').fill(JSON.stringify(credentials));await page.locator('#providerImport').click();await page.locator('#providerLoginError').getByText('TeleAgent identity fixture denied',{exact:true}).waitFor();assert.equal(accounts.length,0);
 await page.locator('#providerImport').click();await page.locator('#addAccountDialog').waitFor({state:'hidden'});assert.equal(await page.locator('#providerImportJSON').inputValue(),'');await selectUpstream(page, 'accountProvider', 'teleagent');const row=page.locator('#accounts tr[data-state]');await row.locator('[data-quota-window="balance"]').waitFor();assert.equal(await row.count(),1);assert.ok((await row.textContent()).includes('73.25 Credits'));assert.ok((await row.textContent()).includes('TeleAgent'));assert.ok(!(await row.textContent()).includes('Huawei'));
 await page.locator('#nav-overview').click();await Promise.all([page.waitForResponse(r=>r.url().includes('/usage?')&&r.url().includes('provider=teleagent')),selectUpstream(page, 'usageProvider', 'teleagent')]);
 await checkPromptOverride(page,getPrompts,'teleagent','TELEAGENT CUSTOM');
    await page.locator('#nav-accounts').click();await page.locator('#addAccount').click();await selectPlatform(page,'teleagent');await page.setViewportSize({width:390,height:844});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);fs.mkdirSync('artifacts',{recursive:true});await page.screenshot({path:'artifacts/teleagent-'+locale+'-mobile.png'});await page.locator('#chatgptLogin').click();assert.equal(await page.locator('#accountMethodBrowser').isDisabled(),false);assert.equal(await page.locator('#accountMethodBrowser').isVisible(),true);assert.equal(starts,0);assert.equal(imports,2);assert.deepEqual(errors,[]);await ctx.close();
}console.log('PASS: TeleAgent explicit import entry, denied identity, explicit save, secret clearing, Credits, filters, prompt inheritance, English/Chinese and mobile.');}finally{await browser.close();}})().catch(e=>{console.error(e.stack);process.exitCode=1;});
