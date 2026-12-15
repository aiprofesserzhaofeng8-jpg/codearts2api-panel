package teleagent

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
)

type rewardTransport func(*http.Request) (*http.Response, error)

func (f rewardTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRewardFailureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name          string
		failAt        int
		failure       error
		want          string
		calls, claims int
	}{
		{"preflight", 1, &net.DNSError{Err: "SECRET", Name: "PRIVATE_HOST"}, "查询签到状态失败（dns_error）", 1, 0},
		{"submit", 2, io.EOF, "提交领取失败（eof）", 3, 1},
		{"recheck", 3, syscall.ECONNRESET, "已提交领取，复查失败（connection_reset）", 3, 1},
		{"tls", 1, tls.RecordHeaderError{Msg: "SECRET"}, "查询签到状态失败（tls_error）", 1, 0},
		{"unknown", 2, errors.New("SECRET"), "提交领取失败（connection_error）", 3, 1},
		{"both", 2, io.EOF, "提交领取失败（eof）。TeleAgent 复查失败（connection_reset）", 3, 1},
		{"confirmed", 2, io.ErrUnexpectedEOF, "", 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New()
			c.Origin = "https://PRIVATE_HOST.invalid"
			calls, claims := 0, 0
			c.HTTP.Transport = rewardTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != DailyStatusPath {
					claims++
				}
				if calls == tc.failAt {
					return nil, tc.failure
				}
				if tc.name == "both" && calls == 3 {
					return nil, syscall.ECONNRESET
				}
				body := dailyFixture(tc.name == "confirmed" && calls == 3, 100)
				if calls == 2 {
					body = `{"code":200}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			result, err := c.ClaimDaily(t.Context(), raw(fixture()))
			if calls != tc.calls || claims != tc.claims {
				t.Fatalf("calls=%d claims=%d", calls, claims)
			}
			if tc.want == "" {
				if err != nil || !result.Confirmed() {
					t.Fatal(result, err)
				}
				return
			}
			if result.Confirmed() || !errors.Is(err, tc.failure) {
				t.Fatalf("lost failure: %v, %v", result, err)
			}
			if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "PRIVATE_HOST") {
				t.Fatalf("unexpected result: %v, %v", result, err)
			}
		})
	}
}
