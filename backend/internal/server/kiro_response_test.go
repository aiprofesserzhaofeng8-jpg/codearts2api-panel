package server

import (
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestKiroJSONLabelledStreamThroughGateway(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, tools := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%v/tools=%v", stream, tools), func(t *testing.T) {
				calls := 0
				s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", "application/json")
					if tools {
						w.Write(kiroFrame("toolUseEvent", `{"toolUseId":"call-1","name":"lookup","input":"{\"id\":9007199254740993}","stop":true}`))
					} else {
						w.Write(kiroFrame("assistantResponseEvent", `{"content":"HEADER_FIX_OK"}`))
					}
				})
				addKiro(t, s, c, "us-east-1", false)
				body := map[string]any{"model": "kiro/us-east-1/kmodel", "messages": []map[string]string{{"role": "user", "content": "hello"}}, "stream": stream}
				if tools {
					body["tools"] = []any{map[string]any{"type": "function", "function": map[string]any{"name": "lookup", "parameters": map[string]any{"type": "object"}}}}
				}
				w := responseRequest(s, key, "/v1/chat/completions", string(mustJSON(body)))
				want := "HEADER_FIX_OK"
				if tools {
					want = "9007199254740993"
				}
				if w.Code != 200 || !strings.Contains(w.Body.String(), want) || calls != 1 {
					t.Fatalf("status=%d calls=%d body=%s", w.Code, calls, w.Body.String())
				}
				if s.Store.PoolSnapshot()["kiro-us-east-1"].InFlight != 0 {
					t.Fatal("lease leaked")
				}
			})
		}
	}
}

func TestKiroTerminalThroughGateway(t *testing.T) {
	for _, tc := range []struct{ endpoint, reason, want string }{
		{"/v1/chat/completions", "MAX_TOKENS", `"finish_reason":"length"`},
		{"/v1/chat/completions", "refusal", `"finish_reason":"content_filter"`},
		{"/v1/messages", "refusal", `"stop_reason":"refusal"`},
		{"/v1/responses", "refusal", `"reason":"content_filter"`},
	} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%s/stream=%v", tc.endpoint, tc.reason, stream), func(t *testing.T) {
				calls := 0
				s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
					calls++
					if tc.reason == "MAX_TOKENS" {
						w.Write(kiroFrame("reasoningContentEvent", `{"reasoningText":"thought-marker"}`))
						w.Write(kiroFrame("codeEvent", `{"content":"code-marker"}`))
					}
					w.Write(kiroFrame("metadataEvent", fmt.Sprintf(`{"stopReason":%q}`, tc.reason)))
				})
				addKiro(t, s, c, "us-east-1", false)
				b := map[string]any{"model": "kiro/us-east-1/kmodel", "messages": []map[string]string{{"role": "user", "content": "hi"}}, "stream": stream, "max_tokens": 64}
				if tc.endpoint == "/v1/responses" {
					delete(b, "messages")
					b["input"] = "hi"
				}
				w := responseRequest(s, key, tc.endpoint, string(mustJSON(b)))
				out := w.Body.String()
				if calls != 1 || w.Code != 200 || !strings.Contains(out, tc.want) {
					t.Fatal(calls, w.Code, out)
				}
				if tc.reason == "MAX_TOKENS" && (!strings.Contains(out, "thought-marker") || !strings.Contains(out, "code-marker")) {
					t.Fatal(out)
				}
				if tc.endpoint == "/v1/responses" && stream && (!strings.Contains(out, "event: response.completed") || !strings.Contains(out, `"status":"incomplete"`)) {
					t.Fatal(out)
				}
			})
		}
	}
}

