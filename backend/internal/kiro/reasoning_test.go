package kiro

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"codearts2api/internal/provider"
)

func TestCatalogParsesAdditionalModelRequestFieldsSchema(t *testing.T) {
	c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{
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
									"effort": {"type": "string", "enum": ["low", "medium", "high", "xhigh", "max", "high"]}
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
				},
				{
					"modelId": "ambiguous-model",
					"modelName": "Ambiguous",
					"additionalModelRequestFieldsSchema": {
						"type": "object",
						"properties": {
							"output_config": {"type": "object", "properties": {"effort": {"enum": ["low", "high"]}}},
							"reasoning": {"type": "object", "properties": {"effort": {"enum": ["low", "high"]}}}
						}
					}
				}
			]
		}`)
	})
	raw, _, err := c.Normalize([]byte(`{"api_key":"ksk_fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	models, err := c.Models(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]provider.Model{}
	for _, m := range models {
		byID[m.ID] = m
	}

	opus := byID["claude-opus-5"]
	if opus.Reasoning == nil {
		t.Fatal("expected upstream_declared reasoning for claude-opus-5")
	}
	opusCtrl := opus.Reasoning.Controls[provider.ChatProtocol]
	if opusCtrl.Status != "declared" ||
		opusCtrl.Evidence.Kind != "upstream_declared" ||
		opusCtrl.Evidence.Reference != provider.KiroOutputConfigEffortRef ||
		opusCtrl.Disable != "unknown" ||
		!slices.Equal(opusCtrl.EffortLevels, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected opus reasoning control: %+v", opusCtrl)
	}

	gpt := byID["gpt-5.6-sol"]
	if gpt.Reasoning == nil {
		t.Fatal("expected upstream_declared reasoning for gpt-5.6-sol")
	}
	gptCtrl := gpt.Reasoning.Controls[provider.ChatProtocol]
	if gptCtrl.Status != "declared" ||
		gptCtrl.Evidence.Kind != "upstream_declared" ||
		gptCtrl.Evidence.Reference != provider.KiroReasoningEffortRef ||
		gptCtrl.Disable != "unknown" ||
		gptCtrl.DisableEffort != "" ||
		!slices.Equal(gptCtrl.EffortLevels, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected gpt reasoning control: %+v", gptCtrl)
	}

	if byID["claude-haiku-4.5"].Reasoning != nil {
		t.Fatalf("expected nil reasoning without schema, got %+v", byID["claude-haiku-4.5"].Reasoning)
	}
	if byID["ambiguous-model"].Reasoning != nil {
		t.Fatalf("expected nil reasoning on conflicting schema, got %+v", byID["ambiguous-model"].Reasoning)
	}
}

