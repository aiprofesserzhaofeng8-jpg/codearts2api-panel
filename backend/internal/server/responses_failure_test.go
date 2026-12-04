package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/storage"
)

const failureSource = "chatgpt/global/actual-model"
const failurePublic = "chat-failure-fixture"

func responsesFailureServer(t *testing.T, second bool, handler http.HandlerFunc) (*Server, string) {
	t.Helper()
	s, key, adapter, _ := subscriptionServer(t, handler)
	addSubscription(t, s, adapter, false, time.Now().Add(time.Hour))
	if second {
		raw, id, err := adapter.Normalize(mustJSON(map[string]string{"api_key": "sk-second-fixture"}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Store.UpsertAccountAndSave(&accounts.Account{ID: "second", Provider: "chatgpt", Scope: "global", Enabled: true, ExternalID: id.ID, Credentials: raw}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: failurePublic, Enabled: true, Sources: []config.ModelSource{{ID: failureSource, Enabled: true}}}, nil, 0, s.Store.UnifiedSnapshot().Revision, nil)
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	s.Store.UpdateSettings(func(st *storage.Settings) { st.MaxRetries = 3; st.Pool.RateCooldownSec = 60 })
	return s, key
}
func failureEvent(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "text/event-stream")
	subscriptionEvent(w, "response.created", map[string]any{"response": map[string]string{"id": "resp_unsent", "status": "in_progress"}})
	subscriptionEvent(w, "response.failed", map[string]any{"response": map[string]any{"status": "failed", "error": map[string]string{"code": code, "message": "private diagnostic marker"}}})
}
func TestResponsesFailureDelivery(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, tc := range []struct {
			name, code, want string
			status           int
		}{
			{"context", "context_length_exceeded", "上下文超限", 400},
			{"policy", "content_policy_violation", "上游策略拒绝", 403},
			{"limited", "rate_limit_exceeded", "上游限流", 429},
			{"unknown", "sensitive.unrecognized", "response.failed", 502},
			{"broken", "", "格式无效", 502},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				calls := 0
				s, key := responsesFailureServer(t, tc.status < 429, func(w http.ResponseWriter, r *http.Request) {
					calls++
					if tc.name == "broken" {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, "data: {oops\n\n")
						return
					}
					if tc.status == 429 {
						w.Header().Set("Retry-After", "45")
					}
					failureEvent(w, tc.code)
				})
				request := mappedBody(path, true, failurePublic)
				res := responseRequest(s, key, path, request)
				body := res.Body.String()
				if res.Code != tc.status || calls != 1 || !strings.Contains(body, tc.want) || strings.Contains(body, "private diagnostic") || strings.Contains(body, "sensitive.unrecognized") {
					t.Fatalf("%d, %d calls: %s", res.Code, calls, body)
				}
				if tc.status < 429 {
					res = responseRequest(s, key, path, request)
					if res.Code != tc.status || calls != 2 {
						t.Fatalf("request error cooled account: %d, %d", res.Code, calls)
					}
				}
				if tc.status == 429 {
					first, _ := strconv.Atoi(res.Header().Get("Retry-After"))
					if first < 40 || first > 45 {
						t.Fatalf("semantic 429 dropped upstream deadline: %d", first)
					}
					res = responseRequest(s, key, path, request)
					wait, err := strconv.Atoi(res.Header().Get("Retry-After"))
					if res.Code != 429 || calls != 1 || err != nil || wait < 40 || wait > 45 || !strings.Contains(res.Body.String(), "model_sources_rate_limited") {
						t.Fatalf("%d calls %d wait %d: %s", res.Code, calls, wait, res.Body.String())
					}
				}
			})
		}
		t.Run(path+"/failover", func(t *testing.T) {
			var creds []string
			s, key := responsesFailureServer(t, true, func(w http.ResponseWriter, r *http.Request) {
				creds = append(creds, r.Header.Get("Authorization"))
				if len(creds) == 1 {
					failureEvent(w, "rate_limit_exceeded")
					return
				}
				subscriptionComplete(w, "chatgpt", false)
			})
			res := responseRequest(s, key, path, mappedBody(path, true, failurePublic))
			if len(creds) != 2 || creds[0] == creds[1] || res.Code != 200 || !strings.Contains(res.Body.String(), "NATIVE_COMPLETE") || strings.Contains(res.Body.String(), "resp_unsent") {
				t.Fatalf("%d calls %d: %s", res.Code, len(creds), res.Body.String())
			}
		})
		t.Run(path+"/committed_tool", func(t *testing.T) {
			calls := 0
			s, key := responsesFailureServer(t, true, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\"}}\n\n")
				subscriptionEvent(w, "response.output_item.added", map[string]any{"item": map[string]string{"type": "function_call", "id": "item1", "call_id": "call1", "name": "one_tool"}})
				subscriptionEvent(w, "error", map[string]string{"code": "server_error"})
			})
			res := responseRequest(s, key, path, mappedBody(path, true, failurePublic))
			body := res.Body.String()
			if res.Code != 200 || calls != 1 || !strings.Contains(body, "one_tool") || !strings.Contains(body, "上游暂时无法处理请求") || strings.Contains(body, "response.completed") {
				t.Fatalf("%d calls %d: %s", res.Code, calls, body)
			}
		})
	}
}

