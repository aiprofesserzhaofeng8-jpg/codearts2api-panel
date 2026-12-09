package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

type eventBuffer struct{ bytes.Buffer }

func (b *eventBuffer) logger() *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) }
func (b *eventBuffer) rows(t *testing.T) []map[string]any {
	t.Helper()
	for _, secret := range []string{"P5_PRIVATE_PROMPT", "P5_SEARCH_KEY", "P5_REFRESH_TOKEN", "P5_SEARCH_WORD", "P5_ERROR_BODY", "P5_URL_QUERY", "P5_ACCOUNT_EMAIL"} {
		if strings.Contains(b.String(), secret) {
			t.Fatal("sensitive marker in event buffer")
		}
	}
	var rows []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(b.Bytes()), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		t.Log(string(line))
		rows = append(rows, row)
	}
	return rows
}
func checkEvent(t *testing.T, row, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if row[k] != v {
			t.Fatalf("field %s = %v, want %v", k, row[k], v)
		}
	}
}

func TestStructuredRetryDecisions(t *testing.T) {
	until := time.Now().Add(time.Minute).Unix()
	unavailable := &provider.Error{Status: 503, Message: "P5_ERROR_BODY"}
	limited := &provider.Error{Status: 429, RetryAt: until}
	auth := &provider.Error{Status: 401, AccountFault: true}
	type failure struct {
		class, decision string
		status          int
	}
	for _, tc := range []struct {
		name     string
		results  []error
		failures []failure
		cooldown string
	}{
		{"failover", []error{unavailable, nil}, []failure{{"upstream_5xx", "exclude", 503}}, ""},
		{"two failures", []error{unavailable, &provider.Error{Status: 400}}, []failure{{"upstream_5xx", "exclude", 503}, {"bad_request", "stop", 400}}, ""},
		{"rate limit", []error{limited, limited}, []failure{{"rate_limited", "exclude", 429}, {"rate_limited", "stop", 429}}, "model_cooldown"},
		{"account fault", []error{auth, auth}, []failure{{"auth", "exclude", 401}, {"auth", "stop", 401}}, "account_cooldown"},
		{"cancel", []error{context.Canceled}, []failure{{"canceled", "stop", 0}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t, 2, 2)
			var b eventBuffer
			s.Logger = b.logger()
			ctx, cancel := context.WithCancel(withRoutingModel(withUsageCapture(t.Context(), "chat"), "physical"))
			defer cancel()
			var ids []string
			_, err := s.withAccountRetry(ctx, 3*time.Second, func(ctx context.Context, a *accounts.Account) error {
				resetUsage(ctx)
				if len(ids) >= len(tc.results) {
					t.Fatal("extra upstream attempt")
				}
				result := tc.results[len(ids)]
				ids = append(ids, a.ID)
				if result == context.Canceled {
					cancel()
				}
				return result
			})
			if !errors.Is(err, tc.results[len(tc.results)-1]) || len(ids) != len(tc.results) || len(ids) == 2 && ids[0] == ids[1] {
				t.Fatalf("calls %v, error %v", ids, err)
			}
			rows := b.rows(t)
			// A cooldown transition occurs before the retry decision on the same attempt.
			idx := 0
			next := func() map[string]any {
				t.Helper()
				if idx >= len(rows) {
					t.Fatal("missing event")
				}
				idx++
				return rows[idx-1]
			}
			for i, f := range tc.failures {
				common := map[string]any{"platform": "codearts", "model": "physical", "account_id": ids[i], "attempt": float64(i + 1), "request_id": requestID(ctx), "error_class": f.class}
				if f.status != 0 {
					common["status"] = float64(f.status)
				}
				if tc.cooldown != "" {
					row := next()
					deadline := until
					if tc.cooldown == "account_cooldown" {
						deadline = s.Store.Account(ids[i]).CooldownUntil
					} else if s.Store.ModelHealthSnapshot()[ids[i]]["physical"].CooldownUntil != until {
						t.Fatal("RetryAt differs from stored deadline")
					}
					if deadline <= time.Now().Unix() {
						t.Fatal("inactive cooldown")
					}
					checkEvent(t, row, common)
					checkEvent(t, row, map[string]any{"event": tc.cooldown, "cooldown_until": float64(deadline)})
				}
				row := next()
				checkEvent(t, row, common)
				checkEvent(t, row, map[string]any{"event": "upstream_attempt_failed", "decision": f.decision})
				if ms, ok := row["duration_ms"].(float64); !ok || ms < 0 {
					t.Fatal("missing duration")
				}
				if f.status == 0 && row["status"] != nil {
					t.Fatal("invented HTTP status")
				}
			}
			if idx != len(rows) {
				t.Fatal("unexpected additional event")
			}
		})
	}
}

