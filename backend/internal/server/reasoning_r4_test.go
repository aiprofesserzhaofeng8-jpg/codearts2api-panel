package server

import (
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/registry"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReasoningR4NativeAndWorkBuddy(t *testing.T) {
	for _, platform := range []string{"codearts", "workbuddy"} {
		t.Run(platform, func(t *testing.T) {
			var sent map[string]json.RawMessage
			calls := 0
			capture := func(r *http.Request) {
				calls++
				sent = nil
				if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
					t.Error(err)
				}
			}
			var s *Server
			var key string
			model := "deepseek-v4.1-flash"
			if platform == "codearts" {
				s, key = responseTestServer(t, func(r *http.Request) (*http.Response, error) {
					capture(r)
					return responseUpstream(r, responsesTextFixture), nil
				})
				s.Reg.Replace([]registry.Model{{ID: model, Context: 65536, MaxOutput: 4096, StreamOnly: true}})
			} else {
				s, key, _ = nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
					capture(r)
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, responsesTextFixture)
				})
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				s.Reg.ReplaceProvider(provider.WorkBuddy, "cn", []provider.Model{{ID: model, Context: 65536, MaxOutput: 4096, StreamOnly: true}})
				model = "workbuddy/cn/" + model
			}
			p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
			p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}
			if err := s.Store.SetModelPolicyAndSave(model, p); err != nil {
				t.Fatal(err)
			}
			sourceID := model
			if platform == "codearts" {
				sourceID = "codearts/" + model
			}
			shared, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "r4-fixture", Enabled: true, Sources: []config.ModelSource{{ID: sourceID, Enabled: true}, {ID: "teleagent/cn/chat-flash", Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{model: p, "teleagent/cn/chat-flash": p})
			if err != nil {
				t.Fatal(err)
			}
			grantFixtureAccounts(t, s.Store)
			markModelsFresh(s)
			for _, public := range []string{model, shared.Name} {
				for _, stream := range []bool{false, true} {
					for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
						for _, effort := range []string{"", "low", "medium", "high", "xhigh", "max"} {
							body := map[string]any{"model": public, "stream": stream, "max_tokens": 128, "messages": []map[string]string{{"role": "user", "content": "hi"}}}
							if path == "/v1/responses" {
								delete(body, "messages")
								delete(body, "max_tokens")
								body["input"] = "hi"
								body["max_output_tokens"] = 128
								if effort != "" {
									body["reasoning"] = map[string]string{"effort": effort}
								}
							} else if effort != "" {
								body["reasoning_effort"] = effort
							}
							w := responseRequest(s, key, path, string(mustJSON(body)))
							want := effort
							if want == "" {
								want = "medium"
							}
							if w.Code != 200 || string(sent["reasoning_effort"]) != `"`+want+`"` {
								t.Fatal(public, path, effort, w.Code, w.Body.String(), string(sent["reasoning_effort"]))
							}
							a := s.Store.Logs(1)[0].AttemptDetails[0]
							if a.Model != model || a.ReasoningEncoded != want {
								t.Fatal(a)
							}
						}
					}
				}
			}
			for _, tc := range []struct {
				extra  string
				status int
			}{
				{`"reasoning_effort":"invalid"`, 400}, {`"enable_thinking":false`, 400},
				{`"thinking":{"type":"disabled"}`, 200},
			} {
				before := calls
				w := responseRequest(s, key, "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}],`+tc.extra+`}`)
				if w.Code != tc.status || (tc.status == 400 && calls != before) {
					t.Fatal(tc, w.Code, w.Body.String())
				}
				if tc.status == 200 && (string(sent["thinking"]) != `{"type":"disabled"}` || len(sent["reasoning_effort"]) != 0) {
					t.Fatal("explicit disabled overwritten", sent)
				}
				if tc.status == 200 {
					a := s.Store.Logs(1)[0].AttemptDetails[0]
					if a.ReasoningRequested != "disabled" || a.ReasoningEffective != "disabled" || a.ReasoningEncoded != "disabled" {
						t.Fatal("disabled diagnostic lost", a)
					}
				}
			}
			// Native Messages disabled is the existing bridge contract, not effort support.
			w := responseRequest(s, key, "/v1/messages", `{"model":"`+model+`","max_tokens":128,"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"}}`)
			if w.Code != 200 || !strings.Contains(string(sent["thinking"]), "disabled") {
				t.Fatal(w.Code, w.Body.String())
			}
			noneStatus := 400
			if platform == "workbuddy" {
				noneStatus = 200
			}
			w = responseRequest(s, key, "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"none"}`)
			if w.Code != noneStatus {
				t.Fatal(w.Code, w.Body.String())
			}
			for _, pool := range s.Store.PoolSnapshot() {
				if pool.InFlight != 0 {
					t.Fatal("lease leaked")
				}
			}
		})
	}
}
