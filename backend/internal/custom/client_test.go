package custom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
)

func TestChannelDestinations(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "0.0.0.0", "100.64.1.1", "10.1.1.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "198.18.0.5", "198.51.100.2", "224.0.0.1", "255.255.255.255", "[::]", "[::1]", "[::ffff:10.0.0.1]", "[fc00::1]", "[fe80::2]", "[2001:db8::8]", "[2002:a00:1::1]", "[64:ff9b::a00:1]", "[ff02::1]", "api.example.com:8443", "name:pass@api.example.com", "api.example.com/a?x", "api.example.com/v1#x", "api.example.com/v1//v2", "api.example.com/v1/../", "api.example.com/%2f", "api.example.com/V1/Models/", "api.example.com/chat/completions", "localhost"} {
		if _, err := apiBase("https://" + host); err == nil {
			t.Error(host)
		}
	}
	if _, err := apiBase("http://api.example.com"); err == nil {
		t.Fatal("allowed HTTP")
	}
	for _, host := range []string{"api.example.com", "1.1.1.1", "[2606:4700:4700::1111]"} {
		if got, err := apiBase("https://" + host + ":443/p/v1/"); err != nil || got != "https://"+host+"/p/v1" {
			t.Fatal(got, err)
		}
	}
}
func TestChannelRebinding(t *testing.T) {
	lookups, calls := 0, 0
	connect := publicDial(func(context.Context, string, string) ([]netip.Addr, error) {
		lookups++
		ips := []netip.Addr{netip.MustParseAddr("1.1.1.1")}
		if lookups > 1 {
			ips = append(ips, netip.MustParseAddr("::ffff:127.0.0.1"))
		}
		return ips, nil
	}, func(_ context.Context, _, addr string) (net.Conn, error) {
		calls++
		if addr != "1.1.1.1:443" {
			t.Fatal(addr)
		}
		return nil, net.ErrClosed
	})
	for _, want := range []error{net.ErrClosed, errDestination} {
		if _, err := connect(t.Context(), "tcp", "api.example.com:443"); !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	if calls != 1 || lookups != 2 {
		t.Fatal(calls, lookups)
	}
}

// Use the test certificate for example.com. The only socket opened is local.
func fixture(t *testing.T, handler http.HandlerFunc) (*Client, json.RawMessage) {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	c := New()
	tr := c.http.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.DialContext == nil {
		t.Fatal("indirect transport")
	}
	tr.TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		if addr != "example.com:443" {
			t.Errorf("unexpected dial %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", s.Listener.Addr().String())
	}
	raw, err := c.ConfigureChannel("c_a", "https://example.com/v1/", "fixture-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, raw
}
func TestChannelCatalogAndStream(t *testing.T) {
	var requests atomic.Int32
	c, raw := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Host != "example.com" || r.TLS.ServerName != "example.com" || r.Header.Get("Authorization") != "Bearer fixture-secret" || r.Header.Get("Cookie") != "" {
			t.Error("bad host or credentials")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"org/foo"},{"id":"org/foo"}]}`)
		case "POST /v1/chat/completions":
			var body struct {
				Model  string
				Stream bool
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "org/foo" || !body.Stream {
				t.Error(body)
			}
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"refusal":"declined"},"finish_reason":"stop"}]}`)
			_, _ = fmt.Fprint(w, "\ndata: [DONE]\n\n")
		default:
			t.Error(r.URL.Path)
		}
	})
	models, err := c.Models(t.Context(), raw)
	if err != nil || len(models) != 1 || models[0].ID != "custom/c_a/org/foo" || models[0].Context != 0 || models[0].ToolCalling != "" {
		t.Fatal(models, err)
	}
	var result string
	err = c.Stream(t.Context(), raw, provider.Request{Model: "org/foo", Body: []byte(`{"model":"public","messages":[{"role":"user","content":"hi"}]}`)}, func(b []byte) error { result += string(b); return nil })
	if err != nil || !strings.Contains(result, "declined") || requests.Load() != 2 {
		t.Fatal(err, result)
	}
	if _, err := c.ConfigureChannel("c_a", "https://new.example.com", "key", raw); err == nil {
		t.Fatal("redirected credential")
	}
	ctx := (&egress.Pool{}).Bind(t.Context(), "a", "proxy", nil)
	if _, err := c.Models(ctx, raw); err == nil || requests.Load() != 2 {
		t.Fatal("proxy bypass")
	}
}
func TestChannelRejectsBadResponses(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{302, ""}, {401, "fixture-secret"}, {200, `{"data":null}`}, {200, `{"error":"fixture-secret","data":[]}`}, {200, `{"data":[{"id":"<script>"}]}`}, {200, `{"data":[{"id":"fixture-secret"}]}`}, {200, strings.Repeat(" ", 2<<20) + `{"data":[]}`}, {200, `{"data":[` + strings.Repeat(`{"id":"test"},`, 2048) + `{"id":"x"}]}`},
	} {
		var calls atomic.Int32
		c, raw := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "https://example.com/other")
			w.WriteHeader(tc.code)
			_, _ = fmt.Fprint(w, tc.body)
		})
		_, err := c.Models(t.Context(), raw)
		if err == nil || strings.Contains(err.Error(), "fixture-secret") || strings.Contains(err.Error(), "https://") || calls.Load() != 1 {
			t.Fatal(tc.code, err)
		}
	}
}
func TestChannelCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c, raw := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	})
	if _, err := c.Models(ctx, raw); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
