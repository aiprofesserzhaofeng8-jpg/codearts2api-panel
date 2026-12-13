package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"codearts2api/internal/accounts"
	"codearts2api/internal/cline"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

func TestClineErrorFinishAtGateway(t *testing.T) {
	const source = "deepseek/deepseek-v4-flash"
	const model = "cline/global/" + source
	const message = "Cline 返回了无效或不完整的响应"
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stream=%t", strings.TrimPrefix(path, "/v1/"), stream), func(t *testing.T) {
				var calls atomic.Int32
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"partial-text"}}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"error"}]}

data: [DONE]

`)
				}))
				defer up.Close()

				s := adminTestServerWithKeys(t, []string{"fixture"})
				c := cline.New()
				c.Origin = up.URL
				s.Providers = provider.NewRegistry()
				if err := s.Providers.Register(c); err != nil {
					t.Fatal(err)
				}
				// Leave a second eligible account and an unused attempt for a possible replay.
				ids := []string{"first", "second"}
				for _, id := range ids {
					raw, identity, err := c.Normalize(json.RawMessage(fmt.Sprintf(`{"api_key":"fixture-%s","scope":"global"}`, id)))
					if err != nil {
						t.Fatal(err)
					}
					s.Store.UpsertAccount(&accounts.Account{ID: id, Provider: provider.Cline, Scope: identity.Scope,
						ExternalID: identity.ID, Credentials: raw, Enabled: true})
				}
				if err := s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 2 }); err != nil {
					t.Fatal(err)
				}
				s.Reg.ReplaceProvider(provider.Cline, "global", []provider.Model{{ID: source}})
				grantFixtureAccounts(t, s.Store)
				_ = s.Handler()
				markModelsFresh(s)
				body := map[string]any{"model": model, "stream": stream}
				if path == "/v1/responses" {
					body["input"] = "fixture"
				} else {
					body["messages"] = []map[string]string{{"role": "user", "content": "fixture"}}
					body["max_tokens"] = 64
				}
				w := responseRequest(s, s.Store.Keys()[0].Key, path, string(mustJSON(body)))
				out := w.Body.String()
				wantAttempts := 2 // Buffered output is not committed and can fail over.
				if stream {
					wantAttempts = 1
					if w.Code != 200 || !strings.Contains(out, "partial-text") {
						t.Fatalf("missing partial output or stream error: %d %s", w.Code, out)
					}
				} else if w.Code != 502 || strings.Contains(out, "partial-text") {
					t.Fatalf("unexpected buffered failure: %d %s", w.Code, out)
				}
				checkClineFinishError(t, path, out, stream, message)
				logs := s.Store.Logs(2)
				if int(calls.Load()) != wantAttempts || len(logs) != 1 || logs[0].Attempts != wantAttempts || logs[0].Status != 502 {
					t.Fatalf("calls=%d want=%d log count=%d", calls.Load(), wantAttempts, len(logs))
				}
				health := s.Store.ModelHealthSnapshot()
				failed := 0
				for _, id := range ids {
					h := health[id][model]
					if h.Failures != 0 {
						failed++
						if h.Failures != 1 || h.CooldownUntil == 0 {
							t.Fatalf("unexpected model penalty: %+v", h)
						}
					}
					a := s.Store.Account(id)
					if a.Failures != 0 || a.CooldownUntil != 0 || s.Store.PoolSnapshot()[id].InFlight != 0 {
						t.Fatalf("account penalized or lease held: %s", id)
					}
				}
				if failed != wantAttempts {
					t.Fatalf("failed models=%d want=%d", failed, wantAttempts)
				}
			})
		}
	}
}

func checkClineFinishError(t *testing.T, path, body string, stream bool, message string) {
	t.Helper()
	if stream && path == "/v1/responses" {
		events := responseEvents(t, body)
		if len(events) == 0 || strings.Contains(body, "response.completed") {
			t.Fatal(body)
		}
		last := events[len(events)-1]
		if last.Type != "response.failed" || last.Response == nil || last.Response.Status != "failed" ||
			last.Response.Error == nil || last.Response.Error.Message != message {
			t.Fatal(body)
		}
		return
	}
	payload := body
	if stream {
		end := strings.TrimSpace(body)
		if path == "/v1/chat/completions" {
			var done bool
			end, done = strings.CutSuffix(end, "data: [DONE]")
			if !done {
				t.Fatal(body)
			}
		} else if !strings.Contains(body, "event: error") || strings.Contains(body, "event: message_stop") {
			t.Fatal(body)
		}
		lines := strings.Split(strings.TrimSpace(end), "\n")
		payload = strings.TrimPrefix(lines[len(lines)-1], "data: ")
	}
	var envelope struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil || envelope.Error.Message != message {
		t.Fatalf("expected error envelope, got %s", payload)
	}
}
