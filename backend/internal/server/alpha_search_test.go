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
)

const alphaFixtureBody = `{"id":"search-session","model":"deepseek-v4.1-flash","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Find paper"}]}],"commands":{"search_query":[{"q":"paper"}],"response_length":"short"},"settings":{"allowed_callers":["direct"],"external_web_access":true},"max_output_tokens":2500}`

func TestAlphaSearchExternalRoutesAndBudget(t *testing.T) {
	for _, path := range []string{"/v1/alpha/search", "/alpha/search", "/backend-api/codex/alpha/search"} {
		t.Run(path, func(t *testing.T) {
			s, key, calls, _ := messagesSearchFixture(t, true)
			if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{MaxRequests: 1}, true); err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(alphaFixtureBody, `[{"q":"paper"}]`, `[{"q":"paper"},{"q":"paper"}]`, 1)
			w := responseRequest(s, key, path, body)
			var result struct {
				Output  string
				Results []struct {
					Type  string `json:"type"`
					RefID string `json:"ref_id"`
					URL   string `json:"url"`
				}
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || *calls != 2 {
				t.Fatalf("%d %s calls=%d", w.Code, w.Body.String(), *calls)
			}
			if len(result.Results) != 1 || result.Results[0].Type != "text_result" || result.Results[0].URL != "https://example.org/paper" || !strings.Contains(result.Output, result.Results[0].RefID) || !strings.Contains(result.Output, "search evidence") {
				t.Fatal(result)
			}
			logs := s.Store.Logs(10)
			if len(logs) != 1 || logs[0].RequestKind != "search" || logs[0].Attempts != 1 || logs[0].Usage.Known {
				t.Fatalf("logs %+v", logs)
			}
			w = responseRequest(s, key, path, alphaFixtureBody)
			if w.Code != 402 || *calls != 2 {
				t.Fatal(w.Code, w.Body.String(), *calls)
			}
		})
	}
}

func TestAlphaSearchExternalFailures(t *testing.T) {
	for _, tc := range []struct {
		name          string
		grant         bool
		upstream      int
		change        func(string) string
		status, calls int
	}{
		{"ungranted", false, 200, nil, 403, 0},
		{"upstream", true, 402, nil, 502, 1},
		{"query-domain", true, 200, func(s string) string {
			return strings.Replace(s, `"q":"paper"`, `"q":"paper","domains":["example.org"]`, 1)
		}, 400, 0},
		{"recency", true, 200, func(s string) string { return strings.Replace(s, `"q":"paper"`, `"q":"paper","recency":7`, 1) }, 400, 0},
		{"unsupported-open", true, 200, func(s string) string {
			return strings.Replace(s, `"response_length":"short"`, `"open":[{"ref_id":"http://127.0.0.1"}]`, 1)
		}, 400, 0},
		{"cached-only", true, 200, func(s string) string {
			return strings.Replace(s, `"external_web_access":true`, `"external_web_access":false`, 1)
		}, 400, 0},
		{"oversized-batch", true, 200, func(s string) string {
			return strings.Replace(s, `[{"q":"paper"}]`, `[{"q":"paper"},{"q":"paper"},{"q":"paper"},{"q":"paper"},{"q":"paper"}]`, 1)
		}, 400, 0},
		{"model-denied", true, 200, func(s string) string { return strings.Replace(s, "deepseek-v4.1-flash", "absent-model", 1) }, 404, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, key, calls, status := messagesSearchFixture(t, tc.grant)
			*status = tc.upstream
			b := alphaFixtureBody
			if tc.change != nil {
				b = tc.change(b)
			}
			w := responseRequest(s, key, "/v1/alpha/search", b)
			if w.Code != tc.status || *calls != tc.calls || strings.Contains(w.Body.String(), "fixture-secret") || strings.Contains(w.Body.String(), `"results"`) {
				t.Fatal(w.Code, w.Body.String(), *calls)
			}
			if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err != nil {
				t.Fatal("reservation leaked", err)
			}
		})
	}
}

