package server

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/mobileclaw"
	"codearts2api/internal/provider"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReasoningMobileClawExactControlAndProtocolGate(t *testing.T) {
	calls := 0
	effort := ""
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		effort = string(body["reasoning_effort"])
		if r.URL.Path != "/desktop/v1/chat/completions" || string(body["model"]) != `"glm-5.3"` {
			t.Error("wrong route")
		}
		teleagentComplete(w, false)
	}))
	defer up.Close()
	s := adminTestServerWithKeys(t, []string{"fixture"})
	c := mobileclaw.New()
	c.Origin = up.URL
	s.Providers = provider.NewRegistry()
	_ = s.Providers.Register(c)
	claims := fmt.Sprintf(`{"uid":"fixture-user","aip":"fixture-provider","exp":%d}`, time.Now().Add(time.Hour).Unix())
	raw := mustJSON(mobileclaw.Credentials{Token: "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".signature", UserID: "fixture-user", DeviceID: "fixture-device"})
	s.Store.UpsertAccount(&accounts.Account{ID: "mc", Provider: provider.MobileClaw, Scope: "cn", ExternalID: "fixture-user", Credentials: raw, Enabled: true})
	s.Reg.ReplaceProvider(provider.MobileClaw, "cn", []provider.Model{{ID: "glm-5.3", Context: 32768, MaxOutput: 4096}})
	grantFixtureAccounts(t, s.Store)
	key := s.Store.Keys()[0].Key
	_ = s.Handler()
	markModelsFresh(s)
	model := "mobileclaw/cn/glm-5.3"
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated"}
	if err := s.Store.SetModelPolicyAndSave(model, p); err != nil {
		t.Fatal(err)
	}
	for _, level := range []string{"low", "high", "max"} {
		for _, stream := range []bool{false, true} {
			w := responseRequest(s, key, "/v1/chat/completions", string(mustJSON(map[string]any{"model": model, "stream": stream, "reasoning_effort": level, "messages": []any{map[string]string{"role": "user", "content": "hello"}}})))
			if w.Code != 200 || effort != `"`+level+`"` {
				t.Fatal(w.Code, w.Body.String(), effort)
			}
		}
	}
	for _, level := range []string{"low", "high", "max"} {
		for _, stream := range []bool{false, true} {
			w := responseRequest(s, key, "/v1/responses", string(mustJSON(map[string]any{"model": model, "stream": stream, "input": "hello", "reasoning": map[string]string{"effort": level}})))
			if w.Code != 200 || effort != `"`+level+`"` {
				t.Fatal(w.Code, w.Body.String(), effort)
			}
		}
	}
	before := calls
	for _, tc := range []struct{ path, body string }{
		{"/v1/responses", `{"model":"mobileclaw/cn/glm-5.3","input":"hello","reasoning":{"effort":"medium"}}`},
		{"/v1/messages", `{"model":"mobileclaw/cn/glm-5.3","messages":[{"role":"user","content":"hello"}],"max_tokens":64,"thinking":{"type":"enabled","budget_tokens":1024}}`},
	} {
		w := responseRequest(s, key, tc.path, tc.body)
		if w.Code != 400 || calls != before {
			t.Fatal("unsupported bridge sent", w.Code, w.Body.String())
		}
	}
	w := responseRequest(s, key, "/v1/chat/completions", `{"model":"mobileclaw/cn/glm-5.3","messages":[{"role":"user","content":"hello"}]}`)
	if w.Code != 200 || effort != "" {
		t.Fatal("no-control changed", w.Code, effort)
	}
	// A default must not leak into a Pi compaction request.
	p.ReasoningPolicy.DefaultEffort = "high"
	if err := s.Store.SetModelPolicyAndSave(model, p); err != nil {
		t.Fatal(err)
	}
	w = responseRequest(s, key, "/v1/chat/completions", `{"model":"mobileclaw/cn/glm-5.3","messages":[{"role":"system","content":"You are a context summarization assistant. Summarize."},{"role":"user","content":"hello"}]}`)
	if w.Code != 200 || effort != "" {
		t.Fatal("default entered summary", w.Code, effort)
	}
	for _, pool := range s.Store.PoolSnapshot() {
		if pool.InFlight != 0 {
			t.Fatal("lease leaked")
		}
	}
}