func TestStructuredChatBadRequest(t *testing.T) {
	calls := 0
	s, key := responseTestServer(t, func(r *http.Request) (*http.Response, error) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(raw, []byte("P5_PRIVATE_PROMPT")) {
			t.Fatal("expected fixture prompt at fake upstream")
		}
		return &http.Response{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("P5_ERROR_BODY")), Request: r}, nil
	})
	var b eventBuffer
	s.Logger = b.logger()
	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"test-model","messages":[{"role":"user","content":"P5_PRIVATE_PROMPT"}]}`)
	rows := b.rows(t)
	if w.Code != 400 || calls != 1 || len(rows) != 1 {
		t.Fatalf("status=%d calls=%d rows=%d", w.Code, calls, len(rows))
	}
	checkEvent(t, rows[0], map[string]any{"event": "upstream_attempt_failed", "status": 400.0, "decision": "stop", "error_class": "bad_request", "attempt": 1.0})
	if rows[0]["request_id"] == "" || rows[0]["request_id"] != w.Header().Get("X-Request-ID") {
		t.Fatal("request id mismatch")
	}
}

type failedRefreshFixture struct{ t *testing.T }

func (f failedRefreshFixture) Normalize(raw json.RawMessage) (json.RawMessage, provider.Identity, error) {
	return raw, provider.Identity{ID: "opaque-id", HasRefresh: true}, nil
}
func (f failedRefreshFixture) Refresh(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if !bytes.Contains(raw, []byte("P5_REFRESH_TOKEN")) {
		f.t.Fatal("refresh did not receive fixture token")
	}
	return nil, &url.Error{Op: "POST", URL: "https://fixture.invalid/refresh?q=P5_URL_QUERY", Err: syscall.ECONNREFUSED}
}
func TestStructuredCredentialFailure(t *testing.T) {
	st := newTestServer(t, 0, 1).Store
	st.UpsertAccount(&accounts.Account{ID: "renew", Provider: provider.WorkBuddy, Name: "P5_ACCOUNT_EMAIL", ExternalID: "opaque-id", Credentials: json.RawMessage(`{"refresh_token":"P5_REFRESH_TOKEN"}`)})
	svc := accounts.NewProviderCredentials(st, func() bool { return true })
	var b eventBuffer
	s := New(st, Dependencies{ProviderCredentials: svc, Logger: b.logger()})
	ctx := withUsageCapture(t.Context(), "chat")
	if _, err := s.ProviderCredentials.Resolve(ctx, "renew", failedRefreshFixture{t}); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatal("fake refresh not reached", err)
	}
	rows := b.rows(t)
	if len(rows) != 1 {
		t.Fatal("expected one refresh failure")
	}
	checkEvent(t, rows[0], map[string]any{"event": "credential_refresh_failed", "account_id": "renew", "platform": provider.WorkBuddy, "request_id": requestID(ctx), "error_class": "transport"})
	for _, k := range []string{"status", "attempt", "model"} {
		if _, ok := rows[0][k]; ok {
			t.Fatal("unavailable field", k)
		}
	}
}

func TestStructuredSearchFailure(t *testing.T) {
	s, key, _, _ := messagesSearchFixture(t, true)
	catalog := s.Store.SearchCatalog()
	id, secret := catalog.Services[0].ID, "P5_SEARCH_KEY"
	if _, err := s.Store.SaveSearchService(id, storage.SearchServicePatch{APIKey: &secret}, catalog.Revision); err != nil {
		t.Fatal(err)
	}
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte("P5_SEARCH_WORD")) || !strings.Contains(r.Header.Get("Authorization"), secret) {
			t.Fatal("unexpected fake upstream request")
		}
		return &http.Response{StatusCode: 401, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("P5_ERROR_BODY")), Request: r}, nil
	})
	var b eventBuffer
	s.Logger = b.logger()
	w := responseRequest(s, key, "/v1/search", `{"query":"P5_SEARCH_WORD"}`)
	rows := b.rows(t)
	if w.Code != 502 || len(rows) != 1 {
		t.Fatalf("status=%d rows=%d", w.Code, len(rows))
	}
	checkEvent(t, rows[0], map[string]any{"event": "external_search_failed", "service_id": id, "provider": "deepseek", "automatic": false, "admin_test": false, "upstream_status": 401.0, "client_status": 502.0, "code": "search_upstream_auth", "class": "http_status"})
	if id, ok := rows[0]["request_id"].(string); !ok || id == "" {
		t.Fatal("missing search request ID")
	}
}

func TestStructuredFailureClasses(t *testing.T) {
	for _, tc := range []struct {
		err    error
		class  string
		status int
	}{
		{idleTimeout(time.Second), "idle_timeout", 0},
		{context.DeadlineExceeded, "deadline", 0},
		{&egress.Error{Name: "route"}, "proxy", 0},
		{&provider.EmptyCompletion{}, "empty_completion", 0},
		{&provider.Error{Status: 403, ContentBlocked: true}, "content_blocked", 403},
		{&codearts.UpstreamError{Status: 400, Message: `{"error_code":"TM.00001050"}`}, "credit_exhausted", 400},
		{&provider.Error{Status: 402, Code: "ServiceQuotaExceededException"}, "credit_exhausted", 402},
		{provider.NewTransportError("fixture", io.EOF), "transport", 0},
		{io.ErrUnexpectedEOF, "transport", 0},
		{errors.New("P5_ERROR_BODY"), "other", 0},
	} {
		class, status := failureClass(tc.err)
		if class != tc.class || status != tc.status {
			t.Fatalf("%T: %s/%d, want %s/%d", tc.err, class, status, tc.class, tc.status)
		}
	}
}

func TestStructuredSameAccountRecovery(t *testing.T) {
	noRecoveryWait(t)
	calls := 0
	s, key, _ := nativeWBServer(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(503)
			_, _ = io.WriteString(w, `{"code":10000,"msg":"P5_ERROR_BODY"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, summaryFixture("output", "stop", 10, 4))
	})
	addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
	if err := s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 2 }); err != nil {
		t.Fatal(err)
	}
	var b eventBuffer
	s.Logger = b.logger()
	w := responseRequest(s, key, "/v1/chat/completions", recoveryBody("/v1/chat/completions", false))
	rows := b.rows(t)
	if w.Code != 200 || calls != 2 || len(rows) != 1 {
		t.Fatalf("status=%d calls=%d events=%d", w.Code, calls, len(rows))
	}
	checkEvent(t, rows[0], map[string]any{"event": "upstream_attempt_failed", "status": 503.0, "attempt": 1.0, "decision": "backoff", "platform": "workbuddy", "request_id": w.Header().Get("X-Request-ID")})
}
