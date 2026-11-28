package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/storage"
	"codearts2api/internal/websearch"
)

func messagesSearchFixture(t *testing.T, grant bool) (*Server, string, *int, *int) {
	t.Helper()
	s := newTestServer(t, 1, 1, "hosted-search-fixture")
	k := s.Store.Keys()[0]
	s.Search = websearch.New()
	calls, status := 0, 200
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"query":"paper"`) {
			t.Errorf("unexpected query %s", body)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"results":[{"title":"Source","url":"https://example.org/paper","summary":"search evidence"}]}`))}, nil
	})
	name, engine, credential, on := "Research", "deepseek", "fixture-secret", true
	id, err := s.Store.SaveSearchService("", storage.SearchServicePatch{Name: &name, Provider: &engine, APIKey: &credential}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.SaveSearchService(id, storage.SearchServicePatch{Enabled: &on}, 2); err != nil {
		t.Fatal(err)
	}
	if err = s.Store.SetDefaultSearchService(id, 3); err != nil {
		t.Fatal(err)
	}
	if grant {
		for _, g := range s.Store.CanonicalGroups() {
			if g.ID == k.GroupID {
				g.SearchServiceIDs = []string{id}
				if _, err = s.Store.SaveUnifiedGroup(g, g.Revision); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return s, k.Key, &calls, &status
}

func hostedSearchBody(stream bool) string {
	return fmt.Sprintf(`{"model":"deepseek-v4.1-flash","max_tokens":1024,"stream":%v,"messages":[{"role":"user","content":[{"type":"text","text":"Perform a web search for the query: paper"}]}],"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":1}]}`, stream)
}

func TestMessagesHostedSearch(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			s, key, calls, _ := messagesSearchFixture(t, true)
			// A single allowance must succeed; a nested reservation would reject it.
			if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{MaxRequests: 1}, true); err != nil {
				t.Fatal(err)
			}
			w := responseRequest(s, key, "/v1/messages?beta=true", hostedSearchBody(stream))
			if w.Code != 200 || *calls != 1 {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, *calls, w.Body.String())
			}
			var message map[string]any
			var blocks []any
			if stream {
				var events []map[string]any
				for _, line := range strings.Split(w.Body.String(), "\n") {
					if strings.HasPrefix(line, "data: ") {
						var e map[string]any
						if err := json.Unmarshal([]byte(line[6:]), &e); err != nil {
							t.Fatal(err)
						}
						events = append(events, e)
					}
				}
				if len(events) != 10 || events[0]["type"] != "message_start" || events[9]["type"] != "message_stop" {
					t.Fatalf("events=%v", events)
				}
				for _, e := range events {
					if e["type"] == "content_block_start" {
						blocks = append(blocks, e["content_block"])
					}
				}
				message = events[8]["delta"].(map[string]any)
				if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
					t.Fatal(w.Header())
				}
			} else {
				if err := json.Unmarshal(w.Body.Bytes(), &message); err != nil {
					t.Fatal(err)
				}
				blocks = message["content"].([]any)
			}
			if message["stop_reason"] != "end_turn" || len(blocks) != 3 {
				t.Fatal(message, blocks)
			}
			call, result := blocks[0].(map[string]any), blocks[1].(map[string]any)
			if call["type"] != "server_tool_use" || call["name"] != "web_search" || result["type"] != "web_search_tool_result" || call["id"] != result["tool_use_id"] {
				t.Fatal(blocks)
			}
			hits := result["content"].([]any)
			if len(hits) != 1 || hits[0].(map[string]any)["url"] != "https://example.org/paper" || !strings.Contains(w.Body.String(), "search evidence") {
				t.Fatal(hits)
			}
			logs := s.Store.Logs(10)
			if len(logs) != 1 || logs[0].RequestKind != "search" || logs[0].Usage.Known || logs[0].Attempts != 1 {
				t.Fatalf("logs=%+v", logs)
			}
			second := responseRequest(s, key, "/v1/messages", hostedSearchBody(stream))
			if second.Code != 402 || *calls != 1 {
				t.Fatalf("budget not shared: %d %s calls=%d", second.Code, second.Body.String(), *calls)
			}
		})
	}
}

func TestMessagesHostedSearchErrors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		grant     bool
		status    int
		transform func(string) string
		want      int
		calls     int
	}{
		{"permission", false, 200, nil, 403, 0},
		{"balance", true, 402, nil, 502, 1},
		{"rate", true, 429, nil, 429, 1},
		{"domain-filter", true, 200, func(s string) string {
			return strings.Replace(s, `"max_uses":1`, `"allowed_domains":["example.org"]`, 1)
		}, 400, 0},
		{"zero-uses", true, 200, func(s string) string { return strings.Replace(s, `"max_uses":1`, `"max_uses":0`, 1) }, 400, 0},
		{"tool-version", true, 200, func(s string) string { return strings.ReplaceAll(s, "web_search_20250305", "web_search_future") }, 400, 0},
		{"mixed-tools", true, 200, func(s string) string {
			return strings.Replace(s, `"max_uses":1}]`, `"max_uses":1},{"name":"read","input_schema":{"type":"object"}}]`, 1)
		}, 400, 0},
		{"image", true, 200, func(s string) string { return strings.Replace(s, `"type":"text"`, `"type":"image"`, 1) }, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, key, calls, status := messagesSearchFixture(t, tc.grant)
			*status = tc.status
			body := hostedSearchBody(true)
			if tc.transform != nil {
				body = tc.transform(body)
			}
			w := responseRequest(s, key, "/v1/messages", body)
			if w.Code != tc.want || *calls != tc.calls || !strings.Contains(w.Body.String(), `"type":"error"`) || strings.Contains(w.Body.String(), "fixture-secret") || strings.Contains(w.Body.String(), "web_search_tool_result") {
				t.Fatalf("%d %s calls=%d", w.Code, w.Body.String(), *calls)
			}
			if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err != nil {
				t.Fatal("reservation leaked", err)
			}
		})
	}
}

func TestMessagesHostedSearchEmptyAndOrdinary(t *testing.T) {
	s, key, calls, _ := messagesSearchFixture(t, true)
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		*calls++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
	})
	w := responseRequest(s, key, "/v1/messages", hostedSearchBody(false))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"content":[]`) || !strings.Contains(w.Body.String(), "No search results found") {
		t.Fatal(w.Code, w.Body.String())
	}
	// Custom functions with this name must still reach the ordinary Messages path.
	s.Store.UpdateSettings(func(v *storage.Settings) { v.AllowCreditModels = false })
	body := strings.Replace(hostedSearchBody(false), `"type":"web_search_20250305",`, "", 1)
	w = responseRequest(s, key, "/v1/messages", body)
	if w.Code != 403 || *calls != 1 || !strings.Contains(w.Body.String(), "允许计费模型") {
		t.Fatal(w.Code, w.Body.String(), *calls)
	}
}

func TestMessagesHostedSearchCancellation(t *testing.T) {
	s, key, _, _ := messagesSearchFixture(t, true)
	started := make(chan struct{})
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", strings.NewReader(hostedSearchBody(true)))
	r.Header.Set("Authorization", "Bearer "+key)
	done := make(chan struct{})
	go func() { defer close(done); s.Handler().ServeHTTP(httptest.NewRecorder(), r) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("search did not start")
	}
	if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err == nil {
		t.Fatal("missing active reservation")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("search did not cancel")
	}
	if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err != nil {
		t.Fatal("reservation leaked", err)
	}
}
