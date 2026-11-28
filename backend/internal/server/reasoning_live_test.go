package server

import (
	"bytes"
	"codearts2api/internal/accounts"
	"codearts2api/internal/config"
	"codearts2api/internal/mobileclaw"
	"codearts2api/internal/provider"
	"codearts2api/internal/teleagent"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in acceptance: candidate HTTP handlers/routing and real platform encoding,
// then an existing authorized gateway relays to upstream. No runtime state copy
// or refresh token is needed. Never describe this as a production deployment.
func TestReasoningLiveViaAuthorizedGateway(t *testing.T) {
	if os.Getenv("CODEARTS_REASONING_LIVE") != "1" {
		t.Skip("explicit live acceptance only")
	}
	base := os.Getenv("CODEARTS_REASONING_RELAY")
	key := os.Getenv("CODEARTS_API_KEY")
	if base != "http://127.0.0.1:10087" || key == "" {
		t.Fatal("expected explicit loopback relay and gateway key")
	}
	for _, platform := range []string{provider.TeleAgent, provider.MobileClaw} {
		t.Run(platform, func(t *testing.T) {
			rawID := "chat-flash"
			piLevel, encoded := "high", "high"
			if selected := os.Getenv("CODEARTS_TEST_TELEAGENT_MODEL"); platform == provider.TeleAgent && selected != "" {
				switch selected {
				case "chat-pro", "chat-flagship", "chat-nano":
					rawID = selected
				default:
					t.Fatal("unsupported live fixture model")
				}
			}
			if platform == provider.MobileClaw {
				rawID = "glm-5.3"
				if selected := os.Getenv("CODEARTS_TEST_MOBILECLAW_MODEL"); selected != "" {
					if selected != "deepseek-v4.1-flash" {
						t.Fatal("unsupported MobileClaw fixture model")
					}
					rawID, piLevel, encoded = selected, "off", "none"
				}
			}
			model := platform + "/cn/" + rawID
			calls := 0
			relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == teleagent.UserPath {
					io.WriteString(w, `{"code":0,"data":{"accountId":"teleagent-fixture"}}`)
					return
				}
				calls++
				if calls > 5 {
					http.Error(w, "acceptance limit", 429)
					return
				}
				var body map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					http.Error(w, "invalid candidate request", 400)
					return
				}
				body["model"], _ = json.Marshal(model)
				encoded, _ := json.Marshal(body)
				ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, "POST", base+"/v1/chat/completions", bytes.NewReader(encoded))
				req.Header.Set("Authorization", "Bearer "+key)
				req.Header.Set("Content-Type", "application/json")
				response, err := http.DefaultClient.Do(req)
				if err != nil {
					http.Error(w, "relay unavailable", 502)
					return
				}
				defer response.Body.Close()
				w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
				w.WriteHeader(response.StatusCode)
				_, _ = io.Copy(w, response.Body)
			}))
			defer relay.Close()
			s := adminTestServerWithKeys(t, []string{"fixture"})
			s.Providers = provider.NewRegistry()
			if platform == provider.TeleAgent {
				c := teleagent.New()
				c.Origin = relay.URL
				_ = s.Providers.Register(c)
				teleagentAccount(t, s, c)
			} else {
				c := mobileclaw.New()
				c.Origin = relay.URL
				_ = s.Providers.Register(c)
				claims := fmt.Sprintf(`{"uid":"fixture-user","aip":"fixture-provider","exp":%d}`, time.Now().Add(time.Hour).Unix())
				raw := mustJSON(mobileclaw.Credentials{Token: "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".signature", UserID: "fixture-user", DeviceID: "fixture-device"})
				s.Store.UpsertAccount(&accounts.Account{ID: "mc", Provider: platform, Scope: "cn", ExternalID: "fixture-user", Credentials: raw, Enabled: true})
			}
			s.Reg.ReplaceProvider(platform, "cn", []provider.Model{{ID: rawID, Context: 32768, MaxOutput: 4096}})
			p := config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
			p.ReasoningPolicy = config.ReasoningPolicy{Mode: "validated"}
			if err := s.Store.SetModelPolicyAndSave(model, p); err != nil {
				t.Fatal(err)
			}
			shared, err := s.Store.SaveUnifiedModel(config.UnifiedModel{Name: "reasoning-live-" + platform, Enabled: true, Sources: []config.ModelSource{{ID: model, Enabled: true}}}, &p, 0, s.Store.UnifiedSnapshot().Revision, map[string]config.ModelPolicy{model: p})
			if err != nil {
				t.Fatal(err)
			}
			grantFixtureAccounts(t, s.Store)
			consumer := s.Store.Keys()[0].Key
			markModelsFresh(s)
			levels := []string{"", "low", "high", "max"}
			if os.Getenv("CODEARTS_REASONING_RESUME") == "pi" || os.Getenv("CODEARTS_REASONING_RESUME") == "1" && platform == provider.TeleAgent {
				levels = nil
			}
			for _, level := range levels {
				body := map[string]any{"model": model, "max_tokens": 1024, "messages": []any{map[string]string{"role": "user", "content": "What is 17*23? Reply with the number only."}}}
				if level != "" {
					body["reasoning_effort"] = level
				}
				if level == "high" {
					body["model"] = shared.Name
				}
				w := responseRequest(s, consumer, "/v1/chat/completions", string(mustJSON(body)))
				if w.Code != 200 || !strings.Contains(w.Body.String(), "391") {
					t.Fatalf("live %s status=%d answer check failed", level, w.Code)
				}
				log := s.Store.Logs(1)[0]
				if log.FinishReason == "length" {
					t.Fatal("truncated")
				}
				t.Logf("source=%s effort=%q status=%d input=%d output=%d reasoning=%d", model, level, w.Code, log.Usage.InputTokens, log.Usage.OutputTokens, log.Usage.ReasoningTokens)
			}
			// Actual Pi process -> candidate public model -> existing gateway -> upstream.
			candidate := httptest.NewServer(s.Handler())
			defer candidate.Close()
			cmd := reasoningPiCommand(t, candidate.URL, consumer, shared.Name, piLevel)
			b, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(b), "391") {
				t.Fatal("live Pi acceptance failed", err, strings.ReplaceAll(strings.ReplaceAll(string(b), key, "[redacted]"), consumer, "[fixture-key]"))
			}
			log := s.Store.Logs(1)[0]
			a := log.AttemptDetails[0]
			if a.ReasoningEncoded != encoded || a.Model != model {
				t.Fatal("Pi effort/source mismatch")
			}
			t.Logf("Pi public=%s source=%s effort=%s input=%d output=%d reasoning=%d calls=%d", shared.Name, model, encoded, log.Usage.InputTokens, log.Usage.OutputTokens, log.Usage.ReasoningTokens, calls)
		})
	}
}

func reasoningPiCommand(t *testing.T, base, key, model, level string) *exec.Cmd {
	t.Helper()
	launcher, err := filepath.Abs("../../../scripts/connect-client.py")
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "python3", launcher, "pi", "--url", base, "--model", model,
		"--config-dir", folder, "--", "--thinking", level, "--print", "--no-session", "--no-tools",
		"--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-context-files",
		"--offline", "What is 17*23? Reply with the number only.")
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), "CODEARTS_API_KEY="+key, "PI_OFFLINE=1")
	return cmd
}
