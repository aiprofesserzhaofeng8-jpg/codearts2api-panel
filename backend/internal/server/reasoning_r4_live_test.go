package server

import (
	"bytes"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/registry"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Explicit R4 candidate acceptance; four calls maximum through the existing
// authenticated gateway. Fixtures never read or replace platform credentials.
func TestReasoningR4LiveCandidate(t *testing.T) {
	if os.Getenv("CODEARTS_REASONING_R4_LIVE") != "1" {
		t.Skip("explicit live acceptance only")
	}
	base, key := os.Getenv("CODEARTS_REASONING_RELAY"), os.Getenv("CODEARTS_API_KEY")
	if base != "http://127.0.0.1:10087" || key == "" {
		t.Fatal("expected loopback relay and gateway key")
	}
	for _, platform := range []string{"codearts", "workbuddy"} {
		t.Run(platform, func(t *testing.T) {
			model, relayModel := "deepseek-v4.1-flash", "codearts/deepseek-v4.1-flash"
			if platform == "workbuddy" {
				model = "workbuddy/cn/deepseek-v4.1-flash"
				relayModel = model
			}
			calls := 0
			relay := func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 2 {
					t.Error("live call limit")
					return responseUpstream(r, ""), nil
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					return nil, err
				}
				body["model"], _ = json.Marshal(relayModel)
				raw, _ := json.Marshal(body)
				req, err := http.NewRequestWithContext(r.Context(), "POST", base+"/v1/chat/completions", bytes.NewReader(raw))
				if err != nil {
					return nil, err
				}
				req.Header.Set("Authorization", "Bearer "+key)
				req.Header.Set("Content-Type", "application/json")
				return (&http.Client{Timeout: 90 * time.Second}).Do(req)
			}
			var s *Server
			var consumer string
			if platform == "codearts" {
				s, consumer = responseTestServer(t, relay)
				s.Reg.Replace([]registry.Model{{ID: model, Context: 65536, MaxOutput: 4096, StreamOnly: true}})
			} else {
				s, consumer, _ = nativeWBServer(t, func(w http.ResponseWriter, r *http.Request) {
					resp, err := relay(r)
					if err != nil {
						http.Error(w, "relay failed", 502)
						return
					}
					defer resp.Body.Close()
					w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
					w.WriteHeader(resp.StatusCode)
					_, _ = io.Copy(w, resp.Body)
				})
				addWB(t, s, "cn", time.Now().Add(time.Hour).Unix())
				s.Reg.ReplaceProvider(provider.WorkBuddy, "cn", []provider.Model{{ID: "deepseek-v4.1-flash", Context: 65536, MaxOutput: 4096, StreamOnly: true}})
			}
			p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
			p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated", DefaultEffort: "medium"}
			if err := s.Store.SetModelPolicyAndSave(model, p); err != nil {
				t.Fatal(err)
			}
			shared, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "r4-live-" + platform, Enabled: true, Sources: []config.ModelSource{{ID: relayModel, Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{model: p})
			if err != nil {
				t.Fatal(err)
			}
			grantFixtureAccounts(t, s.Store)
			markModelsFresh(s)
			w := responseRequest(s, consumer, "/v1/responses", `{"model":"`+shared.Name+`","input":"What is 17*23? Reply with the number only.","max_output_tokens":2048}`)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "391") {
				t.Fatal("candidate default failed", w.Code)
			}
			attempt := s.Store.Logs(1)[0].AttemptDetails[0]
			if attempt.ReasoningEncoded != "medium" || attempt.Model != model {
				t.Fatal(attempt)
			}
			t.Logf("source=%s shared Responses default=medium input=%d output=%d reasoning=%d", model, attempt.Usage.InputTokens, attempt.Usage.OutputTokens, attempt.Usage.ReasoningTokens)
			candidate := httptest.NewServer(s.Handler())
			defer candidate.Close()
			level, want := "xhigh", "xhigh"
			if platform == "workbuddy" {
				level, want = "off", "none"
			}
			cmd := reasoningPiCommand(t, candidate.URL, consumer, shared.Name, level)
			b, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(b), "391") {
				t.Fatal("Pi acceptance failed", err)
			}
			attempt = s.Store.Logs(1)[0].AttemptDetails[0]
			if attempt.Model != model || attempt.ReasoningEncoded != want {
				t.Fatal(attempt)
			}
			t.Logf("source=%s Pi %s -> %s input=%d output=%d reasoning=%d calls=%d", model, level, want, attempt.Usage.InputTokens, attempt.Usage.OutputTokens, attempt.Usage.ReasoningTokens, calls)
		})
	}
}
