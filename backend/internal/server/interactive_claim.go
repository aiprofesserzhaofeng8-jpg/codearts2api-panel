package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/jobs"
	"codearts2api/internal/provider"
)

func (s *Server) interactiveRewardsSupported(a *accounts.Account) bool {
	return jobs.SupportedInteractive(a, s.Providers)
}

func (s *Server) resolveInteractiveRewards(ctx context.Context, id string) (*accounts.Account, provider.InteractiveDailyRewards, json.RawMessage, int, string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil, nil, http.StatusBadRequest, "缺少账号 id"
	}
	acct := s.Store.Account(id)
	if acct == nil {
		return nil, nil, nil, http.StatusNotFound, "账号不存在"
	}
	if !acct.Enabled {
		return nil, nil, nil, http.StatusBadRequest, "账号已停用，请启用后再领取"
	}
	adapter, raw, err := s.providerCredentials(ctx, acct)
	if err != nil {
		return nil, nil, nil, http.StatusBadGateway, err.Error()
	}
	interactive, ok := adapter.(provider.InteractiveDailyRewards)
	if !ok {
		return nil, nil, nil, http.StatusBadRequest, "该上游不需要或暂不支持面板内验证领取"
	}
	return acct, interactive, raw, http.StatusOK, ""
}

func (s *Server) handleAdminInteractiveClaimPrepare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST", "invalid_request_error")
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体必须是合法 JSON", "invalid_request_error")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	acct, interactive, raw, status, errMsg := s.resolveInteractiveRewards(ctx, body.ID)
	if errMsg != "" {
		writeErr(w, status, errMsg, "invalid_request_error")
		return
	}

	sess, err := interactive.PrepareInteractiveClaim(s.accountContext(ctx, acct), raw)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error(), "upstream_error")
		return
	}
	if sess.AlreadyClaimed {
		today := claimDateFor(acct, time.Now())
		msg := sess.Message
		if msg == "" {
			msg = "今日每日积分已领取"
		}
		if saveErr := s.Store.SaveDailyReward(acct.ID, today, "already_claimed", msg, true, 0); saveErr != nil {
			writeErr(w, http.StatusInternalServerError, "上游已确认领取，但本地状态保存失败", "server_error")
			return
		}
		s.Credits.Invalidate(acct.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"id":              acct.ID,
		"account":         acct.DisplayName(),
		"provider":        acct.ProviderID(),
		"already_claimed": sess.AlreadyClaimed,
		"claim_token":     sess.ClaimToken,
		"business_date":   sess.BusinessDate,
		"points":          sess.Points,
		"message":         sess.Message,
		"captcha":         sess.Captcha,
	})
}

func (s *Server) handleAdminInteractiveClaimSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST", "invalid_request_error")
		return
	}
	var body struct {
		ID           string `json:"id"`
		ClaimToken   string `json:"claim_token"`
		CaptchaParam string `json:"captcha_param"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体必须是合法 JSON", "invalid_request_error")
		return
	}
	if strings.TrimSpace(body.ClaimToken) == "" || strings.TrimSpace(body.CaptchaParam) == "" {
		writeErr(w, http.StatusBadRequest, "缺少 claim_token 或 captcha_param", "invalid_request_error")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	acct, interactive, raw, status, errMsg := s.resolveInteractiveRewards(ctx, body.ID)
	if errMsg != "" {
		writeErr(w, status, errMsg, "invalid_request_error")
		return
	}

	outcome, err := interactive.SubmitInteractiveClaim(s.accountContext(ctx, acct), raw, body.ClaimToken, body.CaptchaParam)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error(), "upstream_error")
		return
	}
	if outcome.Claimed || outcome.AlreadyClaimed {
		today := claimDateFor(acct, time.Now())
		state := "claimed"
		if outcome.AlreadyClaimed && !outcome.Claimed {
			state = "already_claimed"
		}
		msg := outcome.Message
		if msg == "" {
			msg = "今日每日积分已领取"
		}
		if saveErr := s.Store.SaveDailyReward(acct.ID, today, state, msg, true, 0); saveErr != nil {
			writeErr(w, http.StatusInternalServerError, "上游已领取成功，但本地状态保存失败", "server_error")
			return
		}
		s.Credits.Invalidate(acct.ID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"id":               acct.ID,
			"account":          acct.DisplayName(),
			"claimed":          outcome.Claimed,
			"already_claimed":  outcome.AlreadyClaimed,
			"granted_points":   outcome.GrantedPoints,
			"available_points": outcome.AvailablePoints,
			"expire_at":        outcome.ExpireAt,
			"message":          msg,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    false,
		"id":                    acct.ID,
		"account":               acct.DisplayName(),
		"continue_verification": outcome.NeedCaptchaRetry,
		"token_expired":         outcome.TokenExpired,
		"busy":                  outcome.Busy,
		"code":                  outcome.Code,
		"message":               outcome.Message,
	})
}

const claimVerifyCSP = "default-src 'self' https:; " +
	"script-src 'self' 'unsafe-inline' 'unsafe-eval' https://*.alicdn.com https://*.aliyuncs.com https://*.aliyun.com https://*.mmstat.com https://*.taobao.com; " +
	"style-src 'self' 'unsafe-inline' https://*.alicdn.com https://*.aliyuncs.com; " +
	"img-src 'self' data: blob: https:; " +
	"connect-src 'self' https://*.aliyuncs.com https://*.alicdn.com https://*.aliyun.com https://*.mmstat.com https://*.taobao.com; " +
	"base-uri 'self'; " +
	"form-action 'none'; " +
	"frame-ancestors 'none'"

func (s *Server) handleAdminClaimVerifyPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET", "invalid_request_error")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", claimVerifyCSP)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(interactiveClaimVerifyHTML))
}

const interactiveClaimVerifyHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>商汤小浣熊 · 每日积分验证领取</title>
<style>
  :root {
    --bg: #f6f3ee;
    --card: #ffffff;
    --border: #e4ddd3;
    --text: #22201d;
    --muted: #6c665d;
    --ok-bg: #e7f6ec;
    --ok-fg: #1b6b3a;
    --warn-bg: #fff4df;
    --warn-fg: #9a5b00;
    --err-bg: #fdecec;
    --err-fg: #a52424;
    --accent: #2f6f4e;
    --accent-hover: #255a3e;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 20px;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
    background: var(--bg);
    color: var(--text);
    line-height: 1.5;
  }
  .card {
    max-width: 440px;
    margin: 0 auto;
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 20px;
    box-shadow: 0 6px 24px rgba(34, 32, 29, 0.06);
  }
  .header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-bottom: 12px;
  }
  h1 { font-size: 17px; margin: 0; }
  .badge {
    font-size: 12px;
    padding: 3px 9px;
    border-radius: 999px;
    background: #efeae2;
    color: var(--muted);
    white-space: nowrap;
  }
  .acct-box {
    background: #faf8f4;
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 12px 14px;
    margin-bottom: 14px;
  }
  .acct-name { font-size: 15px; font-weight: 600; }
  .acct-meta { font-size: 13px; color: var(--muted); margin-top: 2px; }
  .status {
    border-radius: 10px;
    padding: 11px 13px;
    font-size: 13px;
    margin-bottom: 14px;
    background: #f1eee8;
    color: var(--text);
    word-break: break-word;
  }
  .status.ok { background: var(--ok-bg); color: var(--ok-fg); }
  .status.warn { background: var(--warn-bg); color: var(--warn-fg); }
  .status.err { background: var(--err-bg); color: var(--err-fg); }
  .actions { display: flex; flex-wrap: wrap; gap: 8px; }
  button {
    appearance: none;
    border: 1px solid var(--border);
    background: #fff;
    color: var(--text);
    border-radius: 9px;
    padding: 9px 14px;
    font-size: 14px;
    font-weight: 500;
    cursor: pointer;
    transition: background 0.15s ease, opacity 0.15s ease;
  }
  button.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
    flex: 1 1 auto;
  }
  button.primary:hover:not(:disabled) { background: var(--accent-hover); }
  button:hover:not(:disabled) { background: #f3efe8; }
  button:disabled { opacity: 0.52; cursor: not-allowed; }
  .queue {
    margin-top: 16px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
    font-size: 12px;
    color: var(--muted);
  }
  .queue-item { display: flex; justify-content: space-between; padding: 4px 0; }
  .footer {
    margin-top: 14px;
    font-size: 12px;
    color: var(--muted);
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
  }
  a { color: var(--accent); text-decoration: none; }
  a:hover { text-decoration: underline; }
  #captcha-mount { position: relative; z-index: 2147483000; }
</style>
</head>
<body>
<div class="card">
  <div class="header">
    <h1>商汤小浣熊 · 验证领取每日积分</h1>
    <span class="badge" id="progressBadge">准备中</span>
  </div>
  <div class="acct-box">
    <div class="acct-name" id="acctName">正在读取账号信息…</div>
    <div class="acct-meta" id="acctMeta">准备调用上游 daily-claim/prepare</div>
  </div>
  <div class="status" id="statusBox">正在初始化领取任务…</div>
  <div class="actions">
    <button class="primary" id="startBtn" type="button" disabled>点击验证并领取</button>
    <button id="retryBtn" type="button" hidden>重新准备</button>
    <button id="nextBtn" type="button" hidden>下一个账号</button>
    <button id="closeBtn" type="button">关闭</button>
  </div>
  <div class="queue" id="queueBox" hidden></div>
  <div class="footer">
    <span>人机验证仅在你的本地浏览器完成，不存储密码</span>
    <a href="https://xiaohuanxiong.com" target="_blank" rel="noopener noreferrer">官网手动领 ↗</a>
  </div>
</div>
<div id="captcha-mount"></div>
<button id="captcha-trigger" type="button" hidden aria-hidden="true" tabindex="-1"></button>
<script>
(() => {
  const SDK_URL = 'https://o.alicdn.com/captcha-frontend/aliyunCaptcha/AliyunCaptcha.js';
  const WARMUP_MS = 2100;
  const channel = typeof BroadcastChannel === 'function' ? new BroadcastChannel('codearts2api-claim') : null;

  const $ = (id) => document.getElementById(id);
  const state = {
    queue: [],
    index: 0,
    results: new Map(),
    sdkKey: '',
    sdkPromise: null,
    instance: null,
    session: null,
    reinitializing: false,
    submitting: false,
    initializedAt: 0,
    seq: 0,
  };

  function setStatus(text, tone = '') {
    const el = $('statusBox');
    el.textContent = text;
    el.className = 'status' + (tone ? ' ' + tone : '');
  }

  function notifyParent(accountId, ok, message) {
    const payload = { type: 'interactive-claim-done', id: accountId, ok: Boolean(ok), message: message || '' };
    try {
      if (window.opener && !window.opener.closed) {
        window.opener.postMessage(payload, window.location.origin);
      }
    } catch {}
    try { channel?.postMessage(payload); } catch {}
  }

  function renderQueue() {
    const box = $('queueBox');
    if (state.queue.length <= 1) {
      box.hidden = true;
      return;
    }
    box.hidden = false;
    box.textContent = '';
    state.queue.forEach((item, idx) => {
      const row = document.createElement('div');
      row.className = 'queue-item';
      const left = document.createElement('span');
      left.textContent = (idx === state.index ? '▶ ' : '') + (item.name || item.id);
      const right = document.createElement('span');
      const res = state.results.get(item.id);
      right.textContent = res ? res.label : (idx === state.index ? '处理中' : '等待中');
      row.append(left, right);
      box.appendChild(row);
    });
  }

  async function apiPost(path, body) {
    const resp = await fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
      body: JSON.stringify(body),
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const msg = data?.error?.message || data?.message || ('HTTP ' + resp.status);
      throw new Error(msg);
    }
    return data;
  }

  function destroyCaptcha() {
    try { state.instance?.hide?.(); } catch {}
    try {
      if (typeof state.instance?.destroyCaptcha === 'function') state.instance.destroyCaptcha();
      else state.instance?.destroy?.();
    } catch {}
    state.instance = null;
    document.getElementById('aliyunCaptcha-mask')?.remove();
    document.getElementById('aliyunCaptcha-window-popup')?.remove();
    const mount = $('captcha-mount');
    if (mount) mount.textContent = '';
  }

  function loadAliyunSdk(cfg) {
    const key = cfg.region + ':' + cfg.prefix;
    window.AliyunCaptchaConfig = { region: cfg.region, prefix: cfg.prefix };
    if (state.sdkKey && state.sdkKey !== key) {
      document.getElementById('aliyun-captcha-sdk')?.remove();
      window.initAliyunCaptcha = undefined;
      window.AliyunCaptcha = undefined;
      state.sdkPromise = null;
    }
    state.sdkKey = key;
    if (typeof window.initAliyunCaptcha === 'function') return Promise.resolve();
    if (state.sdkPromise) return state.sdkPromise;
    state.sdkPromise = new Promise((resolve, reject) => {
      document.getElementById('aliyun-captcha-sdk')?.remove();
      const s = document.createElement('script');
      s.id = 'aliyun-captcha-sdk';
      s.src = SDK_URL;
      s.async = true;
      const timer = window.setTimeout(() => {
        s.remove();
        reject(new Error('阿里云验证码组件加载超时，请检查网络后重试'));
      }, 30000);
      s.onload = () => {
        window.clearTimeout(timer);
        if (typeof window.initAliyunCaptcha === 'function') resolve();
        else reject(new Error('阿里云验证码组件初始化异常'));
      };
      s.onerror = () => {
        window.clearTimeout(timer);
        s.remove();
        reject(new Error('阿里云验证码脚本加载失败，请检查网络或广告拦截插件'));
      };
      document.head.appendChild(s);
    });
    state.sdkPromise.catch(() => { state.sdkPromise = null; });
    return state.sdkPromise;
  }

  function finishCurrent(ok, label, message, tone) {
    const cur = state.queue[state.index];
    if (cur) {
      state.results.set(cur.id, { ok, label });
      if (ok) notifyParent(cur.id, true, message);
    }
    renderQueue();
    setStatus(message, tone);
    $('startBtn').disabled = true;
    $('retryBtn').hidden = ok;
    const hasNext = state.index + 1 < state.queue.length;
    $('nextBtn').hidden = !hasNext;
    if (ok && !hasNext) {
      $('closeBtn').classList.add('primary');
      $('closeBtn').textContent = '全部完成，关闭窗口';
    }
  }

  async function initCaptchaForSession(session, seq) {
    destroyCaptcha();
    const cfg = session.captcha || { region: 'cn', prefix: 'hk1r5l', scene_id: '1pkmy0x3' };
    setStatus('正在加载阿里云人机验证组件…');
    await loadAliyunSdk(cfg);
    if (seq !== state.seq) return;

    const elId = 'captcha-el-' + seq;
    const el = document.createElement('div');
    el.id = elId;
    $('captcha-mount').appendChild(el);

    await new Promise((resolve, reject) => {
      let settled = false;
      const timer = window.setTimeout(() => {
        if (!settled) {
          settled = true;
          reject(new Error('验证码组件初始化超时，请点击重新准备'));
        }
      }, 30000);

      try {
        window.initAliyunCaptcha({
          SceneId: cfg.scene_id,
          mode: 'popup',
          element: '#' + elId,
          button: '#captcha-trigger',
          language: 'cn',
          showErrorTip: true,
          slideStyle: { width: 320, height: 40 },
          rem: Math.min(1, Math.max(0.6, ((window.innerWidth || 440) - 48) / 320)),
          getInstance: (inst) => {
            if (seq !== state.seq) {
              try { inst?.destroyCaptcha?.(); } catch {}
              return;
            }
            state.instance = inst;
            if (settled) {
              state.reinitializing = false;
              return;
            }
            settled = true;
            window.clearTimeout(timer);
            state.initializedAt = Date.now();
            resolve();
          },
          captchaVerifyCallback: async (captchaVerifyParam) => {
            if (seq !== state.seq || state.submitting) {
              return { captchaResult: true, bizResult: true };
            }
            state.submitting = true;
            setStatus('正在向商汤提交验证并领取积分…');
            try {
              let res = await apiPost('/admin/api/claim/interactive/submit', {
                id: session.id,
                claim_token: session.claim_token,
                captcha_param: captchaVerifyParam,
              });
              if (res.token_expired) {
                setStatus('领取令牌已过期，正在自动重新获取令牌…', 'warn');
                const refreshed = await apiPost('/admin/api/claim/interactive/prepare', { id: session.id });
                if (refreshed.already_claimed) {
                  window.setTimeout(() => {
                    destroyCaptcha();
                    finishCurrent(true, '今日已领', refreshed.message || '今日每日积分已领取', 'ok');
                  }, 0);
                  return { captchaResult: true, bizResult: true };
                }
                session.claim_token = refreshed.claim_token;
                res = await apiPost('/admin/api/claim/interactive/submit', {
                  id: session.id,
                  claim_token: session.claim_token,
                  captcha_param: captchaVerifyParam,
                });
              }
              if (res.ok) {
                const detail = res.available_points
                  ? (res.message + '（当前可用积分：' + res.available_points + '）')
                  : (res.message || '今日每日积分领取成功');
                window.setTimeout(() => {
                  destroyCaptcha();
                  finishCurrent(true, '已领取', '✅ ' + detail, 'ok');
                }, 0);
                return { captchaResult: true, bizResult: true };
              }
              if (res.continue_verification) {
                state.submitting = false;
                state.reinitializing = true;
                setStatus('需要滑块验证：请在弹出的验证框中拖动滑块完成验证…', 'warn');
                return { captchaResult: false, bizResult: false };
              }
              window.setTimeout(() => {
                destroyCaptcha();
                finishCurrent(false, '失败', res.message || '领取失败，请重试或前往官网手动领取', 'err');
              }, 0);
              return { captchaResult: true, bizResult: false };
            } catch (err) {
              window.setTimeout(() => {
                destroyCaptcha();
                finishCurrent(false, '失败', '提交失败：' + (err?.message || err), 'err');
              }, 0);
              return { captchaResult: true, bizResult: false };
            } finally {
              if (!state.reinitializing) state.submitting = false;
            }
          },
          onBizResultCallback: () => {},
          onClose: (reason) => {
            if (seq !== state.seq || state.submitting || state.reinitializing) return;
            if (reason === 'userDismiss' || !reason) {
              setStatus('已关闭验证弹窗，可点击「点击验证并领取」重新触发。', 'warn');
              $('startBtn').disabled = false;
              $('retryBtn').hidden = false;
            }
          },
          onError: (err) => {
            if (seq !== state.seq || state.submitting) return;
            const msg = err?.message || err?.msg || (typeof err === 'string' ? err : '验证码组件报错');
            setStatus('验证组件异常：' + msg + '（可点击重新准备，或前往官网手动领取）', 'err');
            $('startBtn').disabled = true;
            $('retryBtn').hidden = false;
          },
        });
      } catch (err) {
        if (!settled) {
          settled = true;
          window.clearTimeout(timer);
          reject(err);
        }
      }
    });

    const waitMs = WARMUP_MS - (Date.now() - state.initializedAt);
    if (waitMs > 0) {
      setStatus('验证组件已加载，正在预热（约 2 秒）…');
      await new Promise((r) => window.setTimeout(r, waitMs));
    }
    if (seq !== state.seq) return;
    $('startBtn').disabled = false;
    $('startBtn').textContent = '点击验证并领取 (+' + (session.points || 300) + ' 积分)';
    $('retryBtn').hidden = false;
    setStatus('准备就绪：请点击下方绿色按钮触发验证（如弹出滑块请拖动完成）。', 'ok');
  }

  async function prepareCurrent() {
    const cur = state.queue[state.index];
    if (!cur) {
      $('progressBadge').textContent = '无待领账号';
      $('acctName').textContent = '当前没有待验证领取的小浣熊账号';
      $('acctMeta').textContent = '所有已启用的小浣熊账号今日均已领取';
      setStatus('今日无需操作，可以直接关闭本窗口。', 'ok');
      $('startBtn').disabled = true;
      $('retryBtn').hidden = true;
      $('nextBtn').hidden = true;
      return;
    }
    const seq = ++state.seq;
    state.submitting = false;
    state.reinitializing = false;
    state.session = null;
    destroyCaptcha();
    $('startBtn').disabled = true;
    $('retryBtn').hidden = true;
    $('nextBtn').hidden = true;
    $('progressBadge').textContent = (state.index + 1) + ' / ' + state.queue.length;
    $('acctName').textContent = cur.name || cur.id;
    $('acctMeta').textContent = '正在向商汤上游查询今日领取状态并准备令牌…';
    setStatus('正在准备领取令牌…');
    renderQueue();

    try {
      const sess = await apiPost('/admin/api/claim/interactive/prepare', { id: cur.id });
      if (seq !== state.seq) return;
      cur.name = sess.account || cur.name || cur.id;
      $('acctName').textContent = cur.name;
      $('acctMeta').textContent = (sess.business_date ? ('业务日 ' + sess.business_date + ' · ') : '') + '每日积分 +' + (sess.points || 300);
      if (sess.already_claimed) {
        finishCurrent(true, '今日已领', '✅ ' + (sess.message || '今日每日积分已领取'), 'ok');
        return;
      }
      state.session = sess;
      await initCaptchaForSession(sess, seq);
    } catch (err) {
      if (seq !== state.seq) return;
      finishCurrent(false, '失败', '准备失败：' + (err?.message || err), 'err');
    }
  }

  $('startBtn').addEventListener('click', () => {
    if (!state.session || !state.instance) return;
    $('startBtn').disabled = true;
    setStatus('正在触发阿里云验证，请稍候…');
    const trigger = $('captcha-trigger');
    if (trigger && typeof trigger.click === 'function') {
      trigger.click();
    } else if (typeof state.instance.show === 'function') {
      state.instance.show();
    }
  });

  $('retryBtn').addEventListener('click', () => { void prepareCurrent(); });
  $('nextBtn').addEventListener('click', () => {
    if (state.index + 1 < state.queue.length) {
      state.index += 1;
      void prepareCurrent();
    }
  });
  $('closeBtn').addEventListener('click', () => {
    destroyCaptcha();
    window.close();
  });

  async function boot() {
    const params = new URLSearchParams(window.location.search);
    const rawIds = (params.get('ids') || params.get('id') || '').split(',').map((s) => s.trim()).filter(Boolean);
    let accountMap = new Map();
    try {
      const resp = await fetch('/admin/api/state', { credentials: 'same-origin', headers: { 'Accept': 'application/json' } });
      if (resp.ok) {
        const st = await resp.json();
        (st.accounts || []).forEach((a) => accountMap.set(a.id, a));
        if (!rawIds.length) {
          (st.accounts || []).forEach((a) => {
            if (a.interactive_claim_supported && a.enabled && !a.claimed_today) rawIds.push(a.id);
          });
        }
      }
    } catch {}
    state.queue = rawIds.map((id) => {
      const a = accountMap.get(id);
      return { id, name: a?.name || id };
    });
    await prepareCurrent();
  }

  void boot();
})();
</script>
</body>
</html>
`