func TestAlphaSearchExternalNoDefaultAuthEmptyAndPartial(t *testing.T) {
	s, key, calls, _ := messagesSearchFixture(t, true)
	if w := responseRequest(s, "invalid", "/v1/alpha/search", alphaFixtureBody); w.Code != 401 || *calls != 0 {
		t.Fatal(w.Code, *calls)
	}
	catalog := s.Store.SearchCatalog()
	if err := s.Store.SetDefaultSearchService("", catalog.Revision); err != nil {
		t.Fatal(err)
	}
	if w := responseRequest(s, key, "/v1/alpha/search", alphaFixtureBody); w.Code != 503 || *calls != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := s.Store.SetDefaultSearchService(catalog.DefaultID, catalog.Revision+1); err != nil {
		t.Fatal(err)
	}
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		*calls++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
	})
	w := responseRequest(s, key, "/v1/alpha/search", alphaFixtureBody)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"results":[]`) {
		t.Fatal(w.Code, w.Body.String())
	}
	*calls = 0
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		*calls++
		status := 200
		if *calls == 2 {
			status = 429
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
	})
	b := strings.Replace(alphaFixtureBody, `[{"q":"paper"}]`, `[{"q":"paper"},{"q":"paper"},{"q":"paper"}]`, 1)
	w = responseRequest(s, key, "/v1/alpha/search", b)
	if w.Code != 429 || *calls != 2 || strings.Contains(w.Body.String(), `"results"`) {
		t.Fatal(w.Code, w.Body.String(), *calls)
	}
}

func TestAlphaSearchExternalCancellation(t *testing.T) {
	s, key, _, _ := messagesSearchFixture(t, true)
	started := make(chan struct{})
	s.Search.HTTP.Transport = probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/alpha/search", strings.NewReader(alphaFixtureBody))
	r.Header.Set("Authorization", "Bearer "+key)
	done := make(chan struct{})
	go func() { defer close(done); s.Handler().ServeHTTP(httptest.NewRecorder(), r) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("not started")
	}
	if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err == nil {
		t.Fatal("no reservation")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("not canceled")
	}
	if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{}, false); err != nil {
		t.Fatal(err)
	}
}

func TestAlphaSearchNative(t *testing.T) {
	for _, apiKey := range []bool{false, true} {
		t.Run(fmt.Sprint(apiKey), func(t *testing.T) {
			calls, status := 0, 200
			s, key, g, _ := subscriptionServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				path := "/codex/alpha/search"
				if apiKey {
					path = "/openai/v1/alpha/search"
				}
				if r.URL.Path != path || r.Header.Get("OpenAI-Beta") != "" || r.Header.Get("Session_id") != "" {
					t.Errorf("wrong path/headers: %s", r.URL.Path)
				}
				if !apiKey && (r.Header.Get("Version") == "" || r.Header.Get("Originator") == "" || r.Header.Get("User-Agent") == "") {
					t.Error("native client identity missing")
				}
				var b map[string]json.RawMessage
				_ = json.NewDecoder(r.Body).Decode(&b)
				if string(b["model"]) != `"actual-model"` || len(b["store"]) > 0 || !strings.Contains(string(b["commands"]), "open") || string(b["future"]) != `9007199254740993` {
					t.Errorf("body %s", mustJSON(b))
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"output":"native","encrypted_output":"opaque","results":[{"type":"text_result","url":"https://example.org","future":9007199254740993}]}`))
			})
			addSubscription(t, s, g, apiKey, time.Now().Add(time.Hour))
			body := `{"id":"s","model":"chatgpt/global/actual-model","commands":{"open":[{"ref_id":"https://example.org"}]},"store":false,"future":9007199254740993}`
			w := responseRequest(s, key, "/v1/alpha/search", body)
			if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), `"encrypted_output":"opaque"`) || !strings.Contains(w.Body.String(), "9007199254740993") {
				t.Fatal(w.Code, w.Body.String(), calls)
			}
			if log := s.Store.Logs(1)[0]; log.RequestKind != "search" || log.Usage.Known {
				t.Fatalf("log %+v", log)
			}
			s.Store.UpdateSettings(func(v *storage.Settings) { v.MaxRetries = 3 })
			for _, code := range []int{401, 403, 404, 405} {
				status = code
				before := calls
				w = responseRequest(s, key, "/v1/alpha/search", body)
				if w.Code != code || calls != before+1 {
					t.Fatal(code, w.Code, calls)
				}
				if a := s.Store.Account("chatgpt-fixture"); a.Failures != 0 {
					t.Fatalf("tool error poisoned account %+v", a)
				}
			}
			if err := s.Store.SetKeyBudgetAndSave(key, storage.KeyBudget{MaxTokens: 100}, true); err != nil {
				t.Fatal(err)
			}
			before := calls
			w = responseRequest(s, key, "/v1/alpha/search", body)
			if w.Code != 402 || calls != before {
				t.Fatal("unmetered search bypassed token budget", w.Code, w.Body.String())
			}

		})
	}
}
