package codearts

import (
	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"codearts2api/internal/testproxy"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestAccountProxyConnect(t *testing.T) {
	_, err := NewClient().FetchBuiltinModels(testproxy.Via(t), &Session{AccessKey: "a", SecretKey: "b"})
	if egress.Failure(err) == nil {
		t.Fatalf("expected CONNECT proxy failure, got %v", err)
	}
}

func TestSignedAccountsUseIndependentProxies(t *testing.T) {
	client := NewClient()
	pool := new(egress.Pool)
	var work sync.WaitGroup
	for _, id := range []string{"first", "second"} {
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Host != "origin.fixture.invalid" || !strings.Contains(r.Header.Get("Authorization"), " Access="+id+",") {
				t.Error("signed account sent to wrong proxy")
			}
			fmt.Fprint(w, id)
		}))
		t.Cleanup(proxy.Close)
		route := &config.EgressProxy{ID: id, Name: id, Enabled: true, Protocol: "http", Host: "127.0.0.1", Port: proxy.Listener.Addr().(*net.TCPAddr).Port, Revision: 1}
		ctx := pool.Bind(t.Context(), id, id, route)
		work.Go(func() {
			resp, err := client.do(ctx, &Session{AccessKey: id, SecretKey: "synthetic"}, "GET", "http://origin.fixture.invalid", "/check", nil, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil || string(raw) != id {
				t.Error("incorrect signed response", err)
			}
		})
	}
	work.Wait()
}
