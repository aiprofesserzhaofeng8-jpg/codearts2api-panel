package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/gateway"
	"codearts2api/internal/provider"
)

func TestStructuredRealHeaderTimeout(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer upstream.Close()
	tr := &http.Transport{ResponseHeaderTimeout: 20 * time.Millisecond}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, upstream.URL+"?P5_URL_QUERY", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, cause := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if cause == nil {
		t.Fatal("expected header timeout")
	}
	failure := provider.NewTransportError("Kiro", cause)
	if failure.FailureKind() != "response_header_timeout" || !errors.Is(failure, cause) {
		t.Fatalf("header timeout lost: kind=%s", failure.FailureKind())
	}
	s := newTestServer(t, 1, 1)
	var logs eventBuffer
	s.Logger = logs.logger()
	a := gateway.RetryAttempt{Context: withUsageCapture(t.Context(), "chat"), Account: &accounts.Account{ID: "fixture", Provider: provider.Kiro}, Model: "fixture"}
	d := &accountRetryDriver{s: s}
	decision := d.Failed(a, failure)
	if decision != (gateway.RetryDecision{Backoff: true}) {
		t.Fatalf("retry changed: %+v", decision)
	}
	s.attemptFailed(a, failure, 1, decision)
	rows := logs.rows(t)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	checkEvent(t, rows[0], map[string]any{"event": "upstream_attempt_failed", "error_class": "header_timeout", "decision": "backoff", "platform": "kiro"})
}

func TestStructuredAttemptErrorCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{"provider", &provider.Error{Status: 400, Code: "Validation.Error:v1_bad-request", Message: "P5_ERROR_BODY"}, "Validation.Error:v1_bad-request"},
		{"wrapped", fmt.Errorf("P5_ERROR_BODY: %w", &provider.Error{Status: 400, Code: "invalid_request"}), "invalid_request"},
		{"empty", &provider.Error{Status: 400, Message: "P5_ERROR_BODY"}, ""},
		{"length64", &provider.Error{Status: 400, Code: strings.Repeat("A", 64)}, strings.Repeat("A", 64)},
		{"long", &provider.Error{Status: 400, Code: strings.Repeat("A", 65)}, ""},
		{"space", &provider.Error{Status: 400, Code: "invalid P5_ERROR_BODY"}, ""},
		{"newline", &provider.Error{Status: 400, Code: "invalid\nP5_ERROR_BODY"}, ""},
		{"url", &provider.Error{Status: 400, Code: "https://fixture.invalid/P5_URL_QUERY"}, ""},
		{"unicode", &provider.Error{Status: 400, Code: "参数错误"}, ""},
		{"native", &codearts.UpstreamError{Status: 400, Message: `{"error_code":"TM.00001050","error_msg":"P5_ERROR_BODY"}`}, "TM.00001050"},
		{"native prefix", &codearts.UpstreamError{Status: 400, Message: "TM.00001050: P5_ERROR_BODY"}, "TM.00001050"},
		{"native body", &codearts.UpstreamError{Status: 400, Message: "P5_ERROR_BODY"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs eventBuffer
			s := &Server{Logger: logs.logger()}
			a := gateway.RetryAttempt{Context: withUsageCapture(t.Context(), "chat"), Account: &accounts.Account{ID: "fixture"}, Model: "fixture"}
			decision := gateway.RetryDecision{Stop: true}
			var upstream *provider.Error
			if errors.As(tc.err, &upstream) {
				decision = (&accountRetryDriver{s: s}).Failed(a, tc.err)
				if decision != (gateway.RetryDecision{Stop: true}) {
					t.Fatalf("400 decision changed: %+v", decision)
				}
			}
			s.attemptFailed(a, tc.err, 1, decision)
			rows := logs.rows(t)
			if len(rows) != 1 {
				t.Fatal(rows)
			}
			if got, ok := rows[0]["code"]; tc.code == "" && ok || tc.code != "" && got != tc.code {
				t.Fatalf("code=%v present=%v", got, ok)
			}
			checkEvent(t, rows[0], map[string]any{"decision": "stop", "status": 400.0})
			if _, ok := rows[0]["Message"]; ok {
				t.Fatal("message leaked")
			}
		})
	}
}

func TestTimeoutLogOtherKindsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		err   error
		class string
	}{
		{context.Canceled, "canceled"},
		{context.DeadlineExceeded, "deadline"},
		{provider.NewTransportError("fixture", context.Canceled), "canceled"},
		{provider.NewTransportError("fixture", context.DeadlineExceeded), "deadline"},
		{provider.NewTransportError("fixture", errors.New("P5_ERROR_BODY")), "transport"},
	} {
		class, _ := failureClass(tc.err)
		if class != tc.class {
			t.Fatalf("class=%s want=%s", class, tc.class)
		}
	}
}

func TestKiroHTTPHeaderTimeoutLog(t *testing.T) {
	var calls atomic.Int32
	s, key, client := nativeKiroServer(t, func(_ http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	tr := client.HTTP.Transport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 20 * time.Millisecond
	client.HTTP.Transport = tr
	defer tr.CloseIdleConnections()
	addKiro(t, s, client, "us-east-1", true)
	var logs eventBuffer
	s.Logger = logs.logger()
	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/kmodel","messages":[{"role":"user","content":"P5_PRIVATE_PROMPT"}]}`)
	if w.Code < 400 || calls.Load() != 1 {
		t.Fatalf("status=%d calls=%d", w.Code, calls.Load())
	}
	rows := logs.rows(t)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	// The existing gateway stops after the configured single attempt.
	checkEvent(t, rows[0], map[string]any{"event": "upstream_attempt_failed", "platform": "kiro", "error_class": "header_timeout", "decision": "stop"})
}
