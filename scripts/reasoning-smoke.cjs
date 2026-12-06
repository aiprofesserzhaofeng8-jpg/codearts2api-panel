const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { mock, fixture } = require('./frontend-fixture.cjs');
(async () => {
 const browser = await chromium.launch({headless:true,channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});
 try {
  const context=await browser.newContext({locale:'zh-CN',viewport:{width:1400,height:1000}}), page=await context.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  const id='teleagent/cn/chat-flash',unknown='trae/cn/glm-5.3',native='deepseek-v4.1-flash',buddy='workbuddy/cn/deepseek-v4.1-flash';
  const p={context_window:32768,max_output_tokens:4096,reserve_tokens:8192,keep_recent_tokens:4096,trigger_tokens:24000,summary_max_tokens:4096,summary_enabled:false,summary_retry:false,disable_summary_thinking:false,source:'fixture'};
  const capability={output:'supported',controls:{chat_completions:{status:'supported',effort_levels:['low','high','max'],disable:'unsupported',adaptive:'unsupported',evidence:{kind:'live_parameter_validation',checked_at:'2026-11-27',adapter_revision:'chat-effort-v1',reference:'fixture'}}}};
  const nativeCap=structuredClone(capability);Object.assign(nativeCap.controls.chat_completions,{effort_levels:['low','medium','high','xhigh','max'],disable:'supported'});
  const buddyCap=structuredClone(nativeCap);buddyCap.controls.chat_completions.disable_effort='none';
  const declared='trae/cn/minimax-m4';
  const quick='awsquick/global/fast', quickID='um_'+'2'.repeat(32);
 const quickCap=structuredClone(nativeCap);quickCap.controls.chat_completions.effort_levels=['low','medium','high'];
 let quickDetail={model:{id:quickID,name:'awsquick-fast',enabled:true,revision:1,sources:[{id:quick,enabled:true}]},client_policy:null,source_status:[],references:[],routing_revision:1};
 let saved, sharedSaved, revision=1;
  await mock(context,{onRequest:async(route,url,request)=>{
   if(url.pathname.endsWith('/state')){const data=fixture();data.settings.model_routing_revision=revision;data.models=[{id:quick,name:'AWS Quick Fast',provider:'awsquick',scope:'global',source:'upstream'}, {id,name:id,provider:'teleagent',scope:'cn',context:32768,max_output:4096,source:'upstream'}, {id:unknown,name:unknown,provider:'trae',scope:'cn',source:'upstream'}, {id:native,name:native,provider:'codearts',scope:'',context:32768,max_output:4096,source:'upstream'}, {id:buddy,name:buddy,provider:'workbuddy',scope:'cn',context:32768,max_output:4096,source:'upstream'}];await route.fulfill({json:data});return true;}
   if(url.pathname.endsWith('/unified-models') && request.method()==='POST'){sharedSaved=request.postDataJSON();assert.deepEqual(sharedSaved.client_policy.reasoning_policy,{mode:'validated',default_effort:'medium'});await route.fulfill({json:{model:{id:'um_'+'1'.repeat(32),name:sharedSaved.name,revision:1,enabled:true,sources:sharedSaved.sources},routing_revision:++revision}});return true;}
   if(url.pathname.endsWith('/unified-models') && request.method()==='GET'){
    await route.fulfill({json:{models:[quickDetail.model],next_after:'',routing_revision:revision}});return true;
   }
   if(url.pathname.endsWith('/unified-models/'+quickID)){
    if(request.method()==='PUT'){
     const body=request.postDataJSON();
     assert.equal(body.expected_revision,quickDetail.model.revision);
     quickDetail={...quickDetail,client_policy:body.client_policy,model:{...quickDetail.model,revision:quickDetail.model.revision+1},routing_revision:++revision};
    }
    await route.fulfill({json:{...quickDetail,routing_revision:revision}});return true;
   }
   if(url.pathname.endsWith('/model-policies')){if(request.method()==='POST'){saved=request.postDataJSON();assert.equal(saved.model,id);assert.deepEqual(saved.policy.reasoning_policy,{mode:'validated',default_effort:'high'});revision++;}await route.fulfill({json:{ok:true,policies:{[declared]:p,[id]:saved?.policy||p,[unknown]:p,[native]:p,[buddy]:p},reasoning_capabilities:{[declared]:{controls:{chat_completions:{status:'declared',effort_levels:['low','medium','high'],evidence:{kind:'admin_declared',checked_at:'2026-12-06'}}}},[quick]:quickCap,[id]:capability,[native]:nativeCap,[buddy]:buddyCap},routing_revision:revision}});return true;}
  }});
  await page.goto(process.env.CODEARTS_TEST_BASE+'/#models');await page.locator('#nav-models').click();
  const row=page.locator('#modelPolicies tr').filter({hasText:id});await row.getByRole('button',{name:'编辑',exact:true}).click();
  await page.locator('#policyDialog').waitFor({state:'visible'});
  assert.match(await page.locator('#policyReasoningEvidence').innerText(),/low \/ high \/ max.*2026-11-27/);
  assert.equal(await page.locator('#policyReasoningDefault').isDisabled(),true);
  await page.locator('#policyReasoningMode').selectOption('validated');await page.locator('#policyReasoningDefault').selectOption('high');
  assert.deepEqual(await page.locator('#policyReasoningDefault option').evaluateAll(opts=>opts.map(o=>o.value)),['','low','high','max']);
  fs.mkdirSync('artifacts/reasoning-control',{recursive:true});
  await page.screenshot({path:'artifacts/reasoning-control/raw-policy-desktop.png',fullPage:true});
  await page.locator('#policySave').click();await page.locator('#policyDialog').waitFor({state:'hidden'});assert.ok(saved);
  await page.locator('#modelPolicies tr').filter({hasText:unknown}).getByRole('button',{name:'编辑',exact:true}).click();
  assert.equal(await page.locator('#policyReasoningMode option[value=validated]').isDisabled(),true);
  assert.match(await page.locator('#policyReasoningEvidence').innerText(),/待验证/);
  await page.setViewportSize({width:390,height:844});
  await page.screenshot({path:'artifacts/reasoning-control/raw-policy-mobile.png',fullPage:true});
  await page.locator('#policyCancel').click();
  await page.setViewportSize({width:1400,height:1000});
  await page.locator('#modelPolicies tr').filter({hasText:declared}).getByRole('button',{name:'编辑',exact:true}).click();
  assert.match(await page.locator('#policyReasoningEvidence').innerText(),/上游声明，未验证.*low \/ medium \/ high/);
  assert.equal(await page.locator('#policyReasoningMode option[value=validated]').isDisabled(),true);
  await page.locator('#policyDialog').screenshot({path:'artifacts/reasoning-control/declared-m4.png'});
  await page.locator('#policyCancel').click();
  for(const [model,message] of [[native,/仅原生字段支持关闭/],[buddy,/支持关闭/]]) {
   await page.locator('#modelPolicies tr').filter({has:page.getByText(model,{exact:true})}).getByRole('button',{name:'编辑',exact:true}).click();
   assert.match(await page.locator('#policyReasoningEvidence').innerText(),message);
   assert.deepEqual(await page.locator('#policyReasoningDefault option').evaluateAll(opts=>opts.map(o=>o.value)),['','low','medium','high','xhigh','max']);
   fs.mkdirSync('artifacts/reasoning-r4',{recursive:true});await page.screenshot({path:'artifacts/reasoning-r4/'+(model===native?'native':'workbuddy')+'-policy.png',fullPage:true});
   await page.locator('#policyCancel').click();
  }
  await page.locator('#addUnifiedModel').click();
  await page.locator('#unifiedModelName').fill('reasoning-ui-fixture');
  await page.locator('#unifiedSourceSelect').selectOption(id);await page.locator('#unifiedSourceSelect').selectOption(unknown);await page.locator('#unifiedSourceSelect').selectOption(buddy);
  await page.locator('#unifiedModelDialog .model-policy > summary').click();await page.locator('#unifiedPolicyEnabled').check();
  for(const field of ['context_window','max_output_tokens','reserve_tokens','keep_recent_tokens','trigger_tokens','summary_max_tokens'])await page.locator('#unifiedPolicy-'+field).fill(String(p[field]));
  await page.locator('#unifiedReasoningMode').selectOption('validated');await page.locator('#unifiedReasoningDefault').selectOption('medium');
  assert.match(await page.locator('#unifiedReasoningDefault option[value=medium]').innerText(),/1.*个兼容来源/);
  await page.locator('#unifiedModelDialog .reasoning-evidence > summary').click();
  assert.match(await page.locator('#unifiedModelDialog p.muted').filter({hasText:id}).innerText(),/此默认档位将排除此来源/);
  assert.match(await page.locator('#unifiedModelDialog').innerText(),/此默认档位将排除此来源/);
  await page.locator('#unifiedReasoningMode').scrollIntoViewIfNeeded();
  await page.screenshot({path:'artifacts/reasoning-r4/shared-policy.png',fullPage:false});
  await page.locator('#unifiedModelSave').click();await page.locator('#unifiedModelDialog').waitFor({state:'hidden'});assert.ok(sharedSaved);
  const editQuick=async()=>{
   await page.locator('#unifiedModels tr').filter({hasText:'awsquick-fast'}).getByRole('button',{name:'编辑'}).click();
   await page.locator('#unifiedModelDialog').waitFor({state:'visible'});
   const details=page.locator('#unifiedModelDialog details.model-policy');
   if(!await details.evaluate(el=>el.open)) await details.locator('summary').click();
  };
  await editQuick();
  assert.equal(await page.locator('#unifiedPolicyEnabled').isChecked(),false);
  assert.equal(await page.locator('#unifiedPolicy-context_window').count(),0);
  await page.locator('#unifiedReasoningMode').selectOption('validated');
  await page.locator('#unifiedReasoningDefault').selectOption('medium');
  await page.locator('#unifiedModelSave').click();await page.locator('#unifiedModelDialog').waitFor({state:'hidden'});
  assert.deepEqual(quickDetail.client_policy,{inherit_limits:true,reasoning_policy:{mode:'validated',default_effort:'medium'}});
  await editQuick();
  assert.equal(await page.locator('#unifiedReasoningDefault').inputValue(),'medium');
  assert.equal(await page.locator('#unifiedPolicyEnabled').isChecked(),false);
  await page.locator('#unifiedModelDialog').screenshot({path:'artifacts/reasoning-control/quick-inherited.png'});
  await page.locator('#unifiedReasoningDefault').selectOption('');
  await page.locator('#unifiedModelSave').click();await page.locator('#unifiedModelDialog').waitFor({state:'hidden'});
  assert.deepEqual(quickDetail.client_policy,{inherit_limits:true,reasoning_policy:{mode:'validated',default_effort:''}});
  assert.deepEqual(errors,[]);console.log('PASS raw/shared reasoning policy controls, exact options, defaults, excluded source preview, desktop/mobile');
 } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
