package websearch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
)

// Pin both layers: gateway policy sees the original status, clients keep their existing contract.
func TestExternalPublicErrorsAndDiagnostics(t *testing.T) {
	for _, kind := range []string{"brave", "exa", "tavily", "deepseek", "searxng"} {
		for _, status := range []int{400, 401, 402, 403, 404, 429, 503} {
			t.Run(fmt.Sprintf("%s/%d", kind, status), func(t *testing.T) {
				c := New()
				c.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("private body"))}, nil
				})
				_, err := c.External(t.Context(), kind, "https://fixture.invalid", "test-key", provider.SearchRequest{Query: "test"})
				var public *provider.Error
				want, code, message := 502, "", kind+" 搜索请求失败"
				switch kind {
				case "deepseek":
					code = map[int]string{401: "search_upstream_auth", 402: "search_upstream_balance", 403: "search_upstream_auth", 429: "search_upstream_rate_limit"}[status]
					if code == "" {
						code = "search_upstream_error"
					}
					message = "DeepSeek 搜索服务未能完成请求"
				case "searxng":
					message = fmt.Sprintf("SearXNG 搜索失败（HTTP %d）；请检查服务及 JSON 输出配置", status)
				}
				if status == 429 && (kind == "deepseek" || kind == "searxng") {
					want = 429
				}
				if !errors.As(err, &public) || public.Status != want || public.Message != message || public.Code != code || err.Error() != message {
					t.Fatal(err)
				}
				info := InspectFailure(err)
				d := map[int]time.Duration{401: 5 * time.Minute, 402: 5 * time.Minute, 403: 5 * time.Minute, 429: time.Minute, 503: time.Minute}[status]
				if info.Status != status || info.Class != "http_status" || info.Cooldown() != d {
					t.Fatal(info)
				}
			})
		}
		c := New()
		c.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("invalid"))}, nil
		})
		_, err := c.External(t.Context(), kind, "https://fixture.invalid", "key", provider.SearchRequest{Query: "test"})
		info := InspectFailure(err)
		if info.Status != 200 || info.Class != "invalid_response" || info.Cooldown() != time.Minute {
			t.Fatal(kind, info)
		}
	}
	_, err := New().DeepSeek(t.Context(), "key", provider.SearchRequest{Query: strings.Repeat("a", 129)})
	if info := InspectFailure(err); info.Class != "local_validation" || info.Status != 0 || info.Cooldown() != 0 {
		t.Fatal(info)
	}
}

func TestTransportFailureClasses(t *testing.T) {
	for _, tc := range []struct {
		err      error
		class    string
		cooldown time.Duration
	}{
		{&net.DNSError{}, "dns", time.Minute}, {tls.RecordHeaderError{}, "tls", time.Minute}, {context.DeadlineExceeded, "timeout", time.Minute},
		{syscall.ECONNREFUSED, "refused", time.Minute}, {syscall.ECONNRESET, "reset", time.Minute}, {io.ErrUnexpectedEOF, "eof", time.Minute},
		{errors.New("opaque"), "other", time.Minute}, {&egress.Error{}, "proxy", 0}, {context.Canceled, "canceled", 0},
	} {
		c := New()
		c.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, tc.err })
		for _, kind := range []string{"brave", "exa", "tavily", "deepseek", "searxng"} {
			_, err := c.External(t.Context(), kind, "https://fixture.invalid", "key", provider.SearchRequest{Query: "test"})
			info := InspectFailure(err)
			if info.Status != 0 || info.Class != tc.class || info.Cooldown() != tc.cooldown {
				t.Fatal(kind, tc.class, info)
			}
		}
	}
}
