package server

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/kiro"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
)

func TestKiroDeclaredEffortCatalogExportAndForwarding(t *testing.T) {
	var (
		mu        sync.Mutex
		chatCalls int
		lastReq   map[string]any
		lastModel string
	)
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Amz-Target") == "AmazonCodeWhispererService.ListAvailableModels" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"models": [
					{
						"modelId": "claude-opus-5",
						"modelName": "Claude Opus 5",
						"tokenLimits": {"maxInputTokens": 1000000, "maxOutputTokens": 128000},
						"additionalModelRequestFieldsSchema": {
							"type": "object",
							"properties": {
								"output_config": {
									"type": "object",
									"properties": {
										"effort": {"type": "string", "enum": ["low", "medium", "high", "xhigh", "max"]}
									}
								}
							}
						}
					},
					{
						"modelId": "gpt-5.6-sol",
						"modelName": "GPT-5.6 Sol",
						"tokenLimits": {"maxInputTokens": 272000, "maxOutputTokens": 128000},
						"additionalModelRequestFieldsSchema": {
							"type": "object",
							"properties": {
								"reasoning": {
									"type": "object",
									"properties": {
										"effort": {"type": "string", "enum": ["none", "low", "medium", "high", "xhigh", "max"]}
									}
								}
							}
						}
					},
					{
						"modelId": "claude-haiku-4.5",
						"modelName": "Claude Haiku 4.5",
						"tokenLimits": {"maxInputTokens": 200000, "maxOutputTokens": 64000}
					}
				]
			}`)
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		chatCalls++
		lastReq = payload
		if cs, ok := payload["conversationState"].(map[string]any); ok {
			if cm, ok := cs["currentMessage"].(map[string]any); ok {
				if um, ok := cm["userInputMessage"].(map[string]any); ok {
					lastModel, _ = um["modelId"].(string)
				}
			}
		}
		mu.Unlock()
		kiroComplete(w)
	})
	s.Store.UpdateSettings(func(cfg *storage.Settings) { cfg.AutoRefresh = false })

	creds := kiro.Credentials{APIKey: "ksk_fixture", Region: "us-east-1"}
	rawCreds, id, err := c.Normalize(mustJSON(creds))
	if err != nil {
		t.Fatal(err)
	}
	acct := &accounts.Account{
		ID:          "kiro-us-east-1",
		Name:        "Kiro fixture",
		Provider:    provider.Kiro,
		Scope:       "us-east-1",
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
	// Verify schema-17 catalogPartition persistence round-trip retains upstream_declared reasoning.
	storedAcct := s.Store.Account(acct.ID)
	if err := s.Store.SaveCatalogPartition(storedAcct, models, time.Now()); err != nil {
		t.Fatal(err)
	}
	var restored []provider.Model
	s.Store.RestoreCatalogPartitions(func(platform, scope string, ms []provider.Model, _ time.Time) {
		if platform == provider.Kiro && scope == "us-east-1" {
			restored = ms
		}
	})
	if len(restored) != 3 {
		t.Fatalf("expected 3 restored models, got %d", len(restored))
	}
	s.Reg.ReplaceProvider(provider.Kiro, "us-east-1", restored)
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)

	// 1. Catalog export via /v1/models
	w := nativeProfileGET(s, key, "/v1/models")
	if w.Code != 200 {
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
	modes := map[string]string{}
	for _, row := range listing.Data {
		caps[row.ID] = row.Reasoning.Capability
		modes[row.ID] = row.Reasoning.Mode
	}
	opusCap := caps["kiro/us-east-1/claude-opus-5"]
	if opusCap == nil || modes["kiro/us-east-1/claude-opus-5"] != "legacy" {
		t.Fatalf("expected declared legacy capability for opus, got mode=%q cap=%+v", modes["kiro/us-east-1/claude-opus-5"], opusCap)
	}
	opusCtrl := opusCap.Controls[provider.ChatProtocol]
	if opusCtrl.Status != "declared" || opusCtrl.Evidence.Kind != "upstream_declared" || !slices.Equal(opusCtrl.EffortLevels, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected opus exported control: %+v", opusCtrl)
	}
	gptCap := caps["kiro/us-east-1/gpt-5.6-sol"]
	if gptCap == nil {
		t.Fatal("expected declared capability for gpt-5.6-sol")
	}
	gptCtrl := gptCap.Controls[provider.ChatProtocol]
	if gptCtrl.Status != "declared" || gptCtrl.Evidence.Kind != "upstream_declared" || !slices.Equal(gptCtrl.EffortLevels, []string{"low", "medium", "high", "xhigh", "max"}) || gptCtrl.Disable != "unknown" {
		t.Fatalf("unexpected gpt exported control: %+v", gptCtrl)
	}
	if caps["kiro/us-east-1/claude-haiku-4.5"] != nil {
		t.Fatalf("expected nil capability for haiku without schema, got %+v", caps["kiro/us-east-1/claude-haiku-4.5"])
	}

	// 2. Declared effort forwarding (Claude output_config, GPT reasoning, Responses bridge, omitted)
	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/claude-opus-5","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)
	if w.Code != 200 {
		t.Fatalf("opus high failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if chatCalls != 1 || lastModel != "claude-opus-5" {
		t.Fatalf("unexpected call state: calls=%d model=%q", chatCalls, lastModel)
	}
	amrf, _ := lastReq["additionalModelRequestFields"].(map[string]any)
	oc, _ := amrf["output_config"].(map[string]any)
	if oc["effort"] != "high" || amrf["reasoning"] != nil {
		t.Fatalf("expected output_config.effort=high, got %+v", amrf)
	}
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/claude-opus-5","messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 200 {
		t.Fatalf("opus without effort failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if _, exists := lastReq["additionalModelRequestFields"]; exists {
		t.Fatalf("expected no additionalModelRequestFields when effort omitted, got %+v", lastReq["additionalModelRequestFields"])
	}
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/gpt-5.6-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"xhigh"}`)
	if w.Code != 200 {
		t.Fatalf("gpt xhigh failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	amrf, _ = lastReq["additionalModelRequestFields"].(map[string]any)
	rc, _ := amrf["reasoning"].(map[string]any)
	if rc["effort"] != "xhigh" || amrf["output_config"] != nil {
		t.Fatalf("expected reasoning.effort=xhigh, got %+v", amrf)
	}
	mu.Unlock()

	w = responseRequest(s, key, "/v1/responses", `{"model":"kiro/us-east-1/claude-opus-5","input":"hi","reasoning":{"effort":"max"}}`)
	if w.Code != 200 {
		t.Fatalf("responses max failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	amrf, _ = lastReq["additionalModelRequestFields"].(map[string]any)
	oc, _ = amrf["output_config"].(map[string]any)
	if oc["effort"] != "max" || amrf["reasoning"] != nil {
		t.Fatalf("expected responses output_config.effort=max, got %+v", amrf)
	}
	beforeRejectCalls := chatCalls
	mu.Unlock()

	// 3. Undeclared model or level not in declared list returns 400 with zero upstream calls
	for _, body := range []string{
		`{"model":"kiro/us-east-1/claude-haiku-4.5","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"low"}`,
		`{"model":"kiro/us-east-1/claude-opus-5","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal"}`,
	} {
		w = responseRequest(s, key, "/v1/chat/completions", body)
		if w.Code != 400 {
			t.Fatalf("expected 400 for %s, got %d %s", body, w.Code, w.Body.String())
		}
	}
	mu.Lock()
	if chatCalls != beforeRejectCalls {
		t.Fatalf("rejected requests must not hit upstream: before=%d after=%d", beforeRejectCalls, chatCalls)
	}
	mu.Unlock()

	// 4. Admin-declared levels work for undeclared models (defaulting to output_config)
	//    and preserve upstream reasoning.effort wire field when overriding GPT-5.6 levels.
	adminPolicy := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	adminPolicy.DeclaredEffortLevels = "low,high"
	adminPolicy.DeclaredAt = "2026-12-07"
	if err := s.Store.SetModelPolicyAndSave("kiro/us-east-1/claude-haiku-4.5", adminPolicy); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetModelPolicyAndSave("kiro/us-east-1/gpt-5.6-sol", adminPolicy); err != nil {
		t.Fatal(err)
	}
	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/claude-haiku-4.5","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)
	if w.Code != 200 {
		t.Fatalf("admin-declared haiku failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	amrf, _ = lastReq["additionalModelRequestFields"].(map[string]any)
	oc, _ = amrf["output_config"].(map[string]any)
	if oc["effort"] != "high" {
		t.Fatalf("expected admin-declared haiku to use output_config.effort=high, got %+v", amrf)
	}
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/gpt-5.6-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)
	if w.Code != 200 {
		t.Fatalf("admin-overridden gpt failed: %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	amrf, _ = lastReq["additionalModelRequestFields"].(map[string]any)
	rc, _ = amrf["reasoning"].(map[string]any)
	if rc["effort"] != "high" || amrf["output_config"] != nil {
		t.Fatalf("admin override must keep upstream reasoning wire field, got %+v", amrf)
	}
	beforeAdminReject := chatCalls
	mu.Unlock()

	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/gpt-5.6-sol","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"xhigh"}`)
	if w.Code != 400 {
		t.Fatalf("expected 400 when effort outside admin-overridden list, got %d %s", w.Code, w.Body.String())
	}
	mu.Lock()
	if chatCalls != beforeAdminReject {
		t.Fatalf("expected 0 upstream calls on admin-list rejection, got %d", chatCalls-beforeAdminReject)
	}
	mu.Unlock()
}

func TestKiroUpstreamEffort400DoesNotRetryCooldownOrFault(t *testing.T) {
	calls := 0
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"__type":"ValidationException","message":"Effort configuration is currently not available on claude-opus-5"}`)
	})
	s.Store.UpdateSettings(func(cfg *storage.Settings) {
		cfg.AutoRefresh = false
		cfg.MaxRetries = 3
	})
	for _, idSuffix := range []string{"1", "2"} {
		raw, id, err := c.Normalize(mustJSON(kiro.Credentials{APIKey: "ksk_fixture_" + idSuffix, Region: "us-east-1"}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Store.UpsertAccountAndSave(&accounts.Account{
			ID:          "kiro-us-east-1-" + idSuffix,
			Name:        "Kiro " + idSuffix,
			Provider:    provider.Kiro,
			Scope:       "us-east-1",
			ExternalID:  id.ID,
			Credentials: raw,
			Enabled:     true,
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	s.Reg.ReplaceProvider(provider.Kiro, "us-east-1", []provider.Model{{
		ID:         "claude-opus-5",
		StreamOnly: true,
		Reasoning: &provider.ReasoningCapability{
			Output: "unknown",
			Controls: map[provider.Protocol]provider.ReasoningControl{
				provider.ChatProtocol: {
					Status:       "declared",
					EffortLevels: []string{"low", "high"},
					Evidence:     provider.ReasoningEvidence{Kind: "upstream_declared", Reference: provider.KiroOutputConfigEffortRef, CheckedAt: "2026-12-07"},
				},
			},
		},
	}})
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)

	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/claude-opus-5","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)
	if w.Code != 400 {
		t.Fatalf("expected HTTP 400, got %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Effort configuration is currently not available") {
		t.Fatalf("raw upstream message leaked to client: %s", w.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 upstream call (no account failover retry), got %d", calls)
	}
	health := s.Store.ModelHealthSnapshot()
	for _, acct := range s.Store.Accounts() {
		if acct.Failures != 0 || acct.CooldownUntil != 0 || acct.CooldownReason != "" {
			t.Fatalf("account %s must not be marked faulty or cooled down: failures=%d cooldown=%d reason=%q", acct.ID, acct.Failures, acct.CooldownUntil, acct.CooldownReason)
		}
		if h, ok := health[acct.ID]["kiro/us-east-1/claude-opus-5"]; ok && (h.CooldownUntil != 0 || h.Failures != 0 || h.LastError != "") {
			t.Fatalf("model on account %s must not enter cooldown: %+v", acct.ID, h)
		}
	}
}

func TestKiroEffortAndContextEstimateOnSameRequest(t *testing.T) {
	var calls int
	s, key, c := nativeKiroServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Fields struct {
				OutputConfig struct {
					Effort string
				} `json:"output_config"`
			} `json:"additionalModelRequestFields"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Fields.OutputConfig.Effort != "high" {
			t.Errorf("forwarded effort = %q, decode error = %v", body.Fields.OutputConfig.Effort, err)
		}
		w.Write(kiroFrame("assistantResponseEvent", `{"content":"ok"}`))
		w.Write(kiroFrame("contextUsageEvent", `{"contextUsagePercentage":10}`))
	})
	addKiro(t, s, c, "us-east-1", true)
	s.Reg.ReplaceProvider(provider.Kiro, "us-east-1", []provider.Model{{
		ID: "kmodel", StreamOnly: true, Context: 200000,
		Reasoning: &provider.ReasoningCapability{Controls: map[provider.Protocol]provider.ReasoningControl{
			provider.ChatProtocol: {
				Status: "declared", EffortLevels: []string{"high"},
				Evidence: provider.ReasoningEvidence{Kind: "upstream_declared", Reference: provider.KiroOutputConfigEffortRef},
			},
		}},
	}})
	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"kiro/us-east-1/kmodel","stream":true,"stream_options":{"include_usage":true},"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	if calls != 1 || w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"prompt_tokens":20000`) || !strings.Contains(w.Body.String(), `"estimated":true`) {
		t.Fatalf("calls=%d status=%d stream=%s", calls, w.Code, w.Body.String())
	}
	logs := s.Store.Logs(1)
	if len(logs) != 1 || logs[0].Usage.Known || logs[0].Usage.Partial || logs[0].Usage.InputTokens != 0 || logs[0].EstimatedCost != nil {
		t.Fatalf("unexpected settlement for context estimate: %+v", logs)
	}
}
