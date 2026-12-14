package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

// The socket alone cannot distinguish a wildcard listener from a loopback
// listener. Match the configured server, accepted socket and browser origin.
func raccoonReturnURL(r *http.Request) string {
	srv, _ := r.Context().Value(http.ServerContextKey).(*http.Server)
	local, _ := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || peer != "127.0.0.1" || srv == nil || local == nil || local.Port < 1024 || local.Port > 65535 || local.IP.String() != "127.0.0.1" || local.String() != r.Host || srv.Addr != r.Host || r.TLS != nil {
		return ""
	}
	for name := range r.Header {
		key := strings.ToLower(name)
		if key == "forwarded" || key == "via" || key == "x-real-ip" || strings.HasPrefix(key, "x-forwarded-") {
			return ""
		}
	}
	origin := "http://" + r.Host
	if r.Method == "POST" && r.Header.Get("Origin") != origin {
		return ""
	}
	return origin + "/auth/callback"
}

func loginBinding(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	return hex.EncodeToString(digest[:])
}

// The cross-site navigation carries no Strict cookie. This page cannot
// exchange a code or write an account. The subsequent POST requires admin auth.
func serveRaccoonCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || raccoonReturnURL(r) == "" {
		http.NotFound(w, r)
		return
	}
	consoleHeaders(w.Header(), "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>商汤小浣熊 · CodeArts2API</title><main><h1>商汤小浣熊</h1><p role="status">正在返回面板…</p></main><script src="/assets/raccoon-return.js"></script></html>`))
}
