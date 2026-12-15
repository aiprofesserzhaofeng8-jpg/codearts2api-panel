// Daily reward interaction and post-claim balance refresh; no real account.
const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({headless:true,channel:process.env.CODEARTS_TEST_BROWSER||'chrome'});try{for(const locale of ['zh-CN','en-US']){
 const ctx=await browser.newContext({locale,viewport:{width:1440,height:1000}}),page=await ctx.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));let claimed=false,claims=0,balanceReads=0;
 let job=null,batches=0,polls=0;
 const account=()=>({id:'ta-daily',name:'TeleAgent daily fixture',provider:'teleagent',scope:'cn',source:'browser',enabled:true,status:'ok',expires_at:2000000000,daily_claim_supported:true,claimed_today:claimed,last_claim_state:claimed?'claimed':'failed',last_claim_at:claimed?1797300010:1797252000,last_claim_err:claimed?'':'TeleAgent 提交领取失败（eof）'});
 await ctx.route('**/setup/status',r=>r.fulfill({json:{needs_setup:false,ready:true}}));
 await ctx.route('**/auth/session',r=>r.fulfill({json:{authenticated:true,user:{id:'builtin:admin',role:'admin',username:'admin'}}}));
 await ctx.route('**/admin/api/**',r=>{const req=r.request(),path=new URL(req.url()).pathname;let out={ok:true};
  if(path.endsWith('/state'))out={accounts:[account()],models:[],keys:[],stats:{},settings:{pool:{},auto_claim:false}};
  if(path.endsWith('/credits')){balanceReads++;out={accounts:[{id:'ta-daily',ok:true,credit:{kind:'credits',unit:'credits',available:true,windows:[{id:'balance',name:'积分余额',unit:'credits',remaining:claimed?150:50}]}}]};}
  if(path.endsWith('/welfare'))out={ok:true,id:'ta-daily',provider:'teleagent',account:'TeleAgent daily fixture',accounts:[account()],claimable_count:claimed?0:1,campaigns:[{title:'TeleAgent 每日积分',type:'daily_checkin',status:claimed?'already_claimed':'claimable',claimable:!claimed,auto_claimable:!claimed,benefit_amount:100,benefit_unit:'积分'},{title:'邀请共享积分',type:'activity_notice',status:'ENTRY',claimable:false,auto_claimable:false,trigger_event:'须满足真实活动条件'}]};
  if(path.endsWith('/claim/job')){
   assert.equal(req.method(),'GET');polls++;out=job||{job:null};
  }
  if(path.endsWith('/claim')){
   assert.equal(req.method(),'POST');
   if(!req.postDataJSON().id){
    batches++;job={job_id:'fixture',status:'running',done:0,total:1,succeeded:0,results:[]};
    return r.fulfill({status:202,json:job});
   }
   assert.equal(req.postDataJSON().id,'ta-daily');claims++;claimed=true;out={succeeded:1,total:1,results:[{id:'ta-daily',name:'TeleAgent daily fixture',provider:'teleagent',ok:true,message:'TeleAgent 每日积分已复查确认'}]};
  }
  if(path.endsWith('/usage'))out={page:1,pages:1,total:0,stats:{},logs:[]};return r.fulfill({json:out});
 });
 await ctx.route('**/health',r=>r.fulfill({json:{accounts:1,ready:1,models:5}}));
 await page.goto((process.env.CODEARTS_TEST_BASE||'http://127.0.0.1:10088')+'/#accounts');
 const row=page.locator('#accounts tr[data-state]');await row.locator('[data-quota-window="balance"]').waitFor();assert.ok((await row.textContent()).includes('50 Credits'));assert.equal(claims,0);
 const reward=row.locator('[data-column="reward"]');
 assert.equal(await reward.locator('.badge').textContent(),locale==='zh-CN'?'上次失败':'Last attempt failed');
 assert.match(await reward.locator('.reward-time').textContent(),/^\d\d-\d\d \d\d:\d\d$/);
 const summary=reward.locator('summary');
 assert.equal(await summary.textContent(),locale==='zh-CN'?'提交领取失败':'Submission failed');
 await summary.click();
 await reward.locator('details div').waitFor();
 assert.match(await reward.innerText(),/eof/);
 assert.equal(claims,0);
 await page.locator('#accountWelfare > summary').click();
 await page.locator('#loadWelfare').click();await page.locator('#welfare').getByText('TeleAgent 每日积分',{exact:true}).waitFor();assert.equal(claims,0);assert.equal(await page.locator('#welfare tr').count(),2);
 const before=balanceReads;
 await row.getByRole('button',{name:locale==='zh-CN'?'更多':'More',exact:true}).click();
 await page.locator('#accountActionMenu').getByRole('button',{name:locale==='zh-CN'?'领取可领奖励':'Claim available rewards',exact:true}).click();
 await page.waitForFunction(()=>document.querySelector('#accounts').textContent.includes('150 Credits'));
 assert.equal(await reward.locator('details').count(),0);assert.ok(!(await reward.getAttribute('title')).includes('eof'));
 assert.equal(claims,1);assert.ok(balanceReads>before);assert.ok((await row.textContent()).includes(locale==='zh-CN'?'已领':'Claimed'));
 await page.locator('#loadWelfare').click();await page.locator('#welfare').getByText('TeleAgent 每日积分',{exact:true}).waitFor();assert.equal(claims,1);
 await page.locator('#nav-settings').click();assert.equal(await page.locator('#sAutoClaim').isChecked(),false);assert.ok((await page.locator('label[for="sAutoClaim"]').textContent()).includes('TeleAgent'));
 await page.locator('#nav-accounts').click();
 await page.locator('#accountToolsToggle').click();await page.locator('#claimAll').click();
 const progress=page.locator('#claimProgress');
 await progress.waitFor();
 assert.equal(await progress.textContent(),locale==='zh-CN'?'领取中 0/1':'Claiming rewards 0/1');
 await page.locator('#nav-keys').click();
 const paused=polls;await page.waitForTimeout(1200);assert.equal(polls,paused);
 job={...job,status:'completed',done:1,succeeded:1,results:[{id:'ta-daily',name:'TeleAgent daily fixture',provider:'teleagent',ok:true,message:'fixture completed'}]};
 const previous=balanceReads;
 await page.locator('#nav-accounts').click();
 await page.locator('#toast').filter({hasText:'fixture completed'}).waitFor();
 await progress.waitFor({state:'hidden'});
 await page.waitForLoadState('networkidle');
 assert.equal(batches,1);assert.equal(claims,1);assert.ok(balanceReads>previous);
 assert.deepEqual(errors,[]);await ctx.close();
}console.log('PASS: TeleAgent daily button, read-only activities, post-claim balance, batch progress and navigation, automatic setting, Chinese/English.');}finally{await browser.close();}})().catch(e=>{console.error(e.stack);process.exitCode=1;});
