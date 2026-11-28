package provider

import (
	"encoding/csv"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestNormalReasoningSourcesMatchAcceptedInventory(t *testing.T) {
	f, err := os.Open("../../../docs/acceptance/REASONING-LEVELS-ALL-2026-11-27.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string]int{}
	for i, name := range records[0] {
		columns[strings.TrimPrefix(name, "\ufeff")] = i
	}
	count := 0
	for _, row := range records[1:] {
		if row[columns["范围"]] != "来源" || !strings.HasPrefix(row[columns["档位判定"]], "正常组") {
			continue
		}
		id := strings.TrimPrefix(row[columns["请求模型 ID"]], "codearts/")
		want := strings.Split(row[columns["完整通过档位"]], ", ")
		capability := VerifiedReasoning(id)
		if capability == nil || !reflect.DeepEqual(capability.Controls[ChatProtocol].EffortLevels, want) {
			t.Fatalf("missing accepted contract: %s", id)
		}
		for _, level := range []string{"low", "medium", "high", "xhigh", "max", "bogus"} {
			expected := false
			for _, item := range want {
				expected = expected || item == level
			}
			if capability.Supports(ReasoningIntent{Present: true, Protocol: ChatProtocol, Effort: level}) != expected {
				t.Fatalf("%s: %s gate mismatch", id, level)
			}
		}
		for _, level := range want {
			if !capability.Supports(ReasoningIntent{Present: true, Protocol: MessagesProtocol, Effort: level}) ||
				!capability.Supports(ReasoningIntent{Present: true, Protocol: MessagesProtocol, Effort: level, Thinking: "adaptive"}) {
				t.Fatalf("missing Messages bridge: %s %s", id, level)
			}
		}
		if capability.Supports(ReasoningIntent{Present: true, Protocol: MessagesProtocol, Thinking: "adaptive"}) ||
			capability.Supports(ReasoningIntent{Present: true, Protocol: MessagesProtocol, Thinking: "enabled", Budget: 4096}) {
			t.Fatalf("budget or unbounded adaptive expanded: %s", id)
		}
		count++
	}
	if count != 52 || len(normalReasoningSources) != count {
		t.Fatal("inventory mismatch", count, len(normalReasoningSources))
	}
	// Caller mutation must not change the next request's admission contract.
	c := VerifiedReasoning("kimi-k3")
	v := c.Controls[ChatProtocol]
	v.EffortLevels[0] = "bogus"
	if VerifiedReasoning("kimi-k3").Supports(ReasoningIntent{Present: true, Protocol: ChatProtocol, Effort: "bogus"}) {
		t.Fatal("contract mutated")
	}
	for _, id := range []string{"trae/cn/glm-5.4", "workbuddy/global/glm-5.3", "chatgpt/global/gpt-6.2-sol"} {
		if VerifiedReasoning(id) != nil {
			t.Fatal("unverified source expanded", id)
		}
	}
	for id := range normalReasoningSources {
		c := VerifiedReasoning(id)
		if !reflect.DeepEqual(c.Controls[ResponsesProtocol].EffortLevels, c.Controls[ChatProtocol].EffortLevels) {
			t.Fatalf("Responses levels differ from Pi: %s", id)
		}
		for _, intent := range []ReasoningIntent{
			{Present: true, Protocol: ResponsesProtocol, Effort: "bogus"},
			{Present: true, Protocol: ResponsesProtocol, Effort: "none"},
			{Present: true, Protocol: ResponsesProtocol, Thinking: "disabled"},
		} {
			if intent.Effort == "none" && c.Controls[ResponsesProtocol].DisableEffort == "none" {
				continue // Preserve an existing native Responses contract.
			}
			if c.Supports(intent) {
				t.Fatalf("unsupported control expanded: %s %+v", id, intent)
			}
		}
	}
}
