// Trusted relay. Neither the session ID nor account data goes into the frame.
(() => {
    const key = location.hash.slice(1);
    history.replaceState(null, '', location.pathname);
    if (!/^[a-f0-9]{32}$/.test(key) || window.opener) return;
    const channel = new BroadcastChannel('claim-' + key);
    const status = document.querySelector('[role=status]');
    const panel = document.querySelector('#challenge');
    const next = document.querySelector('#next');
    const close = document.querySelector('#close');
    let frame, timer, en, active = false;
    const label = (zh, english) => en ? english : zh;
    function clear() {
        clearTimeout(timer);
        frame = null;
        panel.replaceChildren();
    }
    function unavailable() {
        clear();
        status.textContent = label('组件不可用。可在官方客户端领取后回面板刷新状态。', 'Verification unavailable. Claim in the official app and refresh the status in the panel.');
        channel.postMessage({type:'unavailable'});
    }
    window.addEventListener('message', event => {
        if (!frame || event.source !== frame.contentWindow || event.origin !== 'null') return;
        const message = event.data;
        if (message?.type === 'error') return unavailable();
        if (message?.type === 'loaded') {
            clearTimeout(timer);
            return;
        }
        if (message?.type !== 'verified' || typeof message.proof !== 'string' || !message.proof.trim() || message.proof.length > 32768) return;
        clear();
        status.textContent = label('正在提交，请勿重复领取。', 'Submitting. Please wait.');
        channel.postMessage({type:'submit',proof:message.proof});
    });
    channel.onmessage = ({data}) => {
        if (data.type === 'account') {
            clear();
            en = data.en;
            document.documentElement.lang = en ? 'en' : 'zh';
            document.querySelector('#progress').textContent = 'RACCOON   ·   ' + data.position;
            document.querySelector('#account').textContent = data.name;
            close.textContent = label('关闭','Close');
            status.textContent = label('请核对当前账号。完成验证后将自动提交本账号的领取请求。', 'Check the account. Completing verification submits a claim for this account.');
            next.textContent = label('开始验证','Start verification');
            next.hidden = false;
            active = true;
        } else if (data.type === 'ready') {
            status.textContent = label('请在下方完成验证。', 'Complete verification below.');
            frame = document.createElement('iframe');
            frame.title = label('人机验证','Human verification');
            frame.sandbox = 'allow-scripts';
            frame.referrerPolicy = 'no-referrer';
            frame.src = '/claim-challenge' + (en ? '#en' : '#zh');
            panel.replaceChildren(frame);
            timer = setTimeout(unavailable,30000);
        } else if (data.type === 'result') {
            clear();
            active = false;
            if (data.text) status.textContent = data.text;
            next.hidden = !data.more;
            next.textContent = label('下一个账号','Next account');
        } else if (data.type === 'end') {
            clear();
            next.hidden = true;
            status.textContent = label('本次验证已结束，请返回账号池。','Session ended. Return to the account pool.');
        }
    };
    next.onclick = () => {
        next.hidden = true;
        status.textContent = label('正在核对领取资格…','Checking eligibility…');
        channel.postMessage({type:active ? 'prepare' : 'next'});
    };
    close.onclick = () => {
        channel.postMessage({type:'closed'});
        window.close();
    };
    window.addEventListener('pagehide', () => {
        channel.postMessage({type:'closed'});
        channel.close();
        clear();
    });
    channel.postMessage({type:'open'});
})();
