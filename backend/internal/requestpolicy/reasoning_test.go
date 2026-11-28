package requestpolicy

import (
	"codearts2api/internal/provider"
	"strings"
	"testing"
)

func TestReasoningIntentPreservesPresenceAndNativeCombinations(t *testing.T) {
	for _, tc := range []struct {
		body             string
		p                provider.Protocol
		present          bool
		effort, thinking string
		fail             bool
	}{
		{`{}`, provider.ChatProtocol, false, "", "", false},
		{`{"enable_thinking":false}`, provider.ChatProtocol, true, "", "disabled", false},
		{`{"enable_thinking":null}`, provider.ChatProtocol, false, "", "", true},
		{`{"enable_thinking":false,"reasoning_effort":"high"}`, provider.ChatProtocol, true, "", "", true},
		{`{"reasoning_effort":"none"}`, provider.ChatProtocol, true, "none", "", false},
		{`{"reasoning_effort":null}`, provider.ChatProtocol, true, "", "", true},
		{`{"reasoning_effort":{}}`, provider.ChatProtocol, true, "", "", true},
		{`{"thinking":{"type":"disabled"},"reasoning_effort":"high"}`, provider.ChatProtocol, true, "", "", true},
		{`{"thinking":{"type":"adaptive"},"output_config":{"effort":"high"}}`, provider.MessagesProtocol, true, "high", "adaptive", false},
		{`{"thinking":{"type":"enabled","budget_tokens":2048}}`, provider.MessagesProtocol, true, "", "enabled", false},
		{`{"thinking":{"type":"disabled","budget_tokens":2048}}`, provider.MessagesProtocol, true, "", "", true},
		{`{"reasoning":{"effort":"high","summary":"auto"}}`, provider.ResponsesProtocol, true, "high", "", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			i, e := ParseReasoning([]byte(tc.body), tc.p)
			if (e != nil) != tc.fail {
				t.Fatal(i, e)
			}
			if !tc.fail && (i.Present != tc.present || i.Effort != tc.effort || i.Thinking != tc.thinking) {
				t.Fatal(i)
			}
		})
	}
	b, e := WithDefaultReasoning([]byte(`{"input":9007199254740993,"reasoning":{"summary":"auto"}}`), provider.ResponsesProtocol, "high")
	if e != nil || !strings.Contains(string(b), "9007199254740993") || !strings.Contains(string(b), `"summary":"auto"`) {
		t.Fatal(string(b), e)
	}
}
