package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/bedrock"
	"codearts2api/internal/cline"
	"codearts2api/internal/officeace"
	"codearts2api/internal/provider"
	"codearts2api/internal/raccoon"
	"codearts2api/internal/teleagent"
)

func TestAdapterDeadlineHTTP(t *testing.T) {
	for _, platform := range []string{"teleagent", "trae", "officeace", "raccoon"} {
		for _, status := range []int{429, 503} {
			t.Run(fmt.Sprintf("%s/%d", platform, status), func(t *testing.T) {
				t.Parallel()
				calls := 0
				var until time.Time
				handler := func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == teleagent.UserPath {
						fmt.Fprint(w, `{"code":0,"data":{"accountId":"teleagent-fixture"}}`)
						return
					}
					calls++
					if calls > 1 {
						w.Header().Set("Content-Type", "text/event-stream")
						if platform == "trae" {
							fmt.Fprint(w, traeTextFixture)
						} else {
							teleagentComplete(w, false)
						}
						return
					}
					until = time.Now().UTC().Truncate(time.Second).Add(3 * time.Second)
					w.Header().Set("Retry-After", until.Format(http.TimeFormat))
					w.WriteHeader(status)
				}
				var s *Server
				var key, model, id string
				if platform == "trae" {
					s, key, _ = nativeTraeServer(t, handler)
					addTrae(t, s)
					model, id = "trae/cn/shared", "trae-acct"
				} else if platform == "officeace" {
					gateway, k, base, _ := subscriptionServer(t, handler)
					s, key = gateway, k
					c := officeace.New()
					c.MaaSBase = strings.TrimSuffix(base.API, "/openai/v1")
					if err := s.Providers.Register(c); err != nil {
						t.Fatal(err)
					}
					raw, identity, err := c.Normalize(mustJSON(officeace.Credentials{AccessKeyID: "fixture", SecretAccessKey: "fixture", SecurityToken: "fixture", ModelAppKey: "fixture", ModelAppSecret: "fixture"}))
					if err != nil {
						t.Fatal(err)
					}
					model, id = "officeace/cn/shared", "officeace-fixture"
					if _, err := s.Store.UpsertAccountAndSave(&accounts.Account{ID: id, Provider: platform, Scope: "cn", ExternalID: identity.ID, Enabled: true, Credentials: raw}, false); err != nil {
						t.Fatal(err)
					}
					s.Reg.ReplaceProvider(platform, "cn", []provider.Model{{ID: "shared", StreamOnly: true}})
					grantFixtureAccounts(t, s.Store)
				} else if platform == "raccoon" {
					gateway, k, base, _ := subscriptionServer(t, handler)
					s, key = gateway, k
					c := raccoon.New()
					c.Origin = strings.TrimSuffix(base.API, "/openai/v1")
					if err := s.Providers.Register(c); err != nil {
						t.Fatal(err)
					}
					raw, identity, err := c.Normalize(mustJSON(raccoon.Credentials{AccessToken: "fixture-token", UID: "raccoon-fixture", ExpiresAtUnix: time.Now().Add(time.Hour).Unix()}))
					if err != nil {
						t.Fatal(err)
					}
					model, id = "raccoon/cn/shared", "raccoon-fixture"
					if _, err := s.Store.UpsertAccountAndSave(&accounts.Account{ID: id, Provider: platform, Scope: "cn", ExternalID: identity.ID, Enabled: true, Credentials: raw}, false); err != nil {
						t.Fatal(err)
					}
					s.Reg.ReplaceProvider(platform, "cn", []provider.Model{{ID: "shared", StreamOnly: true}})
					grantFixtureAccounts(t, s.Store)
				} else {
					gateway, k, base, _ := subscriptionServer(t, handler)
					s, key = gateway, k
					adapter := teleagent.New()
					adapter.Origin = strings.TrimSuffix(base.API, "/openai/v1")
					if err := s.Providers.Register(adapter); err != nil {
						t.Fatal(err)
					}
					teleagentAccount(t, s, adapter)
					grantFixtureAccounts(t, s.Store)
					model, id = "teleagent/cn/chat-pro", "teleagent-fixture"
				}
				path := "/v1/chat/completions"
				res := responseRequest(s, key, path, mappedBody(path, false, model))
				health := s.Store.ModelHealthSnapshot()[id][model]
				if res.Code != status || calls != 1 || res.Header().Get("Retry-After") == "" || health.CooldownUntil != until.Unix() {
					t.Fatalf("status=%d wait=%q calls=%d cooldown=%d want=%d", res.Code, res.Header().Get("Retry-After"), calls, health.CooldownUntil, until.Unix())
				}

				responseRequest(s, key, path, mappedBody(path, false, model))
				if calls != 1 {
					t.Fatal("upstream called during cooldown")
				}
				time.Sleep(time.Until(until))
				reply := responseRequest(s, key, path, mappedBody(path, false, model))
				if reply.Code != 200 || calls != 2 || !strings.Contains(reply.Body.String(), "_COMPLETE") {
					t.Fatalf("recovery status=%d calls=%d body=%s", reply.Code, calls, reply.Body.String())
				}
			})
		}
	}
}