func TestResponsesRateWindowScopeAndMixedCauses(t *testing.T) {
	calls := 0
	s, key := responsesFailureServer(t, true, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(429)
	})
	const path = "/v1/chat/completions"
	request := func() (int, int) {
		w := responseRequest(s, key, path, mappedBody(path, false, failurePublic))
		seconds, _ := strconv.Atoi(w.Header().Get("Retry-After"))
		return w.Code, seconds
	}
	if status, wait := request(); status != 429 || wait < 85 || wait > 90 || calls != 2 {
		t.Fatalf("explicit rate hint: %d, %d, calls %d", status, wait, calls)
	}
	s.Store.ClearModelHealth("second")
	s.Store.MarkModelRateLimited("second", failureSource, "fixture", 29)
	if status, wait := request(); status != 429 || wait < 25 || wait > 29 || calls != 2 {
		t.Fatalf("earliest window: %d, %d, calls %d", status, wait, calls)
	}
	s.Store.MarkModelResult("second", failureSource, false, "unclassified cooldown", 60)
	if status, wait := request(); status != 503 || wait != 0 || calls != 2 {
		t.Fatalf("mixed causes: %d, %d, calls %d", status, wait, calls)
	}
	// Excluding the account with the unclassified cooldown from this group
	// removes its influence on the decision and on the retry time.
	for _, g := range s.Store.CanonicalGroups() {
		if g.Name == "fixture clients" {
			g.AccountIDs = []string{"chatgpt-fixture"}
			if _, err := s.Store.SaveUnifiedGroup(g, g.Revision); err != nil {
				t.Fatal(err)
			}
		}
	}
	if status, wait := request(); status != 429 || wait < 85 || wait > 90 || calls != 2 {
		t.Fatalf("authorized window: %d, %d, calls %d", status, wait, calls)
	}
}

func TestResponsesLegacyCooldown(t *testing.T) {
	calls := 0
	s, key := responsesFailureServer(t, false, func(http.ResponseWriter, *http.Request) { calls++ })
	// Legacy state persisted a message and a deadline but no structured cause.
	// A message mentioning 429 alone cannot establish a rate limit.
	s.Store.MarkModelResult("chatgpt-fixture", failureSource, false, "HTTP 429", 60)
	const path = "/v1/chat/completions"
	w := responseRequest(s, key, path, mappedBody(path, true, failurePublic))
	if calls != 0 || w.Code != 503 || w.Header().Get("Retry-After") != "" || !strings.Contains(w.Body.String(), "model_sources_unavailable") {
		t.Fatalf("%d calls %d: %s", w.Code, calls, w.Body.String())
	}
}
