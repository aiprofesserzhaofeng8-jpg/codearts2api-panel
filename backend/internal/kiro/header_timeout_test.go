package kiro

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
)

func timeoutRequest() provider.Request {
	return provider.Request{Model: "fixture", Body: []byte(`{"messages":[{"role":"user","content":"fixture"}]}`)}
}

func TestDefaultHeaderTimeoutsAndInjectedClient(t *testing.T) {
	c := New()
	if c.transport.ResponseHeaderTimeout != 30*time.Second || c.streamTransport.ResponseHeaderTimeout != 120*time.Second || c.streamTransport == c.transport {
		t.Fatal("incorrect default transports")
	}
	if c.streamClient().Transport != c.streamTransport || c.streamTransport.Proxy == nil || c.streamTransport.TLSHandshakeTimeout != c.transport.TLSHandshakeTimeout {
		t.Fatal("stream transport lost defaults")
	}
	injected := &http.Transport{ResponseHeaderTimeout: time.Second}
	c.HTTP = &http.Client{Transport: injected, Timeout: 2 * time.Second}
	if c.streamClient().Transport != injected || c.streamClient().Timeout != c.HTTP.Timeout {
		t.Fatal("injected client ignored")
	}
}

func TestSeparateHeaderTimeoutsThroughEgress(t *testing.T) {
	for _, proxy := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "proxy"}[proxy], func(t *testing.T) {
			var count atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-time.After(80 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
				if r.URL.Path == "/generateAssistantResponse" {
					_, _ = w.Write(eventFrame("assistantResponseEvent", `{"content":"fixture"}`))
				} else {
					_, _ = io.WriteString(w, `{}`)
				}
			}))
			defer up.Close()
			c := New()
			c.transport.ResponseHeaderTimeout = 20 * time.Millisecond
			c.streamTransport.ResponseHeaderTimeout = time.Second
			defer c.transport.CloseIdleConnections()
			defer c.streamTransport.CloseIdleConnections()
			base := up.URL
			ctx := t.Context()
			if proxy {
				base = "http://kiro.invalid"
				ctx = (&egress.Pool{}).Bind(ctx, "account", "proxy", &config.EgressProxy{ID: "proxy", Name: "fixture", Protocol: "http", Host: "127.0.0.1", Port: up.Listener.Addr().(*net.TCPAddr).Port, Enabled: true})
			}
			c.Regions["us-east-1"] = Region{Runtime: base, Catalog: base, OIDC: base, Social: base}
			// Exercise control first: egress must not reuse its short-timeout
			// transport when the same account subsequently generates.
			resp, err := c.request(ctx, http.MethodGet, base+"/metadata", Credentials{}, "", nil)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if err == nil {
				t.Fatal("control request ignored short timeout")
			}
			var transport *provider.TransportError
			if !proxy && (!errors.As(err, &transport) || transport.FailureKind() != "response_header_timeout") {
				t.Fatal(err)
			}
			if proxy && egress.Failure(err) == nil {
				t.Fatal("proxy error mapping changed")
			}
			frames := 0
			err = c.Stream(ctx, rawJSON(fixtureOAuth()), timeoutRequest(), func([]byte) error { frames++; return nil })
			if err != nil || frames == 0 || count.Load() != 2 {
				t.Fatalf("stream=%v frames=%d calls=%d", err, frames, count.Load())
			}
		})
	}
}

func TestStreamContextDeadlinePrecedesHeaderTimeout(t *testing.T) {
	for _, proxy := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "proxy"}[proxy], func(t *testing.T) {
			entered := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(entered)
				<-r.Context().Done()
			}))
			defer up.Close()
			c := New()
			base := up.URL
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if proxy {
				base = "http://kiro.invalid"
				ctx = (&egress.Pool{}).Bind(ctx, "account", "proxy", &config.EgressProxy{ID: "proxy", Name: "fixture", Protocol: "http", Host: "127.0.0.1", Port: up.Listener.Addr().(*net.TCPAddr).Port, Enabled: true})
			}
			c.Regions["us-east-1"] = Region{Runtime: base}
			err := c.Stream(ctx, rawJSON(fixtureOAuth()), timeoutRequest(), func([]byte) error { t.Error("unexpected output"); return nil })
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			select {
			case <-entered:
			default:
				t.Fatal("upstream was not reached")
			}
		})
	}
}