func TestKiroUsageReceiptsThroughAccounting(t *testing.T) {
	for _, tc := range []struct {
		name, tokens          string
		known                 bool
		input, output, cached int64
	}{
		{"breakdown", `{"uncachedInputTokens":6,"cacheReadInputTokens":3,"cacheWriteInputTokens":1,"outputTokens":2,"totalTokens":12}`, true, 10, 2, 3},
		{"zero", `{"uncachedInputTokens":0,"outputTokens":0,"totalTokens":0}`, true, 0, 0, 0},
		{"credits", `{"usage":0.3}`, false, 0, 0, 0},
		{"partial", `{"uncachedInputTokens":4}`, false, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Write(kiroFrame("codeEvent", `{"content":"ok"}`))
				w.Write(kiroFrame("metadataEvent", `{"tokenUsage":`+tc.tokens+`}`))
				w.Write(kiroFrame("tokenUsageEvent", tc.tokens))
			})
			addKiro(t, s, c, "us-east-1", true)
			w := responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/kmodel","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`)
			u := s.Store.Logs(1)[0].Usage
			if w.Code != 200 || u.Known != tc.known || u.InputTokens != tc.input || u.OutputTokens != tc.output || u.CachedTokens != tc.cached || strings.Count(w.Body.String(), `"total_tokens"`) != map[bool]int{true: 1}[tc.known] {
				t.Fatal(w.Code, u, w.Body.String())
			}
		})
	}
}

func TestKiroStateErrorIsNotSuccessfulCompletion(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%v", partial), func(t *testing.T) {
			calls := 0
			s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 2 {
					kiroComplete(w)
					return
				}
				if partial {
					w.Write(kiroFrame("codeEvent", `{"content":"delivered-once"}`))
				}
				w.Write(kiroFrame("invalidStateEvent", `{"reason":"INVALID_TASK_ASSIST_PLAN","message":"private upstream detail"}`))
			})
			addKiro(t, s, c, "us-east-1", false)
			s.Store.UpdateSettings(func(c *storage.Settings) { c.MaxRetries = 3 })
			call := func() *httptest.ResponseRecorder {
				return responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/kmodel","messages":[{"role":"user","content":"hi"}],"stream":true}`)
			}
			w := call()
			if !strings.Contains(w.Body.String(), "INVALID_TASK_ASSIST_PLAN") || strings.Contains(w.Body.String(), "private upstream detail") || calls != 1 {
				t.Fatal(calls, w.Body.String())
			}
			if partial {
				if w.Code != 200 || strings.Count(w.Body.String(), "delivered-once") != 1 || strings.Contains(w.Body.String(), `"finish_reason":"stop"`) {
					t.Fatal(w.Code, w.Body.String())
				}
			} else if w.Code != 400 {
				t.Fatal(w.Code)
			}
			if w = call(); calls != 2 || w.Code != 200 || !strings.Contains(w.Body.String(), "KIRO_COMPLETE") {
				t.Fatal("next request", calls, w.Code, w.Body.String())
			}
		})
	}
}

func TestKiroAllCoolingReturnsRetryAfter(t *testing.T) {
	calls := 0
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write(kiroFrame("reasoningContentEvent", `{"text":42}`))
	})
	addKiro(t, s, c, "us-east-1", true)
	_, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "kiro-compat-1.0", Enabled: true, Sources: []config.ModelSource{{ID: "kiro/us-east-1/kmodel", Enabled: true}}}, nil, 0, s.Store.UnifiedSnapshot().Revision, nil)
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	s.Store.UpdateSettings(func(c *storage.Settings) { c.Pool.RateCooldownSec = 60 })
	call := func() *httptest.ResponseRecorder {
		return responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro-compat-1.0","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	}
	if w := call(); w.Code != 502 || calls != 1 {
		t.Fatal(w.Code, calls, w.Body.String())
	}
	w := call()
	wait, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != 503 || calls != 1 || err != nil || wait < 59 || wait > 60 || !strings.Contains(w.Body.String(), "model_sources_unavailable") {
		t.Fatal(w.Code, calls, wait, w.Body.String())
	}
}

func TestKiroContextEstimateReachesClientButNotLedger(t *testing.T) {
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(kiroFrame("assistantResponseEvent", `{"content":"ok"}`))
		w.Write(kiroFrame("contextUsageEvent", `{"contextUsagePercentage":10}`))
	})
	addKiro(t, s, c, "us-east-1", false)
	s.Reg.ReplaceProvider("kiro", "us-east-1", []provider.Model{{ID: "kmodel", StreamOnly: true, Context: 200000}})
	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/kmodel","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"prompt_tokens":20000`) || !strings.Contains(w.Body.String(), `"estimated":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if u := s.Store.Logs(1)[0].Usage; u.Known || u.Partial || u.InputTokens != 0 {
		t.Fatal("estimated context entered the ledger", u)
	}
}