func TestCodeArtsChatDeadlineHTTP(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, status := range []int{429, 503} {
			t.Run(fmt.Sprintf("stream=%t/%d", stream, status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					until := time.Now().UTC().Truncate(time.Second).Add(95 * time.Second)
					calls := 0
					s, key := responseTestServer(t, func(r *http.Request) (*http.Response, error) {
						calls++
						if calls > 1 {
							if stream {
								return responseUpstream(r, responsesTextFixture), nil
							}
							return responseUpstream(r, `{"choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}]}`), nil
						}
						resp := responseUpstream(r, "{}")
						resp.StatusCode = status
						resp.Header.Set("Retry-After", until.Format(http.TimeFormat))
						return resp, nil
					})
					path := "/v1/chat/completions"
					body := mappedBody(path, stream, "test-model")
					res := responseRequest(s, key, path, body)
					h := s.Store.ModelHealthSnapshot()["a"]["test-model"]
					if res.Code != status || res.Header().Get("Retry-After") != "95" || h.CooldownUntil != until.Unix() || calls != 1 {
						t.Fatalf("status=%d wait=%q cooldown=%d want=%d calls=%d", res.Code, res.Header().Get("Retry-After"), h.CooldownUntil, until.Unix(), calls)
					}
					time.Sleep(94 * time.Second)
					responseRequest(s, key, path, body)
					if calls != 1 {
						t.Fatalf("retried before deadline, calls=%d", calls)
					}
					time.Sleep(time.Second)
					reply := responseRequest(s, key, path, body)
					if reply.Code != 200 || calls != 2 || !strings.Contains(reply.Body.String(), "Hello") {
						t.Fatalf("recovery status=%d calls=%d body=%s", reply.Code, calls, reply.Body.String())
					}
				})
			})
		}
	}
}

func TestClassifiedDeadlineRecoveryHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, model, credential, failure string
		status                           int
	}{
		{"bedrock", "anthropic.claude-fixture", `{"aws_access_key_id":"fixture","aws_secret_access_key":"secret","aws_region":"us-east-1","model_ids":["anthropic.claude-fixture"]}`, `{"__type":"ThrottlingException"}`, 400},
		{"cline", "deepseek/deepseek-v4-flash", `{"api_key":"fixture-key","scope":"global"}`, `{"error":{"code":"inference_cap_error"}}`, 402},
		{"cline", "deepseek/deepseek-v4-flash", `{"api_key":"fixture-key","scope":"global"}`, "data: {\"error\":{\"code\":\"inference_cap_error\"}}\n\n", 200},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.name, tc.status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := adminTestServerWithKeys(t, []string{"fixture"})
				calls := 0
				until := time.Now().Add(time.Minute)
				transport := bedrockRoundTrip(func(r *http.Request) (*http.Response, error) {
					calls++
					if calls == 1 {
						resp := responseUpstream(r, tc.failure)
						resp.StatusCode = tc.status
						resp.Header.Set("Retry-After", until.UTC().Format(http.TimeFormat))
						return resp, nil
					}
					if tc.name == "bedrock" {
						resp := responseUpstream(r, bedrockFixtureStream())
						resp.Header.Set("Content-Type", "application/vnd.amazon.eventstream")
						return resp, nil
					}
					return responseUpstream(r, responsesTextFixture), nil
				})
				var adapter provider.Adapter
				if tc.name == "bedrock" {
					c := bedrock.New()
					c.HTTP.Transport = transport
					adapter = c
				} else {
					c := cline.New()
					c.HTTP.Transport = transport
					adapter = c
				}
				s.Providers = provider.NewRegistry()
				if err := s.Providers.Register(adapter); err != nil {
					t.Fatal(err)
				}
				raw, id, err := adapter.Normalize([]byte(tc.credential))
				if err != nil {
					t.Fatal(err)
				}
				s.Store.UpsertAccount(&accounts.Account{ID: "test", Provider: tc.name, Scope: id.Scope, ExternalID: id.ID, Credentials: raw, Enabled: true})
				s.Reg.ReplaceProvider(tc.name, id.Scope, []provider.Model{{ID: tc.model}})
				grantFixtureAccounts(t, s.Store)
				key := s.Store.Keys()[0].Key
				_ = s.Handler()
				markModelsFresh(s)
				model := tc.name + "/" + id.Scope + "/" + tc.model
				path := "/v1/chat/completions"
				request := func() (int, string) {
					res := responseRequest(s, key, path, mappedBody(path, false, model))
					return res.Code, res.Header().Get("Retry-After")
				}
				status, wait := request()
				if status != 429 || wait != "60" || calls != 1 {
					t.Fatalf("initial status=%d wait=%q calls=%d", status, wait, calls)
				}
				time.Sleep(59 * time.Second)
				request()
				if calls != 1 {
					t.Fatal("upstream called before deadline")
				}
				time.Sleep(time.Second)
				if status, _ := request(); status != 200 || calls != 2 {
					t.Fatalf("recovery status=%d calls=%d", status, calls)
				}
			})
		})
	}
}
