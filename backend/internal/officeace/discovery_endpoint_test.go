package officeace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"codearts2api/internal/provider"
)

func TestDiscoveredMaaSBase(t *testing.T) {
	const host = "api.modelarts-maas.com"
	for _, tc := range []struct {
		raw      string
		official bool
	}{
		{host, true}, {host + "/", true}, {host + "/v2", true}, {host + "/v2/", true},
		{DefaultMaaSBase, true}, {DefaultMaaSBase + "/", true}, {DefaultMaaSBase + "/v2", true}, {DefaultMaaSBase + "/v2/", true},
		{"http://" + host, true}, {"http://" + host + "/v2/", true},
		{"https://other.invalid", false}, {"http://other.invalid", false}, {"https://cn." + host, false}, {"http://cn." + host, false},
		{DefaultMaaSBase + ":443", false}, {DefaultMaaSBase + "/v2/v2", false}, {DefaultMaaSBase + "?region=cn", false},
		{"  HTTPS://API.MODELARTS-MAAS.COM/  ", false}, {DefaultMaaSBase + "/v2//", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != PermissionPath {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				if err := json.NewEncoder(w).Encode(map[string]any{"model_info": map[string]string{"model_api_url_base": tc.raw}}); err != nil {
					t.Error(err)
				}
			}))
			defer cloud.Close()
			c := New()
			c.CloudBase = cloud.URL
			info, err := c.fetchModelInfo(t.Context(), Credentials{AccessKeyID: "ak", SecretAccessKey: "sk", SecurityToken: "sts"})
			if err != nil {
				t.Fatal(err)
			}
			target, err := c.maasBase(Credentials{MaaSBaseURL: info.BaseURL})
			if tc.official {
				if info.BaseURL != DefaultMaaSBase || target != DefaultMaaSBase+"/v2" || err != nil {
					t.Fatalf("discovered %q, target %q, err %v", info.BaseURL, target, err)
				}
			} else {
				var pe *provider.Error
				if info.BaseURL != tc.raw || !errors.As(err, &pe) || pe.Status != 400 || pe.Message != "OfficeAce: 模型网关地址不是受信任的官方端点" {
					t.Fatalf("discovered %q, err %v", info.BaseURL, err)
				}
			}
		})
	}
}

func TestDiscoveredMaaSRequestTargets(t *testing.T) {
	for _, discovered := range []string{"https://api.modelarts-maas.com/v2/", "http://api.modelarts-maas.com"} {
		t.Run(discovered, func(t *testing.T) { discoveredMaaSRequestTargets(t, discovered) })
	}
}

// The discovered value never selects the scheme or host: requests always use
// the configured MaaSBase (HTTPS official in production) plus one /v2.
func discoveredMaaSRequestTargets(t *testing.T, discovered string) {
	t.Helper()
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, basic := r.BasicAuth(); basic {
			t.Error("model credentials sent to discovery service")
		}
		switch r.URL.Path {
		case PermissionPath:
			_, _ = fmt.Fprintf(w, `{"subscription":{"model_info":{"model_api_url_base":%q,"model_auth_info":{"model_app_key":"model-key","model_app_secret":"model-secret"}}}}`, discovered)
		case TokenRatesPath:
			_, _ = fmt.Fprint(w, `[{"model_name":"glm-5.3","cost_coefficient":1}]`)
		default:
			t.Errorf("unexpected cloud path %s", r.URL.Path)
		}
	}))
	defer cloud.Close()
	calls := make(chan string, 2)
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			t.Error("model request did not use TLS")
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "model-key" || pass != "model-secret" {
			t.Error("missing expected model credentials")
		}
		calls <- r.Method + " " + r.Host + r.URL.RequestURI()
		switch r.URL.Path {
		case "/v2/models":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"glm-5.3"}]}`)
		case "/v2/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer gateway.Close()
	c := New()
	c.CloudBase, c.SubBase = cloud.URL, cloud.URL
	// Keep the production request URL and Host. Only the socket destination and
	// the certificate name belong to the loopback TLS fixture.
	c.HTTP = gateway.Client()
	transport := c.HTTP.Transport.(*http.Transport)
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		switch addr {
		case "api.modelarts-maas.com:443":
			addr = gateway.Listener.Addr().String()
		case cloud.Listener.Addr().String():
		default:
			return nil, fmt.Errorf("unexpected outbound address %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	raw := json.RawMessage(`{"access_key_id":"ak","secret_access_key":"sk","security_token":"sts"}`)
	if _, err := c.Models(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
	if err := c.Stream(t.Context(), raw, provider.Request{Model: "glm-5.3", Body: []byte(`{"messages":[{"role":"user","content":"hello"}]}`)}, func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	const host = "api.modelarts-maas.com"
	for _, want := range []string{"GET " + host + "/v2/models", "POST " + host + "/v2/chat/completions"} {
		select {
		case got := <-calls:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		default:
			t.Fatalf("missing %q", want)
		}
	}
}

// Production default: a discovered http:// official host is pinned to HTTPS.
func TestDiscoveredHTTPOfficialPinsHTTPS(t *testing.T) {
	c := New()
	target, err := c.maasBase(Credentials{MaaSBaseURL: DefaultMaaSBase})
	if err != nil || target != "https://api.modelarts-maas.com/v2" || !strings.HasPrefix(c.MaaSBase, "https://") {
		t.Fatalf("target %q, base %q, err %v", target, c.MaaSBase, err)
	}
}
