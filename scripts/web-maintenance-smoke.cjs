// Exercise version controls and reconnect against an isolated panel with fixture release metadata.
const {chromium} = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
(async () => {
 const browser=await chromium.launch({channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});
 try {
  const ctx=await browser.newContext({locale:'zh-CN',viewport:{width:1150,height:790}});
  const base=process.env.CODEARTS_TEST_BASE;
  assert.equal((await ctx.request.post(base+'/auth/login',{data:{username:'admin',password:process.env.CODEARTS_TEST_ADMIN_PASSWORD}})).status(),200);
  const page=await ctx.newPage();
  let phase='idle',boot='first',current='v1.0.0',target='';
  let limited=false;
  const actions=[];
  await page.route('**/admin/api/version**',async route=>{
   const req=route.request(),path=new URL(req.url()).pathname;
   if(limited && path.endsWith('/rollback-versions'))return route.fulfill({status:503,json:{error:'unavailable'}});
   if(limited)return route.fulfill({json:{instance:boot,current,state:'limited',message:'GitHub 拒绝或限制了更新检查，请稍后重试；服务器可配置 GITHUB_TOKEN 提高查询额度',maintenance:{phase:'idle'}}});
   if(path.endsWith('/rollback-versions'))return route.fulfill({json:{versions:['v0.9.3','v0.9.2','v0.9.1'].map(version=>({version,published_at:'2026-11-24T10:00:00Z'}))}});
   if(req.method()==='POST'){
    target=req.postDataJSON().target;actions.push([path,target]);
    phase=path.endsWith('/restart')?'restarting':'preparing';
    return route.fulfill({json:{phase,target}});
   }
   return route.fulfill({json:{instance:boot,current,latest:'v1.1.0',state:req.url().includes('?')?(current==='v1.1.0'?'current':'available'):'unchecked',
     message:'有新版本',url:'',maintenance:{phase,target}}});
  });
  await page.route('**/health',r=>r.fulfill({json:{status:'ok'},headers:{'X-Panel-Instance':boot,'X-Panel-Version':current}}));
  await page.goto(base+'/#settings');
  // Sample the running transitions, including reversals, rather than just checking the two end states.
  const rail=page.locator('#consoleSidebar'), toggleRail=page.locator('.console-collapse');
  for (const target of [76,240]) {
    const from=(await rail.boundingBox()).width;
    await toggleRail.click();
    await page.waitForFunction(([from,to])=>{
      const w=document.querySelector('#consoleSidebar').getBoundingClientRect().width;
      return w>Math.min(from,to)+1 && w<Math.max(from,to)-1;
    },[from,target]);
    await page.waitForFunction(w=>Math.abs(document.querySelector('#consoleSidebar').getBoundingClientRect().width-w)<0.1,target);
  }
  assert.equal(await page.locator('#settingsVersion').count(),0);
  await page.getByRole('button',{name:'当前版本 v1.0.0'}).click();
  const section=page.locator('#version-popover');
  await section.getByText('有新版本可用！').waitFor();
  assert.equal(await section.getByRole('button',{name:'立即重启'}).count(),0);
  fs.mkdirSync('artifacts/web-maintenance',{recursive:true});
  await section.screenshot({path:'artifacts/web-maintenance/available.png',animations:'disabled'});
  await section.getByRole('button',{name:'立即更新'}).click();
  await section.getByText(/正在下载并校验/).waitFor();
  phase='ready';
  await section.getByText('请重启服务以应用更新').waitFor();
  fs.mkdirSync('artifacts/web-maintenance',{recursive:true});
  await section.screenshot({path:'artifacts/web-maintenance/ready.png',animations:'disabled'});
  await section.getByRole('button',{name:'立即重启'}).click();
  await section.getByText(/正在重启/).waitFor();
  boot='second';current='v1.1.0';phase='done';
  await page.getByRole('button',{name:'当前版本 v1.1.0'}).click();
  const popover=page.locator('#version-popover');await popover.getByText('已是最新版本').waitFor();
  assert.equal(await popover.getByRole('button',{name:'立即重启'}).count(),0);
  await popover.getByRole('button',{name:'版本回退'}).click();
  await popover.getByRole('radio',{name:/v0.9.2/}).waitFor();
  await popover.screenshot({path:'artifacts/web-maintenance/current.png',animations:'disabled'});
  await popover.getByRole('radio',{name:/v0.9.2/}).check();
  const disclosure=popover.getByRole('button',{name:'版本回退'});
  const fold=popover.locator('#version-history');
  await disclosure.click();
  await page.waitForFunction(()=>{const opacity=Number(getComputedStyle(document.querySelector('#version-history')).opacity);return opacity>0 && opacity<1;});
  assert.ok(await fold.evaluate(el=>el.inert));
  await disclosure.press('Enter');
  await page.waitForFunction(()=>getComputedStyle(document.querySelector('#version-history')).opacity==='1');
  assert.ok(await popover.getByRole('radio',{name:/v0.9.2/}).isChecked());
  await popover.screenshot({path:'artifacts/web-maintenance/rollback.png'});
  await popover.getByRole('button',{name:'Docker',exact:true}).click();
  assert.match(await popover.locator('pre').innerText(),/docker_rollback.py v0.9.2/);
  await popover.getByRole('button',{name:/回退到 v0.9.2/}).click();
  await popover.getByText(/正在下载并校验/).waitFor();
  assert.deepEqual(actions.pop(),['/admin/api/version/rollback','v0.9.2']);
  assert.deepEqual(actions,[['/admin/api/version/update','v1.1.0'],['/admin/api/version/restart','v1.1.0']]);
  current='v0.5.2-local.20261130154445'; limited=true;
  await page.reload();
  const badge=page.locator('#consoleSidebar .brand').getByRole('button',{name:'当前版本 '+current});
  await badge.click();
  assert.equal(await badge.innerText(),'v0.5.2');
  assert.equal(await popover.locator('.v-number b').innerText(),'v0.5.2');
  await popover.getByText('GitHub 暂时限制了更新检查').waitFor();
  await popover.getByRole('button',{name:'版本回退'}).click();
  await popover.getByRole('alert').waitFor();
  await page.waitForFunction(()=>getComputedStyle(document.querySelector('#version-popover')).transform==='none');
  const anchor=await badge.boundingBox(),panel=await popover.boundingBox();
  assert.equal(panel.x,anchor.x);
  assert.equal(panel.y,anchor.y+anchor.height+8);
  await page.screenshot({path:'artifacts/web-maintenance/sidebar-version.png'});
  await page.setViewportSize({width:360,height:740});
  await page.getByRole('button',{name:'打开导航'}).click();
  await badge.click();
  await popover.getByRole('button',{name:'版本回退'}).click();
  await popover.getByRole('alert').waitFor();
  const mobile=await popover.boundingBox();
  assert.ok(mobile.x+mobile.width<=360 && mobile.x>=0);
  await page.screenshot({path:'artifacts/web-maintenance/mobile-version.png'});
  await page.keyboard.press('Escape');
  await popover.waitFor({state:'detached'});
  assert.ok(await badge.isVisible());
  await page.emulateMedia({reducedMotion:'reduce'});
  await badge.click();
  await disclosure.click();
  assert.ok(await fold.evaluate(el=>el.getAnimations().every(animation=>Number(animation.effect.getTiming().duration)<1)));
 } finally {await browser.close();}
})().catch(err=>{console.error(err);process.exitCode=1;});
