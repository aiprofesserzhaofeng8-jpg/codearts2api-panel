// Invoked by TestRaccoonBrowser against a temporary panel and mock provider.
import {chromium, firefox} from 'playwright';
import assert from 'node:assert/strict';
const [base, name] = process.argv.slice(2);
const browser = await ({chromium, firefox})[name].launch();
try {
    const context = await browser.newContext({locale: 'zh-CN'});
    context.setDefaultTimeout(6500);
    const secrets = ['code-private', 'test-access-private', 'test-refresh-private'];
    let leaked = false;
    context.on('console', msg => { if (secrets.some(s => msg.text().includes(s))) leaked = true; });
    await context.route('**/*', route => {
        const url = new URL(route.request().url());
        if (url.origin === base) return route.continue();
        if (url.origin !== 'https://xiaohuanxiong.com' || url.pathname !== '/code/authorize') return route.abort();
        return route.fulfill({contentType:'text/html', body:`<button>Confirm</button><script>
        const q = new URLSearchParams(location.search);
        const back = new URL(q.get('redirect'));
        back.searchParams.set('state', q.get('state'));
        back.searchParams.set('code', 'code-private');
        document.querySelector('button').onclick = () => location.assign(back);
        </script>`});
    });
    const page = await context.newPage();
    const login = await context.request.post(base+'/auth/login', {
        headers:{Origin:base}, data:{username:'admin',password:'test-admin-only'}
    });
    assert.equal(login.status(), 200);
    for (const replace of [false, true]) {
        await page.goto(base+'/#accounts');
        await page.click('#addAccount');
        if (!await page.isVisible('#raccoonLogin')) await page.click('#accountPlatformsMore');
        await page.click('#raccoonLogin');
        await page.click('#accountMethodBrowser');
        await page.click('#accountCreateNext');
        await page.click('#providerLoginStart');
        await page.waitForSelector('#providerLoginOpen:visible');
        assert(!await page.isVisible('#providerLoginCallback'));
        const popup = context.waitForEvent('page');
        await page.click('#providerLoginOpen');
        const tab = await popup;
        await tab.click('button');
        await tab.waitForURL(base+'/auth/callback');
        await page.waitForSelector('#providerPreview:visible');
        if (process.env.RACCOON_SCREENSHOT && !replace) {
            await page.locator('#addAccountDialog').screenshot({
                path: process.env.RACCOON_SCREENSHOT + '-' + name + '.png',
                mask: [page.locator('#providerLoginURL'),page.locator('#providerPreviewText')]
            });
        }
        for (const view of [tab,page]) {
            const stored = await view.evaluate(()=>JSON.stringify([localStorage,sessionStorage,location.href]));
            assert(!secrets.some(s=>stored.includes(s)));
        }
        await tab.close();
        if (replace) {
            await page.click('#providerLoginComplete');
            await page.waitForFunction(()=>document.querySelector('#providerLoginError').textContent.length>0);
            await page.check('#providerReplace');
        }
        await page.click('#providerLoginComplete');
        await page.waitForSelector('#addAccountDialog',{state:'hidden'});
    }
    await page.waitForSelector('[data-account-id]');
    await page.click('#accountToolsToggle');
    await page.click('#claimAll');
    await page.locator("#toast").filter({hasText:"领取完成"}).waitFor();
    await page.getByText('待验证', {exact:true}).first().waitFor();
    if (process.env.RACCOON_SCREENSHOT) {
        await page.locator('[data-account-id]').first().screenshot({
            path: process.env.RACCOON_SCREENSHOT + '-pending-' + name + '.png',
            mask: [page.locator('[data-column=identity]')]
        });
    }
    assert.match(await page.locator('#toast').innerText(), /待验证 1 个/);
    let fresh = 0;
    page.on('request', req => {
        const url = new URL(req.url());
        if (url.pathname === '/admin/api/credits' && url.searchParams.has('fresh')) fresh++;
    });
    await page.getByRole('button', {name:'刷新领取状态',exact:true}).first().click();
    await page.getByText('已领', {exact:true}).first().waitFor();
    await page.waitForLoadState('networkidle');
    assert.equal(fresh, 1);
    assert(!leaked);
} finally {await browser.close();}
