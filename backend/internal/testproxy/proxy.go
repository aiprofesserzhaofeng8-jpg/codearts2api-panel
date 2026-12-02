// Package testproxy provides loopback-only proxy fixtures for adapter contract tests.
package testproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"codearts2api/internal/config"
	"codearts2api/internal/egress"
)

// Via forwards HTTP to a loopback fixture. HTTPS CONNECT records the destination
// and rejects it, allowing fixed-host signed clients to exercise their actual dial path offline.
func Via(t *testing.T) context.Context {
	t.Helper()
	var seen atomic.Int32
	base := &http.Transport{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.Method == "CONNECT" {
			w.WriteHeader(407)
			return
		}
		ip := net.ParseIP(r.URL.Hostname())
		if !ip.IsLoopback() {
			t.Error("expected loopback upstream")
			w.WriteHeader(502)
			return
		}
		req := r.Clone(r.Context())
		req.RequestURI = ""
		req.Header.Del("Proxy-Authorization")
		resp, err := base.RoundTrip(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		for k, values := range resp.Header {
			for _, v := range values {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(func() {
		srv.Close()
		base.CloseIdleConnections()
		if seen.Load() == 0 {
			t.Error("adapter bypassed account proxy")
		}
	})
	p := &config.EgressProxy{ID: "fixture", Name: "fixture", Protocol: "http", Host: "127.0.0.1", Port: srv.Listener.Addr().(*net.TCPAddr).Port, Enabled: true, Revision: 1}
	return new(egress.Pool).Bind(t.Context(), "account", p.ID, p)
}
