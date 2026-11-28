package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"codearts2api/internal/access"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
	"codearts2api/internal/teleagent"
)

func TestReasoningControlsThroughGatewayAndAtomicRetry(t *testing.T) {
	calls := 0
	failNext := false
	sent := ""
	s, _, up, _ := subscriptionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == teleagent.UserPath {
			io.WriteString(w, `{"code":0,"data":{"accountId":"teleagent-fixture"}}`)
			return
		}
		if r.URL.Path != teleagent.ChatPath {
			t.Error("unexpected path", r.URL.Path)
		}
		calls++
		if failNext {
			failNext = false
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"error":{"message":"temporary fixture failure"}}`)
			return
		}
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = string(body["reasoning_effort"])
		if string(body["model"]) != `"chat-flash"` {
			t.Error("wrong source", string(body["model"]))
		}
		teleagentComplete(w, false)
	})
	c := teleagent.New()
	c.Origin = strings.TrimSuffix(up.API, "/openai/v1")
	if err := s.Providers.Register(c); err != nil {
		t.Fatal(err)
	}
	teleagentAccount(t, s, c)
	catalogFixtureAccount(t, s, provider.Trae, "cn")
	s.Reg.ReplaceProvider(provider.Trae, "cn", []provider.Model{{ID: "unknown", Context: 32768, MaxOutput: 4096}})
	grantFixtureAccounts(t, s.Store)
	key := s.Store.Keys()[0].Key
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "high"}
	const raw = "teleagent/cn/chat-flash"
	if err := s.Store.SetModelPolicyAndSave(raw, p); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetModelPolicyAndSave("trae/cn/unknown", config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]); err != nil {
		t.Fatal(err)
	}
	sources := []config.ModelSource{{ID: raw, Enabled: true}, {ID: "trae/cn/unknown", Enabled: true}}
	shared, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "reasoning-fixture", Enabled: true, Sources: sources}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{raw: p, "trae/cn/unknown": p})
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	send := func(model string, extra map[string]any, stream bool) *strings.Reader {
		body := map[string]any{"model": model, "stream": stream, "messages": []any{map[string]string{"role": "user", "content": "hi"}}}
		for k, v := range extra {
			body[k] = v
		}
		return strings.NewReader(string(mustJSON(body)))
	}
	for _, model := range []string{raw, shared.Name} {
		for _, stream := range []bool{false, true} {
			for _, effort := range []string{"", "low", "high", "max"} {
				extra := map[string]any{}
				if effort != "" {
					extra["reasoning_effort"] = effort
				}
				reader := send(model, extra, stream)
				b, _ := io.ReadAll(reader)
				w := responseRequest(s, key, "/v1/chat/completions", string(b))
				want := effort
				if want == "" {
					want = "high"
				}
				if w.Code != 200 || sent != `"`+want+`"` {
					t.Fatal(model, effort, w.Code, w.Body.String(), sent)
				}
				logs := s.Store.Logs(1)
				a := logs[0].AttemptDetails[0]
				if a.ReasoningEffective != want || a.ReasoningEncoded != want || a.ReasoningRequested != effort || a.Model != raw {
					t.Fatal(a)
				}
			}
		}
		for _, extra := range []map[string]any{{"reasoning_effort": "medium"}, {"reasoning_effort": "xhigh"}, {"reasoning_effort": "none"}, {"reasoning_effort": map[string]any{}}, {"reasoning_effort": nil}, {"thinking": map[string]string{"type": "disabled"}}} {
			before := calls
			b, _ := io.ReadAll(send(model, extra, false))
			w := responseRequest(s, key, "/v1/chat/completions", string(b))
			if w.Code != 400 || calls != before {
				t.Fatal("invalid control reached upstream", w.Code, w.Body.String())
			}
		}
	}
	// Published metadata agrees across list/profile for the authorized shared name.
	w := nativeProfileGET(s, key, "/v1/client-profile?model="+shared.Name)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"effort_levels":["low","high","max"]`) || !strings.Contains(w.Body.String(), `"mode":"validated"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	// No compatible capacity must not fall back to the unknown Trae transport.
	before := calls
	s.Store.SetAccountPaused("teleagent-fixture", true)
	b, _ := io.ReadAll(send(shared.Name, map[string]any{"reasoning_effort": "high"}, false))
	w = responseRequest(s, key, "/v1/chat/completions", string(b))
	if w.Code == 200 || calls != before {
		t.Fatal("escaped compatible source set", w.Code)
	}
	s.Store.SetAccountPaused("teleagent-fixture", false)
	// A transient failure can switch accounts, but cannot widen the source set.
	second := s.Store.Account("teleagent-fixture")
	second.ID = "teleagent-second"
	second.ExternalID = "teleagent-second"
	second.Name = "TeleAgent second"
	fixture := teleagentFixture()
	fixture["token"] = "fixture:e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"accountId":"teleagent-second","exp":2000000000}`)) + ".signature"
	second.Credentials, _, err = c.Normalize(mustJSON(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.UpsertAccountAndSave(second, false); err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	s.Store.UpdateSettings(func(settings *storage.Settings) { settings.MaxRetries = 2 })
	before = calls
	failNext = true
	w = responseRequest(s, key, "/v1/chat/completions", string(b))
	if w.Code != 200 || calls != before+2 {
		t.Fatal("compatible retry failed", w.Code, w.Body.String(), calls-before)
	}
	attempts := s.Store.Logs(1)[0].AttemptDetails
	if len(attempts) != 2 || attempts[0].Account == attempts[1].Account {
		t.Fatal("expected an account switch", attempts)
	}
	for _, a := range attempts {
		if a.Model != raw || a.ReasoningEncoded != "high" {
			t.Fatal("retry escaped reasoning contract", a)
		}
	}
	// Admission catches policy edits made after a request snapshot, under the lock.
	control := config.ReasoningAdmission{PolicyKey: raw, Policy: p.ReasoningPolicy, Intent: provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: "high"}}
	p.ReasoningPolicy = config.ReasoningPolicy{}
	if err := s.Store.SetModelPolicyAndSave(raw, p); err != nil {
		t.Fatal(err)
	}
	_, _, release, err := s.Store.AcquireReasoningAccount("", "", []string{raw}, nil, key, access.UnifiedSelection{}, control)
	release()
	if err == nil {
		t.Fatal("stale policy admitted")
	}
	// Legacy unsupported values are still forwarded for the caller/upstream to decide.
	b, _ = io.ReadAll(send(raw, map[string]any{"reasoning_effort": "custom"}, false))
	w = responseRequest(s, key, "/v1/chat/completions", string(b))
	if w.Code != 200 || sent != `"custom"` {
		t.Fatal("legacy changed", w.Code, w.Body.String())
	}
	// A visible but non-callable model keeps the saved mode, without capability.
	// Profile access still follows its existing permission boundary.
	for _, group := range s.Store.CanonicalGroups() {
		if group.Name != "fixture clients" {
			continue
		}
		for i := range group.UnifiedModels {
			if group.UnifiedModels[i].ModelID == shared.ID {
				group.UnifiedModels[i].Callable = false
				group.UnifiedModels[i].SourceMode = "selected"
				group.UnifiedModels[i].SourceIDs = []string{}
			}
		}
		if _, err := s.Store.SaveUnifiedGroup(group, group.Revision); err != nil {
			t.Fatal(err)
		}
	}
	w = nativeProfileGET(s, key, "/v1/models")
	var list struct {
		Data []struct {
			ID        string          `json:"id"`
			Reasoning json.RawMessage `json:"reasoning_control"`
		} `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	found := false
	for _, row := range list.Data {
		if row.ID == shared.Name {
			found = true
			if !strings.Contains(string(row.Reasoning), `"mode":"validated"`) || !strings.Contains(string(row.Reasoning), `"capability":null`) {
				t.Fatal(string(row.Reasoning))
			}
			profile := nativeProfileGET(s, key, "/v1/client-profile?model="+shared.Name)
			if profile.Code != 403 {
				t.Fatal(profile.Code, profile.Body.String())
			}
		}
	}
	if !found {
		t.Fatal("visible shared model missing")
	}
}
