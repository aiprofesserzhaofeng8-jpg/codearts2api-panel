package server

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/trae"
)

func TestReasoningNormalTraeSharedRoutingAndEncoding(t *testing.T) {
	calls := 0
	var sent map[string]any
	s, key, _ := nativeTraeServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != trae.ChatPath {
			t.Error(r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, traeTextFixture)
	})
	addTrae(t, s)
	s.Reg.ReplaceProvider(provider.Trae, "cn", []provider.Model{{ID: "kimi-k2.6", StreamOnly: true}})
	const source = "trae/cn/kimi-k2.6"
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}
	if err := s.Store.SetModelPolicyAndSave(source, p); err != nil {
		t.Fatal(err)
	}
	public, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "batch-kimi-fixture", Enabled: true, Sources: []config.ModelSource{{ID: source, Enabled: true}, {ID: "teleagent/cn/chat-flash", Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{source: p, "teleagent/cn/chat-flash": p})
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	for _, model := range []string{source, public.Name} {
		for _, stream := range []bool{false, true} {
			for _, level := range []string{"", "low", "medium", "high", "xhigh", "max"} {
				body := map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": "hi"}}, "stream": stream}
				if level != "" {
					body["reasoning_effort"] = level
				}
				w := responseRequest(s, key, "/v1/chat/completions", string(mustJSON(body)))
				want := level
				if want == "" {
					want = "medium"
				}
				if w.Code != 200 || sent["reasoning_effort"] != want || sent["config_name"] != "kimi-k2.6" {
					t.Fatal(model, level, w.Code, sent)
				}
				attempt := s.Store.Logs(1)[0].AttemptDetails[0]
				if attempt.Model != source || attempt.ReasoningEncoded != want {
					t.Fatal(attempt)
				}
			}
		}
		before := calls
		w := responseRequest(s, key, "/v1/chat/completions", string(mustJSON(map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": "hi"}}, "reasoning_effort": "bogus"})))
		if w.Code != 400 || calls != before {
			t.Fatal("unknown effort escaped gate", w.Code, calls)
		}
	}
}
func TestReasoningMessagesTraeSharedRoutingAndEncoding(t *testing.T) {
	calls := 0
	var sent map[string]any
	s, key, _ := nativeTraeServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != trae.ChatPath {
			t.Error(r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, traeTextFixture)
	})
	addTrae(t, s)
	s.Reg.ReplaceProvider(provider.Trae, "cn", []provider.Model{{ID: "kimi-k2.6", StreamOnly: true}})
	const source = "trae/cn/kimi-k2.6"
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}
	if err := s.Store.SetModelPolicyAndSave(source, p); err != nil {
		t.Fatal(err)
	}
	public, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "batch-kimi-fixture", Enabled: true, Sources: []config.ModelSource{{ID: source, Enabled: true}, {ID: "teleagent/cn/chat-flash", Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{source: p, "teleagent/cn/chat-flash": p})
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	for _, model := range []string{source, public.Name} {
		for _, stream := range []bool{false, true} {
			for _, level := range []string{"", "low", "medium", "high", "xhigh", "max"} {
				body := map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": "hi"}}, "stream": stream}
				if level != "" {
					body["output_config"] = map[string]string{"effort": level}
					body["thinking"] = map[string]string{"type": "adaptive"}
				}
				w := responseRequest(s, key, "/v1/messages", string(mustJSON(body)))
				want := level
				if want == "" {
					want = "medium"
				}
				if w.Code != 200 || sent["reasoning_effort"] != want || sent["config_name"] != "kimi-k2.6" {
					t.Fatal(model, level, w.Code, sent)
				}
				attempt := s.Store.Logs(1)[0].AttemptDetails[0]
				if attempt.Model != source || attempt.ReasoningEncoded != want {
					t.Fatal(attempt)
				}
			}
		}
		before := calls
		w := responseRequest(s, key, "/v1/messages", string(mustJSON(map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": "hi"}}, "output_config": map[string]string{"effort": "bogus"}})))
		if w.Code != 400 || calls != before {
			t.Fatal("unknown effort escaped gate", w.Code, calls)
		}
	}
}

func TestReasoningMessagesRejectsNativeOnlyControls(t *testing.T) {
	calls := 0
	s, key, _ := nativeTraeServer(t, func(w http.ResponseWriter, r *http.Request) { calls++; io.WriteString(w, traeTextFixture) })
	addTrae(t, s)
	s.Reg.ReplaceProvider(provider.Trae, "cn", []provider.Model{{ID: "kimi-k2.6", StreamOnly: true}})
	const source = "trae/cn/kimi-k2.6"
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated"}
	if err := s.Store.SetModelPolicyAndSave(source, p); err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	for _, fields := range []map[string]any{
		{"thinking": map[string]any{"type": "enabled", "budget_tokens": 4096}},
		{"thinking": map[string]string{"type": "adaptive"}},
		{"thinking": map[string]string{"type": "disabled"}, "output_config": map[string]string{"effort": "high"}},
		{"output_config": map[string]string{"effort": "bogus"}},
	} {
		fields["model"] = source
		fields["messages"] = []map[string]string{{"role": "user", "content": "hi"}}
		w := responseRequest(s, key, "/v1/messages", string(mustJSON(fields)))
		if w.Code != 400 || calls != 0 {
			t.Fatal(w.Code, calls, w.Body.String())
		}
	}
}

func TestReasoningResponsesTraeSharedRoutingAndEncoding(t *testing.T) {
	calls := 0
	var sent map[string]any
	s, key, _ := nativeTraeServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != trae.ChatPath {
			t.Error(r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, traeTextFixture)
	})
	addTrae(t, s)
	s.Reg.ReplaceProvider(provider.Trae, "cn", []provider.Model{{ID: "kimi-k2.6", StreamOnly: true}})
	const source = "trae/cn/kimi-k2.6"
	p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
	p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}
	if err := s.Store.SetModelPolicyAndSave(source, p); err != nil {
		t.Fatal(err)
	}
	public, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "batch-kimi-fixture", Enabled: true, Sources: []config.ModelSource{{ID: source, Enabled: true}, {ID: "teleagent/cn/chat-flash", Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{source: p, "teleagent/cn/chat-flash": p})
	if err != nil {
		t.Fatal(err)
	}
	grantFixtureAccounts(t, s.Store)
	markModelsFresh(s)
	for _, model := range []string{source, public.Name} {
		for _, stream := range []bool{false, true} {
			for _, level := range []string{"", "low", "medium", "high", "xhigh", "max"} {
				body := map[string]any{"model": model, "input": "hi", "stream": stream}
				if level != "" {
					body["reasoning"] = map[string]string{"effort": level}
				}
				w := responseRequest(s, key, "/v1/responses", string(mustJSON(body)))
				want := level
				if want == "" {
					want = "medium"
				}
				if w.Code != 200 || sent["reasoning_effort"] != want || sent["config_name"] != "kimi-k2.6" {
					t.Fatal(model, level, w.Code, sent)
				}
				attempt := s.Store.Logs(1)[0].AttemptDetails[0]
				if attempt.Model != source || attempt.ReasoningEncoded != want {
					t.Fatal(attempt)
				}
			}
		}
		before := calls
		w := responseRequest(s, key, "/v1/responses", string(mustJSON(map[string]any{"model": model, "input": "hi", "reasoning": map[string]string{"effort": "bogus"}})))
		if w.Code != 400 || calls != before {
			t.Fatal("unknown effort escaped gate", w.Code, calls)
		}
	}
}
