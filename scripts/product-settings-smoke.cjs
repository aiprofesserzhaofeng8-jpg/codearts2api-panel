const {openFieldMenu}=require('./select-popup-helper.cjs');
// Independent prompt/settings editors; synthetic API only, no upstream calls.
const {chromium}=require('playwright'),assert=require('node:assert/strict'),fs=require('node:fs');
(async()=>{const browser=await chromium.launch({headless:true,channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});try{
 for(const locale of ['zh-CN','en-US']){
 const context=await browser.newContext({locale,viewport:{width:1280,height:1000}}),page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
 const names=['codearts','workbuddy','trae','qoder','kiro','chatgpt','claude','teleagent'];
 let config={common:{prompt_mode:'custom',prompt_text:'COMMON',prompt_fallback:false,sanitize:false},platforms:Object.fromEntries(names.map(id=>[id,{prompt_mode:'passthrough',prompt_text:id.toUpperCase(),prompt_fallback:false,sanitize:false,overrides:id==='workbuddy'?{prompt_text:'',prompt_fallback:false,sanitize:false}:id==='chatgpt'?{}:null}]))};
 let savedSettings={request_timeout_sec:1800,request_timeout_unlimited:false,stream_idle_timeout_sec:300,stream_keepalive_sec:15};
 let fail=true,saves=0,previews=0;
 await context.route('**/setup/status',r=>r.fulfill({json:{ready:true,needs_setup:false}}));
 await context.route('**/auth/session',r=>r.fulfill({json:{authenticated:true,user:{id:'builtin:admin',username:'admin',role:'admin'}}}));
 await context.route('**/admin/api/**',route=>{
  const request=route.request(),path=new URL(request.url()).pathname;let result={ok:true};
  if(path.endsWith('/state'))result={accounts:[],groups:[],keys:[],models:[],settings:{pool:{},model_routing_revision:1,...savedSettings},stats:{}};
  if(path.endsWith('/settings')){if(request.method()==='POST'){savedSettings=request.postDataJSON();result={ok:true,settings:savedSettings};}else result={pool:{},model_routing_revision:1,...savedSettings};}
  if(path.endsWith('/prompts')){if(request.method()==='POST'){saves++;const body=request.postDataJSON();assert.deepEqual(body.expected,config);if(fail)return route.fulfill({status:409,json:{error:{message:'fixture conflict'}}});config=body.configuration;}result=config;}
  if(path.endsWith('/prompts/preview')){previews++;const b=request.postDataJSON();assert.equal(b.text,'EXTRA');assert.equal(b.mode,'append');const r=JSON.parse(b.request_json);if(b.protocol==='responses')r.instructions+='\n\n'+b.text;else if(b.protocol==='anthropic')r.system=[{type:'text',text:r.system},{type:'text',text:b.text}];else r.messages.splice(1,0,{role:'system',content:b.text});result={request:r,request_json:JSON.stringify(r,null,2)};}
  return route.fulfill({json:result});
 });
 await context.route('**/health',r=>r.fulfill({json:{accounts:0,ready:0,models:0}}));
 await page.goto(process.env.CODEARTS_TEST_BASE+'/#prompts');await page.locator('#promptText').waitFor();
 await page.getByRole('button',{name:'WorkBuddy',exact:true}).click();assert.equal(await page.locator('#promptMode').isDisabled(),true);assert.equal(await page.locator('#promptText').inputValue(),'');
 await page.getByRole('button',{name:'CodeArts',exact:true}).click();assert.equal(await page.locator('#promptMode').inputValue(),'passthrough');assert.equal(await page.locator('#promptText').inputValue(),'CODEARTS');
 await page.locator('.prompt-scope').first().click();await page.locator('#promptMode').selectOption('append');await page.locator('#promptText').fill('EXTRA');
 await page.locator('#nav-settings').click();
 const index=page.locator('.settings-index');
 const destination=index.getByRole('button',{name:locale==='zh-CN'?'平台搜索':'Platform search',exact:true});
 fs.mkdirSync('artifacts/settings',{recursive:true});
 for(const width of [1280,390]){
   await page.setViewportSize({width,height:840});
   if(width===390) await page.waitForFunction(()=>document.querySelector('#consoleSidebar').getBoundingClientRect().right<=0);
   await page.screenshot({animations:'disabled',path:`artifacts/settings/${locale}-${width}.png`});
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
   await destination.click();
   assert.equal(await page.evaluate(()=>document.activeElement.id),'platforms');
   assert.equal(new URL(page.url()).hash,'#settings');
   const scope=page.locator('#sWBSearchScope');
   const menu=await openFieldMenu(scope);
   await menu.getByRole('option',{selected:true}).waitFor();
   await page.keyboard.press('Escape');
   await menu.waitFor({state:'hidden'});
   await index.getByRole('button').first().click();
   await page.evaluate(()=>window.scrollTo(0,0));
 }
 await page.setViewportSize({width:1280,height:1000});
 assert.equal(await page.locator('#sTimeout').inputValue(),'1800');
 assert.equal(await page.locator('#sKeepalive').inputValue(),'15');
 await page.locator('#sUnlimited').check();
 await page.locator('#sIdle').fill('90');
 await page.locator('#sKeepalive').fill('0');
 const poolStrategy=page.locator('#sPoolStrategy');
 const selectIndicator=()=>poolStrategy.evaluate(select=>getComputedStyle(select).backgroundImage);
 assert.match(await selectIndicator(),/svg/);
 await poolStrategy.focus();
 assert.match(await selectIndicator(),/svg/,'focus keeps the select chevron');
 await poolStrategy.blur();
 assert.equal(await page.locator('#tab-settings textarea[id*="Prompt"]').count(),0);await page.locator('#sTASearch').check();await page.locator('#sMCSearch').check();await page.locator('#sTimeout').fill('111');await page.locator('#saveSettings').click();await page.locator('#settingsDirty').waitFor({state:'hidden'});assert.equal(savedSettings.request_timeout_unlimited,true);assert.equal(savedSettings.stream_keepalive_sec,0);assert.equal(savedSettings.stream_idle_timeout_sec,90);assert.equal(savedSettings.request_timeout_sec,111);assert.equal(savedSettings.common_prompt,undefined);assert.equal(savedSettings.codearts.prompt_mode,undefined);assert.equal(savedSettings.teleagent.search_enabled,true);assert.equal(savedSettings.mobileclaw.search_enabled,true);assert.equal(savedSettings.mobileclaw.search_backend,'native');assert.equal(savedSettings.mobileclaw.search_url,'');assert.equal(await page.locator('#sTASearch').isChecked(),true);assert.equal(await page.locator('#sMCSearch').isChecked(),true);fs.mkdirSync('artifacts',{recursive:true});await page.locator('#sTASearch').scrollIntoViewIfNeeded();await page.screenshot({path:'artifacts/native-search-settings-'+locale+'.png'});
 await index.locator('a[href="#prompts"]').click();assert.equal(await page.locator('#promptText').inputValue(),'EXTRA');
 for(const protocol of ['chat_completions','responses','anthropic']){await page.locator('#promptProtocol').selectOption(protocol);await page.locator('#previewPrompt').click();await page.waitForFunction(()=>document.querySelector('#promptOutput').value.includes('EXTRA'));assert.ok((await page.locator('#promptOutput').inputValue()).includes('Keep the client rules.'));}
 assert.equal(previews,3);assert.equal(saves,0);
 await page.locator('#savePrompts').click();await page.getByRole('alert').filter({hasText:'fixture conflict'}).waitFor();assert.equal(await page.locator('#promptText').inputValue(),'EXTRA');fail=false;await page.locator('#savePrompts').click();await page.waitForFunction(()=>document.querySelector('#savePrompts').disabled);assert.equal(saves,2);
 assert.equal(config.platforms.codearts.overrides,null);assert.deepEqual(config.platforms.workbuddy.overrides,{prompt_text:'',prompt_fallback:false,sanitize:false});
 await page.reload();await page.waitForFunction(()=>document.querySelector('#promptText')?.value==='EXTRA');
 fs.mkdirSync('artifacts/prompts',{recursive:true});
 for(const theme of ['light','dark']){await page.evaluate(t=>document.documentElement.dataset.theme=t,theme);await page.screenshot({path:`artifacts/prompts/${locale}-${theme}.png`,fullPage:true,animations:'disabled'});}
 await page.setViewportSize({width:360,height:800});await page.waitForFunction(()=>document.querySelector('#consoleSidebar').getBoundingClientRect().right<=0);assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);await page.screenshot({path:`artifacts/prompts/${locale}-mobile.png`,fullPage:true,animations:'disabled'});
 assert.deepEqual(errors,[]);await context.close();
 }console.log('PASS: prompts sidebar, independent save, draft retention, inheritance, failed-save retry, three protocol previews, zh/en and mobile.');
}finally{await browser.close()}})().catch(e=>{console.error(e);process.exitCode=1});
