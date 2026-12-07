package kiro

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"codearts2api/internal/provider"
)

func TestKiroEventVariants(t *testing.T) {
	f := eventFrame
	content := f("assistantResponseEvent", `{"content":"first-marker"}`)
	invalid := f("invalidStateEvent", `{"reason":"secret-reason","message":"secret-message"}`)
	for _, tc := range []struct {
		name    string
		frames  [][]byte
		want    []string
		bad     string
		invalid bool
	}{
		{"reasoning", [][]byte{f("reasoningContentEvent", `{"reasoningText":"thought","signature":"secret"}`)}, []string{`"reasoning_content":"thought"`, `"finish_reason":"stop"`}, "secret", false},
		{"alias", [][]byte{f("reasoningContentEvent", `{"text":"thought","reasoningText":"second"}`)}, []string{`"reasoning_content":"thought"`}, "second", false},
		{"code", [][]byte{f("codeEvent", `{"content":"code-only"}`)}, []string{"code-only", `"finish_reason":"stop"`}, "", false},
		{"mixed", [][]byte{content, f("codeEvent", `{"content":"second-marker"}`), f("metadataEvent", `{"stopReason":"MAX_TOKENS"}`)}, []string{"first-marker", "second-marker", `"finish_reason":"length"`}, `"finish_reason":"stop"`, false},
		{"refusal", [][]byte{f("metadataEvent", `{"stopReason":"refusal"}`)}, []string{`"finish_reason":"content_filter"`}, "", false},
		{"nested_refusal", [][]byte{f("metadataEvent", `{"stopDetails":{"refusal":{"category":"secret"}}}`)}, []string{`"finish_reason":"content_filter"`}, "secret", false},
		{"followup", [][]byte{f("assistantResponseEvent", `{"followupPrompt":"next","content":"suggestion"}`), content}, []string{"first-marker"}, "suggestion", false},
		{"invalid_first", [][]byte{invalid}, nil, "secret", true},
		{"invalid_after_content", [][]byte{content, invalid}, []string{"first-marker"}, `"finish_reason":"stop"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			err := (&streamReport{}).convertResponse(t.Context(), bytes.NewReader(bytes.Join(tc.frames, nil)), "model", func(b []byte) error { out.Write(b); return nil })
			if tc.invalid {
				var pe *provider.Error
				if !errors.As(err, &pe) || pe.Code != "kiro_invalid_state" || strings.Contains(err.Error(), "secret") {
					t.Fatalf("error %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			result := out.String()
			for _, want := range tc.want {
				if strings.Count(result, want) != 1 {
					t.Fatalf("wanted %q once: %s", want, result)
				}
			}
			if tc.name == "mixed" && strings.Index(result, "first-marker") > strings.Index(result, "second-marker") {
				t.Fatal("events reordered")
			}
			if tc.bad != "" && strings.Contains(result, tc.bad) {
				t.Fatal(result)
			}
		})
	}
}

func TestKiroToolFragmentOwnership(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fragments []string
		want      string
		fail      bool
	}{
		{"single", []string{`{"tool_use_id":"A","name":"read"}`, `{"input":"{}"}`, `{"stop":true}`}, `"arguments":"{}"`, false},
		{"parallel", []string{`{"toolUseId":"A","name":"read"}`, `{"toolUseId":"B","name":"read"}`, `{"tool_use_id":"B","input":{"n":9007199254740993},"stop":true}`, `{"stop":true}`}, `9007199254740993`, false},
		{"ambiguous", []string{`{"toolUseId":"A","name":"read"}`, `{"toolUseId":"B","name":"read"}`, `{"stop":true}`}, "", true},
		{"empty_fragment", []string{`{"toolUseId":"A","name":"read","input":"","stop":true}`}, "", true},
		{"conflicting_id", []string{`{"toolUseId":"A","tool_use_id":"B","name":"read","stop":true}`}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in bytes.Buffer
			for _, p := range tc.fragments {
				in.Write(eventFrame("toolUseEvent", p))
			}
			var out strings.Builder
			err := (&streamReport{}).convertResponse(t.Context(), &in, "test", func(v []byte) error { out.Write(v); return nil })
			if (err != nil) != tc.fail || (!tc.fail && !strings.Contains(out.String(), tc.want)) || strings.Contains(out.String(), `"finish_reason":"tool_calls"`) == tc.fail {
				t.Fatal(err, out.String())
			}
		})
	}
}

func TestKiroContextSignal(t *testing.T) {
	for _, tc := range []struct {
		name, kind, payload, code string
		status                    int
	}{
		{"full_percent_is_statistics", "contextUsageEvent", `{"contextUsagePercentage":100}`, "", 200},
		{"missing_percent", "contextUsageEvent", `{}`, "", 200},
		{"explicit_limit", "invalidStateEvent", `{"reason":"CONTENT_LENGTH_EXCEEDS_THRESHOLD"}`, "context_length_exceeded", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := &streamReport{}
			var out strings.Builder
			err := report.convertStream(t.Context(), bytes.NewReader(eventFrame(tc.kind, tc.payload)), "model", func(b []byte) error {
				out.Write(b)
				return nil
			})
			var pe *provider.Error
			if tc.status == 200 {
				if err != nil || !strings.Contains(out.String(), `"finish_reason":"stop"`) {
					t.Fatal(err, out.String())
				}
			} else if out.Len() != 0 || !errors.As(err, &pe) || pe.Code != tc.code || pe.Status != tc.status {
				t.Fatal(err)
			}
			if tc.name == "full_percent_is_statistics" && (report.contextPercent == nil || *report.contextPercent != 100) {
				t.Fatal("lost percentage")
			}
		})
	}
}

func TestKiroContextPercentBecomesEstimatedClientUsage(t *testing.T) {
	stream := append(eventFrame("assistantResponseEvent", `{"content":"ok"}`), eventFrame("contextUsageEvent", `{"contextUsagePercentage":12.5}`)...)
	for _, tc := range []struct {
		name   string
		window int
		want   string
	}{
		{"known_window", 200000, `"usage":{"completion_tokens":0,"estimated":true,"prompt_tokens":25000,"total_tokens":25000}`},
		{"unknown_window", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			report := &streamReport{contextWindow: tc.window}
			if err := report.convertStream(t.Context(), bytes.NewReader(stream), "model", func(b []byte) error { out.Write(b); return nil }); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if tc.want == "" && strings.Contains(got, `"usage"`) || tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatal(got)
			}
		})
	}
	// An exact upstream receipt always wins over the percentage estimate.
	exact := append(stream, eventFrame("tokenUsageEvent", `{"inputTokens":7,"outputTokens":2}`)...)
	var out strings.Builder
	if err := (&streamReport{contextWindow: 200000}).convertStream(t.Context(), bytes.NewReader(exact), "model", func(b []byte) error { out.Write(b); return nil }); err != nil || strings.Contains(out.String(), "estimated") || !strings.Contains(out.String(), `"prompt_tokens":7`) {
		t.Fatal(err, out.String())
	}
}
