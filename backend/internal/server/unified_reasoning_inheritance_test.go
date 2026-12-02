package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/awsquick"
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
)

type captureQuickAdapter struct {
	*awsquick.Client
	efforts []string
}

func (a *captureQuickAdapter) Stream(_ context.Context, _ json.RawMessage, r provider.Request, emit func([]byte) error) error {
	var body struct {
		Effort string `json:"reasoning_effort"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		return err
	}
	a.efforts = append(a.efforts, body.Effort)
	return emit([]byte(`{"choices":[{"index":0,"delta":{"content":"fixture"},"finish_reason":"stop"}]}`))
}

func TestUnifiedInheritedQuickControls(t *testing.T) {
	s, key := unifiedAPIFixture(t)
	const raw = "awsquick/global/fast"
	const name = "awsquick-fast"
	adapter := &captureQuickAdapter{Client: awsquick.New()}
	if err := s.Providers.Register(adapter); err != nil {
		t.Fatal(err)
	}
	creds := mustJSON(map[string]any{"tenant_url": "https://cell001.dp.appintegrations.us-east-1.prod.plato.ai.aws.dev", "idc_region": "us-east-1", "access_token": "fixture", "refresh_token": "fixture", "client_id": "client", "client_secret": "fixture", "actor_arn": "fixture-actor", "expires_at": time.Now().Add(time.Hour).Unix()})
	s.Store.UpsertAccount(&accounts.Account{ID: "fixture-quick", Provider: provider.AWSQuick, Scope: "global", ExternalID: "fixture-actor", Credentials: creds, Enabled: true})
	s.Reg.ReplaceProvider(provider.AWSQuick, "global", []provider.Model{{ID: "fast", SupportedProtocols: []provider.Protocol{provider.ChatProtocol}, StreamOnly: true}})
	short := map[string]any{"inherit_limits": true, "reasoning_policy": map[string]string{"mode": "validated", "default_effort": "medium"}}
	body := unifiedCreateBody(s, name)
	body["sources"] = []config.ModelSource{{ID: raw, Enabled: true}, {ID: "trae/cn/verified-v1", Enabled: true}}
	body["client_policy"] = short
	const base = "/admin/api/unified-models"
	for _, invalid := range []any{map[string]any{"inherit_limits": true}, map[string]any{"inherit_limits": true, "reasoning_policy": short["reasoning_policy"], "context_window": 0}, map[string]any{"inherit_limits": true, "reasoning_policy": nil}} {
		body["client_policy"] = invalid
		if w := adminProbeRequest(t, s, "POST", base, string(mustJSON(body))); w.Code < 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	body["client_policy"] = short
	w := adminProbeRequest(t, s, "POST", base, string(mustJSON(body)))
	var detail catalog.UnifiedDetail
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &detail) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	path := base + "/" + detail.Model.ID
	w = adminProbeRequest(t, s, "GET", path, "")
	var stored struct {
		Policy map[string]any `json:"client_policy"`
	}
	if json.Unmarshal(w.Body.Bytes(), &stored) != nil || len(stored.Policy) != 2 || stored.Policy["inherit_limits"] != true {
		t.Fatal(w.Code, w.Body.String())
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	profile := func() map[string]any {
		t.Helper()
		w := nativeProfileGET(s, key, "/v1/client-profile?model="+name)
		var p map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return p
	}
	// A catalog refresh can temporarily remove a configured source. The public
	// reasoning policy remains visible, while its missing limits stay absent.
	s.Reg.ReplaceProvider(provider.AWSQuick, "global", nil)
	absent := profile()
	if absent["context_window"] != nil || absent["reasoning_control"].(map[string]any)["default_effort"] != "medium" {
		t.Fatal(absent)
	}
	s.Reg.ReplaceProvider(provider.AWSQuick, "global", []provider.Model{{ID: "fast", SupportedProtocols: []provider.Protocol{provider.ChatProtocol}, StreamOnly: true}})
	p := profile()
	if p["context_window"] != float64(32768) || p["reasoning_control"].(map[string]any)["default_effort"] != "medium" || p["claude_code"].(map[string]any)["effort_control"] != true {
		t.Fatal(p)
	}
	// Add a supported source recommendation; the unified limits must now follow it.
	limits := config.ModelPolicy{ContextWindow: 16384, MaxOutputTokens: 2048, ReserveTokens: 8192, TriggerTokens: 8192, KeepRecentTokens: 4096, SummaryMaxTokens: 2048}
	if err := s.Store.SetModelPolicyAndSave(raw, limits); err != nil {
		t.Fatal(err)
	}
	p = profile()
	if p["context_window"] != float64(16384) || p["reasoning_control"].(map[string]any)["default_effort"] != "medium" {
		t.Fatal(p)
	}
	var listed struct {
		Data []struct {
			ID        string
			Reasoning struct {
				Default string `json:"default_effort"`
			} `json:"reasoning_control"`
		}
	}
	w = nativeProfileGET(s, key, "/v1/models")
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	piDefault := ""
	for _, model := range listed.Data {
		if model.ID == name {
			piDefault = model.Reasoning.Default
		}
	}
	if piDefault != "medium" {
		t.Fatal("Pi discovery did not advertise the saved default", piDefault)
	}
	var codex struct {
		Models []struct {
			Slug    string
			Default string `json:"default_reasoning_level"`
		}
	}
	w = nativeProfileGET(s, key, "/v1/models?client_version=0.172.0")
	if err := json.Unmarshal(w.Body.Bytes(), &codex); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range codex.Models {
		if m.Slug == name {
			found = true
			if m.Default != "medium" {
				t.Fatal(m)
			}
		}
	}
	if !found {
		t.Fatal("missing Codex model", w.Body.String())
	}
	send := func(effort string) *httptest.ResponseRecorder {
		body := map[string]any{"model": name, "messages": []map[string]string{{"role": "user", "content": "hello"}}}
		if effort != "" {
			body["reasoning_effort"] = effort
		}
		return responseRequest(s, key, "/v1/chat/completions", string(mustJSON(body)))
	}
	for _, e := range []string{"", "high"} {
		w = send(e)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, test := range []struct {
		path     string
		body     map[string]any
		explicit map[string]any
	}{
		{"/v1/responses", map[string]any{"model": name, "input": "hello"}, map[string]any{"reasoning": map[string]string{"effort": "high"}}},
		{"/v1/messages", map[string]any{"model": name, "max_tokens": 256, "messages": []map[string]string{{"role": "user", "content": "hello"}}}, map[string]any{"output_config": map[string]string{"effort": "high"}}},
	} {
		for _, explicit := range []bool{false, true} {
			if explicit {
				for k, v := range test.explicit {
					test.body[k] = v
				}
			}
			w = responseRequest(s, key, test.path, string(mustJSON(test.body)))
			if w.Code != 200 {
				t.Fatal(test.path, w.Code, w.Body.String())
			}
		}
	}
	want := []string{"medium", "high", "medium", "high", "medium", "high"}
	if !reflect.DeepEqual(adapter.efforts, want) {
		t.Fatal(adapter.efforts)
	}
	g := fixtureGroup(t, s.Store.CanonicalGroups(), "fixture clients")
	for i := range g.UnifiedModels {
		if g.UnifiedModels[i].ModelID == detail.Model.ID {
			g.UnifiedModels[i].SourceMode = "selected"
			g.UnifiedModels[i].SourceIDs = []string{"trae/cn/verified-v1"}
		}
	}
	if _, err := s.Store.SaveUnifiedGroup(g, g.Revision); err != nil {
		t.Fatal(err)
	}
	w = send("")
	checkModelError(t, w, 400, "unsupported_reasoning_control")
	if len(adapter.efforts) != len(want) {
		t.Fatal(adapter.efforts)
	}
	grantFixtureAccounts(t, s.Store)
	body["expected_revision"] = detail.Model.Revision
	body["expected_routing_revision"] = s.Store.UnifiedSnapshot().Revision
	body["client_policy"] = nil
	w = adminProbeRequest(t, s, "PUT", path, string(mustJSON(body)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"client_policy":null`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if got := profile()["reasoning_control"].(map[string]any); got["default_effort"] != "" || got["mode"] != "legacy" {
		t.Fatal(got)
	}
}
