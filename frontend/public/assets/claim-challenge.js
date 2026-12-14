// This file runs only inside the opaque-origin sandbox. No admin API client.
(() => {
    if (self === parent || self.origin !== 'null') return;
    const send = data => parent.postMessage(data,location.origin);
    const fail = () => send({type:'error'});
    const button = document.querySelector('#verify');
    const en = location.hash === '#en';
    button.textContent = en ? 'Verify and claim' : '验证并领取';
    window.AliyunCaptchaConfig = {region:'cn',prefix:'hk1r5l'};
    const script = document.createElement('script');
    script.src = 'https://o.alicdn.com/captcha-frontend/aliyunCaptcha/AliyunCaptcha.js';
    script.onerror = fail;
    script.onload = () => {
        try {
            window.initAliyunCaptcha({
                SceneId:'1pkmy0x3', mode:'popup', element:'#captcha', button:'#verify',
                language:en ? 'en' : 'cn', slideStyle:{width:320,height:40},
                getInstance() { button.disabled = false; send({type:'loaded'}); },
                captchaVerifyCallback(proof) {
                    if (typeof proof !== 'string' || !proof || proof.length > 32768) return fail();
                    button.disabled = true;
                    send({type:'verified',proof});
                    // The trusted relay removes this frame. Only the server decides success.
                    return new Promise(() => {});
                },
                onError:fail,
            });
        } catch { fail(); }
    };
    document.head.appendChild(script);
})();
