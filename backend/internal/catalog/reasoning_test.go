package catalog

import (
	"codearts2api/internal/provider"
	"reflect"
	"testing"
)

func TestReasoningUnionDoesNotDependOnSourceOrder(t *testing.T) {
	for _, ids := range [][]string{
		{"teleagent/cn/chat-flash", "workbuddy/cn/deepseek-v4.1-flash"},
		{"workbuddy/cn/deepseek-v4.1-flash", "teleagent/cn/chat-flash"},
	} {
		p := &ModelPlan{IDs: ids}
		c := p.reasoningCapability()
		chat := c.Controls[provider.ChatProtocol]
		if !reflect.DeepEqual(chat.EffortLevels, []string{"low", "medium", "high", "xhigh", "max"}) || chat.DisableEffort != "none" {
			t.Fatal(chat)
		}
		if !c.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ResponsesProtocol, Effort: "medium"}) {
			t.Fatal("lost response capability")
		}
	}
	limited := (&ModelPlan{IDs: []string{"teleagent/cn/chat-flash", "trae/cn/glm-5.3"}}).reasoningCapability()
	if limited.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: "medium"}) {
		t.Fatal("unauthorized source expanded capability")
	}
	native := provider.VerifiedReasoning("deepseek-v4.1-flash")
	if native.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: "none"}) {
		t.Fatal("none is not native disable")
	}
	if native.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Thinking: "disabled", NativeSwitch: true}) {
		t.Fatal("unknown boolean switch accepted")
	}
}

func TestReasoningTeleAgentNativeDisable(t *testing.T) {
	for _, id := range []string{"chat-pro", "chat-nano", "chat-flagship"} {
		c := provider.VerifiedReasoning("teleagent/cn/" + id)
		intent := provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Thinking: "disabled"}
		if c.Supports(intent) != (id == "chat-pro") {
			t.Errorf("%s: incorrect native disable capability", id)
		}
		if c.Supports(provider.ReasoningIntent{Present: true, Protocol: provider.ChatProtocol, Effort: "none"}) {
			t.Errorf("%s: incorrectly advertises Pi off", id)
		}
	}
}
