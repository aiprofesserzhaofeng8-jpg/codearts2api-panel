package raccoon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/provider"
)

func TestCatalogParsesDeclaredThinkingLevels(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix()), "sub": "u1"})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `","uid":"u1"}`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != LLMPrefix+CatalogPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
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
								"raccoon_thinking": {
									"can_disable": true,
									"levels": ["off", "level_1", "level_3", "level_5", "level_3"]
								}
							}
						},
						{
							"name": "sn-option-objects",
							"display_name": "Option Objects",
							"params": {
								"raccoon_thinking": {
									"options": [{"value": "level_2"}, {"level": "level_4"}, {"value": "disabled"}]
								}
							}
						},
						{
							"name": "sn-no-levels",
							"display_name": "No Levels",
							"params": {
								"raccoon_thinking": {
									"can_disable": true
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
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	models, err := c.Models(context.Background(), rawCred)
	if err != nil {
		t.Fatalf("Models failed: %v", err)
	}
	byID := make(map[string]provider.Model, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}

	qwen := byID["sn-qwen4-max"]
	if qwen.Reasoning == nil {
		t.Fatal("expected upstream_declared reasoning for sn-qwen4-max")
	}
	qCtrl := qwen.Reasoning.Controls[provider.ChatProtocol]
	if qCtrl.Status != "declared" ||
		qCtrl.Evidence.Kind != "upstream_declared" ||
		qCtrl.Evidence.Reference != provider.RaccoonThinkingLevelsRef ||
		qCtrl.Disable != "unknown" ||
		qCtrl.Adaptive != "unknown" ||
		!slices.Equal(qCtrl.EffortLevels, []string{"level_1", "level_3", "level_5"}) {
		t.Fatalf("unexpected sn-qwen4-max reasoning control: %+v", qCtrl)
	}

	objModel := byID["sn-option-objects"]
	if objModel.Reasoning == nil {
		t.Fatal("expected upstream_declared reasoning for sn-option-objects")
	}
	if !slices.Equal(objModel.Reasoning.Controls[provider.ChatProtocol].EffortLevels, []string{"level_2", "level_4"}) {
		t.Fatalf("unexpected option-object effort levels: %+v", objModel.Reasoning.Controls[provider.ChatProtocol].EffortLevels)
	}

	if byID["sn-no-levels"].Reasoning != nil {
		t.Fatalf("expected nil reasoning when no levels declared, got %+v", byID["sn-no-levels"].Reasoning)
	}
	if byID["sn-plain"].Reasoning != nil {
		t.Fatalf("expected nil reasoning without params.raccoon_thinking, got %+v", byID["sn-plain"].Reasoning)
	}
}

func TestReasoningEffortDeclarativeForwardingAndRejection(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix()), "sub": "u1"})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `","uid":"u1"}`)

	var calls atomic.Int32
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(b, &decoded)
		lastBody = decoded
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
	}))
	defer srv.Close()

	c := New()
	c.Origin = srv.URL
	c.HTTP = srv.Client()

	t.Run("declared_level_forwarded_verbatim", func(t *testing.T) {
		before := calls.Load()
		err := c.Stream(context.Background(), rawCred, provider.Request{
			Model:            "sn-qwen4-max",
			Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_3"}`),
			ReasoningEfforts: []string{"level_1", "level_3", "level_5"},
		}, func([]byte) error { return nil })
		if err != nil {
			t.Fatalf("Stream failed: %v", err)
		}
		if calls.Load() != before+1 {
			t.Fatalf("expected 1 upstream call, got %d", calls.Load()-before)
		}
		if lastBody["raccoon_thinking_level"] != "level_3" {
			t.Fatalf("expected raccoon_thinking_level=level_3, got %v", lastBody["raccoon_thinking_level"])
		}
		if _, exists := lastBody["reasoning_effort"]; exists {
			t.Fatal("reasoning_effort must be stripped")
		}
	})

	t.Run("omitted_or_null_effort_omits_thinking_level", func(t *testing.T) {
		for _, body := range []string{
			`{"messages":[{"role":"user","content":"hi"}]}`,
			`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":null}`,
			`{"messages":[{"role":"user","content":"hi"}],"raccoon_thinking_level":"level_5"}`,
		} {
			err := c.Stream(context.Background(), rawCred, provider.Request{
				Model:            "sn-qwen4-max",
				Body:             []byte(body),
				ReasoningEfforts: []string{"level_1", "level_3", "level_5"},
			}, func([]byte) error { return nil })
			if err != nil {
				t.Fatalf("Stream failed for %s: %v", body, err)
			}
			if _, exists := lastBody["raccoon_thinking_level"]; exists {
				t.Fatalf("unexpected raccoon_thinking_level for %s: %+v", body, lastBody)
			}
		}
	})

	t.Run("undeclared_or_out_of_list_rejects_400_without_upstream_call", func(t *testing.T) {
		before := calls.Load()
		cases := []struct {
			name string
			req  provider.Request
		}{
			{
				name: "undeclared_model",
				req: provider.Request{
					Model: "sn-plain",
					Body:  []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_3"}`),
				},
			},
			{
				name: "openai_name_not_in_upstream_declared_levels",
				req: provider.Request{
					Model:            "sn-qwen4-max",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"low"}`),
					ReasoningEfforts: []string{"level_1", "level_3", "level_5"},
				},
			},
			{
				name: "level_not_in_declared_list",
				req: provider.Request{
					Model:            "sn-qwen4-max",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"level_2"}`),
					ReasoningEfforts: []string{"level_1", "level_3", "level_5"},
				},
			},
			{
				name: "empty_string_effort",
				req: provider.Request{
					Model:            "sn-qwen4-max",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":""}`),
					ReasoningEfforts: []string{"level_1", "level_3"},
				},
			},
			{
				name: "non_string_effort",
				req: provider.Request{
					Model:            "sn-qwen4-max",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":3}`),
					ReasoningEfforts: []string{"level_1", "level_3"},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := c.Stream(context.Background(), rawCred, tc.req, func([]byte) error { return nil })
				var pe *provider.Error
				if !errors.As(err, &pe) || pe.Status != http.StatusBadRequest || pe.AccountFault {
					t.Fatalf("expected 400 non-fault error, got %v", err)
				}
			})
		}
		if calls.Load() != before {
			t.Fatalf("rejected requests must not hit upstream: got %d calls", calls.Load()-before)
		}
	})
}
