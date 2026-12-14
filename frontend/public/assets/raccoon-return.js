// The callback is deliberately independent of the console and its session bootstrap.
(async () => {
    const input = location.href;
    history.replaceState(null, '', location.pathname);
    const status = document.querySelector('[role=status]');
    const en = navigator.language.startsWith('en');
    const retry = en ? 'Return to the original panel and authorize again in the same browser.' : '请返回原面板，在同一浏览器重新授权。';
    try {
        const response = await fetch('/admin/api/provider-login', {
            method: 'POST', mode: 'same-origin', redirect: 'error', referrerPolicy: 'same-origin',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({action: 'callback', provider: 'raccoon', input}),
        });
        if (!response.ok) {
            const auth = response.status === 401 || response.status === 403;
            status.textContent = (auth ? (en ? 'Admin session unavailable. ' : '未找到管理员会话。')
                : (en ? 'Invalid or expired authorization. ' : '本次授权无效或已过期。')) + retry;
            return;
        }
        const {notification} = await response.json();
        if (notification && typeof BroadcastChannel === 'function') {
            const channel = new BroadcastChannel('raccoon-' + notification);
            channel.postMessage('ready');
            channel.close();
        }
        status.textContent = en ? 'Return to the panel to review your account. If no preview appears, click Check authorization.' :
            '请返回面板核对账号。若未出现预览，请点击“检查授权信息”。';
    } catch {
        status.textContent = retry;
    }
})();