func TestReasoningEffortForwardingAndStrictRejection(t *testing.T) {
	t.Run("output_config_effort_forwarded", func(t *testing.T) {
		native, err := chatBody(fixtureOAuth(), provider.Request{
			Model:            "claude-opus-5",
			Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`),
			ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"},
			ReasoningField:   provider.ReasoningFieldOutputConfig,
		})
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(rawJSON(native), &wire); err != nil {
			t.Fatal(err)
		}
		amrf, ok := wire["additionalModelRequestFields"].(map[string]any)
		if !ok {
			t.Fatalf("missing additionalModelRequestFields: %+v", wire)
		}
		oc, ok := amrf["output_config"].(map[string]any)
		if !ok || oc["effort"] != "high" || amrf["reasoning"] != nil {
			t.Fatalf("unexpected additionalModelRequestFields: %+v", amrf)
		}
	})

	t.Run("reasoning_effort_field_forwarded", func(t *testing.T) {
		native, err := chatBody(fixtureOAuth(), provider.Request{
			Model:            "gpt-5.6-sol",
			Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"xhigh"}`),
			ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"},
			ReasoningField:   provider.ReasoningFieldReasoning,
		})
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(rawJSON(native), &wire); err != nil {
			t.Fatal(err)
		}
		amrf, ok := wire["additionalModelRequestFields"].(map[string]any)
		if !ok {
			t.Fatalf("missing additionalModelRequestFields: %+v", wire)
		}
		rc, ok := amrf["reasoning"].(map[string]any)
		if !ok || rc["effort"] != "xhigh" || amrf["output_config"] != nil {
			t.Fatalf("unexpected additionalModelRequestFields: %+v", amrf)
		}
	})

	t.Run("admin_declared_without_schema_defaults_to_output_config_without_name_guessing", func(t *testing.T) {
		native, err := chatBody(fixtureOAuth(), provider.Request{
			Model:            "gpt-5.6-sol",
			Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"medium"}`),
			ReasoningEfforts: []string{"low", "medium", "high"},
			ReasoningField:   "",
		})
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(rawJSON(native), &wire); err != nil {
			t.Fatal(err)
		}
		amrf, ok := wire["additionalModelRequestFields"].(map[string]any)
		if !ok {
			t.Fatalf("missing additionalModelRequestFields: %+v", wire)
		}
		oc, ok := amrf["output_config"].(map[string]any)
		if !ok || oc["effort"] != "medium" || amrf["reasoning"] != nil {
			t.Fatalf("expected output_config fallback without model-name guessing, got %+v", amrf)
		}
	})

	t.Run("absent_or_null_effort_omits_additionalModelRequestFields", func(t *testing.T) {
		for _, body := range []string{
			`{"messages":[{"role":"user","content":"hi"}]}`,
			`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":null}`,
		} {
			native, err := chatBody(fixtureOAuth(), provider.Request{
				Model:            "claude-opus-5",
				Body:             []byte(body),
				ReasoningEfforts: []string{"low", "medium", "high"},
				ReasoningField:   provider.ReasoningFieldOutputConfig,
			})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawJSON(native)), "additionalModelRequestFields") {
				t.Fatalf("unexpected additionalModelRequestFields for %s: %s", body, rawJSON(native))
			}
		}
	})

	t.Run("undeclared_or_out_of_list_rejects_400_without_upstream_call", func(t *testing.T) {
		calls := 0
		c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(http.StatusOK)
		})
		raw, _, err := c.Normalize([]byte(`{"api_key":"ksk_fixture"}`))
		if err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name string
			req  provider.Request
		}{
			{
				name: "undeclared_model",
				req:  provider.Request{Model: "claude-haiku-4.5", Body: []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`)},
			},
			{
				name: "level_not_in_declared_list",
				req: provider.Request{
					Model:            "claude-opus-4.6",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"xhigh"}`),
					ReasoningEfforts: []string{"low", "medium", "high", "max"},
					ReasoningField:   provider.ReasoningFieldOutputConfig,
				},
			},
			{
				name: "empty_effort_string",
				req: provider.Request{
					Model:            "claude-opus-5",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":""}`),
					ReasoningEfforts: []string{"low", "high"},
				},
			},
			{
				name: "non_string_effort",
				req: provider.Request{
					Model:            "claude-opus-5",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":1}`),
					ReasoningEfforts: []string{"low", "high"},
				},
			},
			{
				name: "unknown_wire_field_exact_match_required",
				req: provider.Request{
					Model:            "claude-opus-5",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`),
					ReasoningEfforts: []string{"low", "high"},
					ReasoningField:   "reasoning_extra",
				},
			},
			{
				name: "thinking_disabled_still_rejected",
				req: provider.Request{
					Model:            "claude-opus-5",
					Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"}}`),
					ReasoningEfforts: []string{"low", "high"},
					ReasoningField:   provider.ReasoningFieldOutputConfig,
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := c.Stream(t.Context(), raw, tc.req, func([]byte) error { return nil })
				var pe *provider.Error
				if !errors.As(err, &pe) || pe.Status != 400 || pe.AccountFault {
					t.Fatalf("expected 400 non-fault error, got %v", err)
				}
			})
		}
		if calls != 0 {
			t.Fatalf("expected 0 upstream calls on 400 rejection, got %d", calls)
		}
	})
}

func exceptionFrame(exceptionType, payload string) []byte {
	var h bytes.Buffer
	for k, v := range map[string]string{":message-type": "exception", ":exception-type": exceptionType} {
		h.WriteByte(byte(len(k)))
		h.WriteString(k)
		h.WriteByte(7)
		_ = binary.Write(&h, binary.BigEndian, uint16(len(v)))
		h.WriteString(v)
	}
	b := make([]byte, 12)
	binary.BigEndian.PutUint32(b, uint32(16+h.Len()+len(payload)))
	binary.BigEndian.PutUint32(b[4:], uint32(h.Len()))
	binary.BigEndian.PutUint32(b[8:], crc32.ChecksumIEEE(b[:8]))
	b = append(b, h.Bytes()...)
	b = append(b, []byte(payload)...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
}

func TestUpstreamEffortRejectionClassifiedAsRequestError(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   []byte
	}{
		{
			name:   "http_400_effort_unavailable",
			status: http.StatusBadRequest,
			body:   []byte(`{"message":"Effort configuration is currently not available on claude-sonnet-4.5"}`),
		},
		{
			name:   "http_200_json_effort_unavailable_without_type",
			status: http.StatusOK,
			body:   []byte(`{"message":"Effort configuration is currently not available on claude-sonnet-4.5"}`),
		},
		{
			name:   "eventstream_exception_effort_unavailable",
			status: http.StatusOK,
			body:   exceptionFrame("ValidationException", `{"message":"Effort configuration is currently not available on claude-sonnet-4.5"}`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write(tc.body)
			})
			raw, _, err := c.Normalize([]byte(`{"api_key":"ksk_fixture"}`))
			if err != nil {
				t.Fatal(err)
			}
			err = c.Stream(t.Context(), raw, provider.Request{
				Model:            "claude-sonnet-4.5",
				Body:             []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`),
				ReasoningEfforts: []string{"high"},
				ReasoningField:   provider.ReasoningFieldOutputConfig,
			}, func([]byte) error { return nil })
			var pe *provider.Error
			if !errors.As(err, &pe) {
				t.Fatalf("expected *provider.Error, got %T: %v", err, err)
			}
			if pe.Status != 400 || pe.AccountFault || pe.ContentBlocked || pe.Code != "unsupported_reasoning_control" {
				t.Fatalf("unexpected error classification: %+v", pe)
			}
			if strings.Contains(pe.Message, "claude-sonnet-4.5") {
				t.Fatalf("raw upstream message leaked: %q", pe.Message)
			}
		})
	}
}
