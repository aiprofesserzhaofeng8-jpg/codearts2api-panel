package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/raccoon"
	"codearts2api/internal/storage"
)

func nativeRaccoonServer(t *testing.T, handler http.HandlerFunc) (*Server, string, *raccoon.Client) {
	t.Helper()
	st, err := openTestState(t, filepath.Join(t.TempDir(), "state.json"), "raccoon fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(c *storage.Settings) {
		c.AdminPassword = providerAdminHash(t)
		c.RateLimitEnabled = false
		c.AutoRefresh = false
		c.MaxRetries = 1
	}); err != nil {
		t.Fatal(err)
	}
	s := newConfiguredServer(st)
	up := httptest.NewServer(handler)
	t.Cleanup(up.Close)
	c := raccoon.New()
	c.Origin = up.URL
	c.HTTP = up.Client()
	s.Providers = provider.NewRegistry()
	if err := s.Providers.Register(c); err != nil {
		t.Fatal(err)
	}
	return s, st.Keys()[0].Key, c
}

func TestRaccoonDeclaredEffortCatalogExportAndForwarding(t *testing.T) {
	var (
		mu        sync.Mutex
		chatCalls int
		lastReq   map[string]any
	)
	s, key, c := nativeRaccoonServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case raccoon.LLMPrefix + raccoon.CatalogPath:
			w.Header().Set("Content-Type", "application/json")
			if _, err := io.WriteString(w, `{
				"code": 0,
				"data": {
					"categories": [{
						"type": "chat",
						"models": [
							{
								"name": "sn-qwen4-max",
								"display_name": "Qwen4-Max",
								"params": {
									"context_window": 131072,
									"max_tokens": 32768,
									"raccoon_thinking": {
										"levels": ["level_1", "level_3", "level_5"]
									}
								}
							},
							{
								"name": "sn-plain",
								"display_name": "Plain"
							}
						]
					}]
				}
			}`); err != nil {
				t.Errorf("write catalog: %v", err)
			}
		case raccoon.LLMPrefix + raccoon.ChatPath:
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			mu.Lock()
			chatCalls++
			lastReq = payload
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			if _, err := io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n"); err != nil {
				t.Errorf("write chunk 1: %v", err)
			}
			if _, err := io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"); err != nil {
				t.Errorf("write chunk 2: %v", err)
			}
			if _, err := io.WriteString(w, "data: [DONE]\n\n"); err != nil {
				t.Errorf("write done: %v", err)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	rawCreds, id, err := c.Normalize(mustJSON(raccoon.Credentials{
		AccessToken:   "raccoon-fixture-token",
		UID:           "raccoon-u1",
		ExpiresAtUnix: time.Now().Add(time.Hour).Unix(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	acct := &accounts.Account{
		ID:          "raccoon-cn",
		Name:        "Raccoon fixture",
		Provider:    provider.Raccoon,
		Scope:       "cn",
		ExternalID:  id.ID,
		Credentials: rawCreds,
		Enabled:     true,
	}
	if _, err := s.Store.UpsertAccountAndSave(acct, false); err != nil {
		t.Fatal(err)
	}
	models, err := c.Models(t.Context(), rawCreds)
	if err != nil {
		t.Fatal(err)
	}
	// Verify catalog partition persistence round-trip preserves upstream_declared reasoning.
	storedAcct := s.Store.Account(acct.ID)
	if err := s.Store.SaveCatalogPartition(storedAcct, models, time.Now()); err != nil {
		t.Fatal(err)
	}
	var restored []provider.Model
	s.Store.RestoreCatalogPartitions(func(platform, scope string, ms []provider.Model, _ time.Time) {
		if platform == provider.Raccoon && scope == "cn" {
			restored = ms
		}
	})
	if len(restored) != 2 {
		t.Fatalf("expected 2 restored models, got %d", len(restored))
	}
	s.Reg.ReplaceProvider(provider.Raccoon, "cn", restored)
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)

	// 1. /v1/models exports declared reasoning_control for declared model and nil for undeclared model.
	w := nativeProfileGET(s, key, "/v1/models")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/models failed: %d %s", w.Code, w.Body.String())
	}
	var listing struct {
		Data []struct {
			ID        string `json:"id"`
			Reasoning struct {
				Mode       string                        `json:"mode"`
				Capability *provider.ReasoningCapability `json:"capability"`
			} `json:"reasoning_control"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	caps := map[string]*provider.ReasoningCapability{}
	for _, row := range listing.Data {
		caps[row.ID] = row.Reasoning.Capability
	}
	qwenCap := caps["raccoon/cn/sn-qwen4-max"]
	if qwenCap == nil {
		t.Fatal("expected declared capability for raccoon/cn/sn-qwen4-max")
	}
	qwenCtrl := qwenCap.Controls[provider.ChatProtocol]
	if qwenCtrl.Status != "declared" ||
		qwenCtrl.Evidence.Kind != "upstream_declared" ||
		!slices.Equal(qwenCtrl.EffortLevels, []string{"level_1", "level_3", "level_5"}) {
		t.Fatalf("unexpected exported control: %+v", qwenCtrl)
	}
	if caps["raccoon/cn/sn-plain"] != nil {
		t.Fatalf("expected nil capability for undeclared model, got %+v", caps["raccoon/cn/sn-plain"])
	}

	// 2. Declared level forwarded verbatim; omitted effort sends no raccoon_thinking_level.
	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"raccoon/cn/sn-qwen4-max","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_3"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("declared level_3 failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if chatCalls != 1 || lastReq["raccoon_thinking_level"] != "level_3" {
		t.Fatalf("expected raccoon_thinking_level=level_3, got calls=%d req=%+v", chatCalls, lastReq)
	}
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"raccoon/cn/sn-qwen4-max","messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("omitted effort failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if _, exists := lastReq["raccoon_thinking_level"]; exists {
		t.Fatalf("expected omitted raccoon_thinking_level, got %+v", lastReq)
	}
	beforeReject := chatCalls
	mu.Unlock()

	// 3. Undeclared model or out-of-list effort returns 400 with zero upstream calls.
	for _, body := range []string{
		`{"model":"raccoon/cn/sn-plain","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_1"}`,
		`{"model":"raccoon/cn/sn-qwen4-max","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"low"}`,
		`{"model":"raccoon/cn/sn-qwen4-max","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_2"}`,
	} {
		w = responseRequest(s, key, "/v1/chat/completions", body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d %s", body, w.Code, w.Body.String())
		}
	}
	mu.Lock()
	if chatCalls != beforeReject {
		t.Fatalf("rejected requests must not hit upstream: before=%d after=%d", beforeReject, chatCalls)
	}
	mu.Unlock()

	// 4. Admin-declared effort levels act as second source via catalog.SourceReasoning.
	adminPolicy := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	adminPolicy.DeclaredEffortLevels = "low,high"
	adminPolicy.DeclaredAt = "2026-12-09"
	if err := s.Store.SetModelPolicyAndSave("raccoon/cn/sn-plain", adminPolicy); err != nil {
		t.Fatal(err)
	}
	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"raccoon/cn/sn-plain","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("admin-declared high failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if lastReq["raccoon_thinking_level"] != "high" {
		t.Fatalf("expected admin-declared high forwarded verbatim, got %+v", lastReq)
	}
	beforeAdminReject := chatCalls
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"raccoon/cn/sn-plain","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"medium"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for level outside admin declaration, got %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if chatCalls != beforeAdminReject {
		t.Fatalf("expected 0 upstream calls on admin rejection, got %d", chatCalls-beforeAdminReject)
	}
	mu.Unlock()
}
