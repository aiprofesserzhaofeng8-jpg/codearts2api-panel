import { api } from '../../api/client';
import { locale, t as tr } from '../../i18n';
import { toast } from '../../shared/dom';
import { serverState } from '../../shared/read-model';
import { creditClaim } from '../accounts/credits';

let queue;
export function closeVerification() {
    queue?.close();
}

export function verifyRewards(targets, onConfirmed) {
    if (queue) return toast(tr('请先完成或关闭当前验证窗口'));
    const ids = [...new Set(targets)];
    if (!ids.length) return toast(tr('请先查询奖励，确认有待验证的小浣熊账号。'));
    if (!window.BroadcastChannel) return toast(tr('浏览器不支持验证窗口，请使用官方客户端领取。'), 'err');
    const key = Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2,'0')).join('');
    const channel = new BroadcastChannel('claim-' + key);
    let index = 0, step = 'opening', session = '', timer;
    const send = data => channel.postMessage(data);
    const current = {close(notify = true) {
        if (queue !== current) return;
        clearTimeout(timer);
        if (notify) send({type:'end'});
        channel.close();
        queue = undefined;
        session = '';
    }};
    queue = current;
    const account = () => serverState.data?.accounts?.find(a => a.id === ids[index] && a.enabled && a.provider === 'raccoon');
    function showAccount() {
        clearTimeout(timer);
        step = 'account';
        send({type:'account',en:locale === 'en',position:(index+1)+' / '+ids.length,name:account()?.name || tr('小浣熊账号')});
        timer = setTimeout(current.close, 5*60*1000);
    }
    function result(text) {
        if (current !== queue) return;
        step = 'result';
        session = '';
        const more = index+1 < ids.length;
        send({type:'result',text,more});
        if (!more) return current.close(false);
        clearTimeout(timer);
        timer = setTimeout(current.close, 5*60*1000);
    }
    channel.onmessage = async ({data}) => {
        if (queue !== current) return;
        if (data.type === 'closed') return current.close();
        if (step === 'opening' && data.type === 'open') return showAccount();
        if (step === 'result' && data.type === 'next' && index+1 < ids.length) {
            index++;
            return showAccount();
        }
        if (step === 'ready' && data.type === 'unavailable') return result('');
        const submit = step === 'ready' && data.type === 'submit' && typeof data.proof === 'string' && data.proof.trim() && data.proof.length <= 32768;
        if (!submit && !(step === 'account' && data.type === 'prepare')) return;
        const a = account();
        if (!a) return result(tr('账号已停用或不存在'));
        clearTimeout(timer);
        step = 'busy';
        const body = submit ? {id:a.id,action:'submit',session_id:session,proof:data.proof} : {id:a.id,action:'prepare'};
        session = '';
        const credits = creditClaim();
        credits.begin([a.id]);
        try {
            const r = await api('/admin/api/claim/verify', {method:'POST',body});
            if (r.id !== a.id) throw new Error();
            if (!submit && r.state === 'ready' && r.session_id && queue === current) {
                session = r.session_id;
                step = 'ready';
                send({type:'ready'});
                timer = setTimeout(current.close, 5*60*1000);
                return;
            }
            if (r.state === 'claimed' || r.state === 'already_claimed') {
                onConfirmed(a.id,r.state);
                await credits.finish([a.id]);
                const text = r.state === 'claimed' ? tr('验证通过，今日积分已领取。') : tr('今日积分已领取。');
                result(text);
                toast(text,'ok');
            } else {
                const message = {
                    expired:tr('验证已过期，请重新发起。'),
                    reauth_required:tr('登录已失效，请重新授权小浣熊账号。'),
                    verification_failed:tr('验证未通过，请重新发起。'),
                    unavailable:tr('小浣熊暂未开放领取或无法确认领取资格。'),
                    save_failed:tr('上游已确认，保存失败，请刷新领取状态。'),
                }[r.state];
                result(message || tr('结果未确认，请先刷新领取状态。'));
            }
        } catch {
            const msg = tr('结果未确认，请先刷新领取状态。');
            result(msg);
            if (queue !== current) toast(msg,'err');
        } finally { credits.release(); }
    };
    timer = setTimeout(() => {
        current.close();
        toast(tr('无法连接验证窗口，请允许本站弹窗后重试。'),'err');
    },10000);
    window.open('/admin/claim-window#'+key,'_blank','noopener,noreferrer,popup,width=500,height=710');
}
