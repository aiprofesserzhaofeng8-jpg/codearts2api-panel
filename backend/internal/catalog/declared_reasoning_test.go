package catalog

import (
	"codearts2api/internal/catalog/modelmeta"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"strings"
	"testing"
)

func TestDeclaredReasoningEvidence(t *testing.T) {
	reg, e := modelmeta.Parse([]byte(`{"opencode":{"models":{"test":{"reasoning":true}}}}`))
	if e != nil {
		t.Fatal(e)
	}
	ref, _ := lookupReference(reg, "test")
	m := provider.Model{ID: "trae/cn/test", Provider: "trae", ClientReference: &provider.ClientReference{Declared: declarationFromReference(ref, "2026-12-06")}}
	c := SourceReasoning(m, config.ModelPolicy{}).Controls[provider.ChatProtocol]
	if len(c.EffortLevels) != 0 || !strings.Contains(c.Note, "未声明档位") {
		t.Fatal(c)
	}
	r, _, _ := runtimeFixture(t)
	m = r.withClientReferences("trae", "cn", []provider.Model{{ID: "minimax-m4", Name: "MiniMax-M4"}})[0]
	m.ID = "trae/cn/minimax-m4"
	c = SourceReasoning(m, config.ModelPolicy{}).Controls[provider.ChatProtocol]
	if c.Evidence.Kind != "public_registry" || len(c.EffortLevels) == 0 || c.Status != "declared" {
		t.Fatal(c)
	}
	verified := "teleagent/cn/chat-flash"
	p := ModelPlan{IDs: []string{m.ID, verified}, Models: map[string]provider.Model{m.ID: m}, policies: map[string]config.ModelPolicy{verified: {DeclaredEffortLevels: "xhigh"}}}
	c = p.reasoningCapability().Controls[provider.ChatProtocol]
	if c.Status != "supported" || strings.Contains(strings.Join(c.EffortLevels, ","), "xhigh") {
		t.Fatal(c)
	}
}
