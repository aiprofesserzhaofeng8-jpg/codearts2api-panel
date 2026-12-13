package kiro

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/config"
	"codearts2api/internal/egress"
)

func TestDefaultTransportsOverHTTPS(t *testing.T) {
	for _, http2 := range []bool{true, false} {
		protocol := "HTTP/1.1"
		if http2 {
			protocol = "HTTP/2.0"
		}
		for _, route := range []string{"inherited", "explicit-direct", "connect-proxy"} {
			t.Run(protocol+"/"+route, func(t *testing.T) {
				var controls, generations atomic.Int32
				up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					if r.Proto != protocol {
						t.Errorf("upstream protocol = %s, want %s", r.Proto, protocol)
					}
					switch r.URL.Path {
					case "/metadata":
						controls.Add(1)
						_, _ = io.WriteString(w, `{}`)
					case "/generateAssistantResponse":
						generations.Add(1)
						_, _ = w.Write(eventFrame("assistantResponseEvent", `{"content":"tls-fixture"}`))
					default:
						t.Errorf("unexpected upstream path: %s", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				up.EnableHTTP2 = http2
				up.Config.ErrorLog = log.New(io.Discard, "", 0)
				up.StartTLS()
				t.Cleanup(up.Close)

				c := New()
				roots := x509.NewCertPool()
				roots.AddCert(up.Certificate())
				// Add trust after New has cloned the default transport. Replacing
				// the client with up.Client() would hide the HTTP/2 clone regression.
				for _, tr := range []*http.Transport{c.transport, c.streamTransport} {
					if tr.TLSClientConfig == nil {
						tr.TLSClientConfig = &tls.Config{}
					}
					tr.TLSClientConfig.RootCAs = roots
					t.Cleanup(tr.CloseIdleConnections)
				}
				c.Regions["us-east-1"] = Region{Runtime: up.URL}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				pool := new(egress.Pool)
				var connects *atomic.Int32
				switch route {
				case "explicit-direct":
					ctx = pool.BindRoute(ctx, "fixture-account", "", nil, true)
				case "connect-proxy":
					var proxy *httptest.Server
					proxy, connects = tlsConnectProxy(t, up.Listener.Addr().String())
					ctx = pool.Bind(ctx, "fixture-account", "fixture-proxy", &config.EgressProxy{
						ID: "fixture-proxy", Name: "fixture", Protocol: "http", Host: "127.0.0.1",
						Port: proxy.Listener.Addr().(*net.TCPAddr).Port, Enabled: true,
					})
				}

				resp, err := c.request(ctx, http.MethodGet, up.URL+"/metadata", Credentials{}, "", nil)
				if err != nil {
					t.Fatalf("control request: %v", err)
				}
				_, err = readJSON(resp)
				if err != nil {
					t.Fatalf("control response: %v", err)
				}
				var output bytes.Buffer
				err = c.Stream(ctx, rawJSON(fixtureOAuth()), timeoutRequest(), func(chunk []byte) error {
					_, err := output.Write(chunk)
					return err
				})
				if err != nil || !bytes.Contains(output.Bytes(), []byte("tls-fixture")) {
					t.Fatalf("generation: %v; output=%q", err, output.String())
				}
				if controls.Load() != 1 || generations.Load() != 1 {
					t.Fatalf("upstream calls: controls=%d generations=%d", controls.Load(), generations.Load())
				}
				if connects != nil && connects.Load() != 2 {
					t.Fatalf("CONNECT calls = %d, want separate control and generation connections", connects.Load())
				}
			})
		}
	}
}

// tlsConnectProxy tunnels only to the local test server and leaves TLS/ALPN
// negotiation to the real Kiro transports and the HTTPS upstream.
func tlsConnectProxy(t *testing.T, target string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != target {
			t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		upstream, err := net.DialTimeout("tcp", target, time.Second)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		// The copy loops also close both ends to unblock their peers.
		defer func() { _ = upstream.Close() }()
		client, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = client.Close() }()
		t.Cleanup(func() { _ = client.Close(); _ = upstream.Close() })
		calls.Add(1)
		if _, err = buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			t.Error(err)
			return
		}
		if err = buffered.Flush(); err != nil {
			t.Error(err)
			return
		}
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(upstream, buffered)
			_ = upstream.Close()
			close(done)
		}()
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
		<-done
	}))
	t.Cleanup(proxy.Close)
	return proxy, &calls
}
