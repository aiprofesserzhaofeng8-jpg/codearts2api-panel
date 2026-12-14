package server

import (
	"crypto/rand"
	"net/http"
	"strings"
)

func (s *Server) handleClaimVerification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "仅支持 POST", "invalid_request_error")
		return
	}
	var input struct {
		ID      string `json:"id"`
		Action  string `json:"action"`
		Session string `json:"session_id"`
		Proof   string `json:"proof"`
	}
	if !decodeUserBodyLimit(w, r, &input, 48<<10) {
		return
	}
	prepare := input.Action == "prepare" && input.Session == "" && input.Proof == ""
	submit := input.Action == "submit" && input.Session != "" && len(input.Session) <= 128 && strings.TrimSpace(input.Proof) != "" && len(input.Proof) <= 32768
	if (!prepare && !submit) || input.ID == "" || len(input.ID) > 512 {
		writeErr(w, 400, "验证领取参数无效", "invalid_request_error")
		return
	}
	result := s.Rewards.VerifyDaily(r.Context(), s.rewardOperations(), input.ID, loginBinding(r), input.Session, input.Proof)
	writeJSON(w, 200, result)
}

// Only this trusted window can host the sandbox. The console CSP stays intact.
func serveClaimWindow(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.NotFound(w, r)
		return
	}
	consoleHeaders(w.Header(), "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; frame-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>小浣熊 · Raccoon</title>
<link rel="stylesheet" href="/assets/claim-window.css"><main><small id="progress">RACCOON</small><h1 id="account"></h1><p role="status"></p><div id="challenge"></div><footer><button id="next" hidden></button><button id="close">关闭 / Close</button></footer></main><script src="/assets/claim-window.js"></script></html>`))
}

// No account identifiers or tickets are served here. Enforce an opaque origin
// in the response too, even if a visitor opens the URL outside the iframe.
func serveClaimChallenge(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || r.Header.Get("Sec-Fetch-Dest") != "iframe" {
		http.NotFound(w, r)
		return
	}
	consoleHeaders(w.Header(), "text/html; charset=utf-8")
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'nonce-"+nonce+"' https://*.alicdn.com https://*.aliyuncs.com; style-src 'unsafe-inline' https://*.alicdn.com; img-src data: blob: https://*.alicdn.com https://*.aliyuncs.com; connect-src https://*.aliyuncs.com https://*.alicdn.com https://*.aliyun.com; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	_, _ = w.Write([]byte(`<!doctype html><html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;text-align:center}button{font:600 15px system-ui;background:#fadd75;border:0;border-radius:8px;padding:12px 24px;cursor:pointer}button:disabled{opacity:.55}</style><div id="captcha"></div><button disabled id="verify">…</button><script nonce="` + nonce + `" src="/assets/claim-challenge.js"></script></html>`))
}
