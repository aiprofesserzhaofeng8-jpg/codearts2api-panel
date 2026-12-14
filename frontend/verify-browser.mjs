// Invoked by TestClaimVerificationBrowser. Both upstream and widget are fixtures.
import {chromium,firefox} from 'playwright';
import assert from 'node:assert/strict';

const [base,engine] = process.argv.slice(2);
const browser = await ({chromium,firefox})[engine].launch();
try {
    const context = await browser.newContext({locale:'zh-CN',viewport:{width:1800,height:900}});
    context.setDefaultTimeout(8000);
    const fresh=[], writes=[];
    let leaks = false, sandboxCalls = 0;
    context.on('console', m => { if (/fixture-proof|ticket-private|mock-private/.test(m.text())) leaks = true; });
    await context.route('**/*', route => {
        const req=route.request(), url=new URL(req.url());
        if(url.origin===base) {
            if (url.pathname==='/admin/api/claim/verify') {
                const {action,id}=req.postDataJSON();
                writes.push(action+'-'+id);
            }
            if (url.pathname==='/admin/api/credits' && url.searchParams.has('fresh')) fresh.push(url.searchParams.get('id'));
            if (url.pathname==='/admin/api/state' && req.frame().parentFrame()) sandboxCalls++;
            return route.continue();
        }
        if (url.href!=='https://o.alicdn.com/captcha-frontend/aliyunCaptcha/AliyunCaptcha.js') return route.abort();
        return route.fulfill({contentType:'text/javascript',body:`
          window.initAliyunCaptcha = async config => {
            const blocked = f => {try {f();return false;} catch {return true;}};
            const ok = self.origin==='null' && !opener && blocked(()=>parent.document)
              && blocked(()=>document.cookie) && blocked(()=>localStorage.length)
              && await fetch('/admin/api/state',{credentials:'include'}).then(()=>false,()=>true);
            if(!ok) return config.onError();
            document.body.dataset.isolated='yes';
            config.getInstance({});
            document.querySelector(config.button).onclick=()=>{
              config.captchaVerifyCallback('fixture-proof');
              config.captchaVerifyCallback('fixture-proof');
            };
          };`});
    });
    const login=await context.request.post(base+'/auth/login',{headers:{Origin:base},data:{username:'admin',password:'test-admin-only'}});
    assert.equal(login.status(),200);
    const page=await context.newPage();
    await page.goto(base+'/#accounts');
    const button=page.locator('[data-account-id="A"]').getByRole('button',{name:'验证领取',exact:true});
    async function open(click) {
        const popup=context.waitForEvent('page');
        await click();
        const win=await popup;
        await win.locator('#next:visible').waitFor();
        assert.equal(await win.evaluate(()=>window.opener===null && location.hash===''),true);
        return win;
    }
    async function verify(win) {
        await win.locator('#next').click();
        const frame=win.frameLocator('iframe');
        await frame.locator('body[data-isolated=yes]').waitFor();
        if(process.env.RACCOON_SCREENSHOT) await win.screenshot({path:process.env.RACCOON_SCREENSHOT+'-'+engine+'.png'});
        await frame.locator('#verify').click();
        await win.getByText('验证通过，今日积分已领取。').waitFor();
    }
    const first=await open(()=>button.click());
    await verify(first);
    assert.deepEqual(fresh,['A']);
    await first.locator('#close').click();
    await page.click('#accountToolsToggle');
    const queue=await open(()=>page.click('#verifyRaccoonQueue'));
    for (const id of ['B','C']) {
        if (id==='C') await queue.locator('#next').click();
        await queue.getByText('Demo '+id).waitFor();
        await verify(queue);
    }
    assert.deepEqual(writes,['prepare-A','submit-A','prepare-B','submit-B','prepare-C','submit-C']);
    assert.deepEqual(fresh,['A','B','C']);
    assert.equal(sandboxCalls,0);
    assert(!leaks);
} finally {await browser.close();}
