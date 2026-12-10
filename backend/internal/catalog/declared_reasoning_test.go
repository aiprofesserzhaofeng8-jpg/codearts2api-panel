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
	const five = "low,medium,high,xhigh,max"
	for _, vendor := range []string{"minimax", "minimax-cn"} {
		ref, ok := modelmeta.Bundled.Lookup("MiniMax-M4", []string{vendor})
		if !ok || ref.Reasoning == nil || !*ref.Reasoning || strings.Join(ref.SupportedReasoningLevels, ",") != five {
			t.Fatalf("%s MiniMax-M4 metadata: %+v", vendor, ref)
		}
	}
	r, _, _ := runtimeFixture(t)
	m = r.withClientReferences("trae", "cn", []provider.Model{{ID: "minimax-m4", Name: "MiniMax-M4"}})[0]
	m.ID = "trae/cn/minimax-m4"
	c = SourceReasoning(m, config.ModelPolicy{}).Controls[provider.ChatProtocol]
	if c.Evidence.Kind != "public_registry" || strings.Join(c.EffortLevels, ",") != five || c.Status != "declared" || c.Disable != "unsupported" || c.DisableEffort != "" {
		t.Fatal(c)
	}
	verified := "teleagent/cn/chat-flash"
	p := ModelPlan{IDs: []string{m.ID, verified}, Models: map[string]provider.Model{m.ID: m}, policies: map[string]config.ModelPolicy{verified: {DeclaredEffortLevels: "xhigh"}}}
	c = p.reasoningCapability().Controls[provider.ChatProtocol]
	if c.Status != "supported" || strings.Contains(strings.Join(c.EffortLevels, ","), "xhigh") {
		t.Fatal(c)
	}
	kiroUpstream := provider.Model{
		ID:       "kiro/us-east-1/claude-opus-5",
		Provider: provider.Kiro,
		Scope:    "us-east-1",
		Reasoning: &provider.ReasoningCapability{
			Output: "unknown",
			Controls: map[provider.Protocol]provider.ReasoningControl{
				provider.ChatProtocol: {
					Status:       "declared",
					EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
					Evidence:     provider.ReasoningEvidence{Kind: "upstream_declared", Reference: provider.KiroOutputConfigEffortRef, CheckedAt: "2026-12-07"},
				},
			},
		},
	}
	kc := SourceReasoning(kiroUpstream, config.ModelPolicy{})
	if kc == nil || provider.VerifiedReasoning(kiroUpstream.ID) != nil {
		t.Fatalf("expected declared-only Kiro capability, got %+v", kc)
	}
	kctrl := kc.Controls[provider.ChatProtocol]
	if kctrl.Status != "declared" || kctrl.Evidence.Kind != "upstream_declared" || strings.Join(kctrl.EffortLevels, ",") != five || kctrl.Disable != "unknown" {
		t.Fatalf("unexpected Kiro upstream declared control: %+v", kctrl)
	}
	kiroPlain := provider.Model{ID: "kiro/us-east-1/claude-haiku-4.5", Provider: provider.Kiro, Scope: "us-east-1"}
	if got := SourceReasoning(kiroPlain, config.ModelPolicy{}); got != nil {
		t.Fatalf("expected nil capability for undeclared Kiro model, got %+v", got)
	}
	kiroAdmin := SourceReasoning(kiroPlain, config.ModelPolicy{DeclaredEffortLevels: "low,high", DeclaredAt: "2026-12-07"})
	if kiroAdmin == nil || kiroAdmin.Controls[provider.ChatProtocol].Status != "declared" || strings.Join(kiroAdmin.Controls[provider.ChatProtocol].EffortLevels, ",") != "low,high" {
		t.Fatalf("unexpected Kiro admin declared control: %+v", kiroAdmin)
	}
	raccoonUpstream := provider.Model{
		ID:       "raccoon/cn/sn-qwen4-max",
		Provider: provider.Raccoon,
		Scope:    "cn",
		Reasoning: &provider.ReasoningCapability{
			Output: "unknown",
			Controls: map[provider.Protocol]provider.ReasoningControl{
				provider.ChatProtocol: {
					Status:       "declared",
					EffortLevels: []string{"level_1", "level_3", "level_5"},
					Evidence:     provider.ReasoningEvidence{Kind: "upstream_declared", Reference: provider.RaccoonThinkingLevelsRef, CheckedAt: "2026-12-09"},
				},
			},
		},
	}
	rc := SourceReasoning(raccoonUpstream, config.ModelPolicy{})
	if rc == nil || provider.VerifiedReasoning(raccoonUpstream.ID) != nil {
		t.Fatalf("expected declared-only Raccoon capability, got %+v", rc)
	}
	rctrl := rc.Controls[provider.ChatProtocol]
	if rctrl.Status != "declared" || rctrl.Evidence.Kind != "upstream_declared" || strings.Join(rctrl.EffortLevels, ",") != "level_1,level_3,level_5" || rctrl.Disable != "unknown" {
		t.Fatalf("unexpected Raccoon upstream declared control: %+v", rctrl)
	}
	raccoonPlain := provider.Model{ID: "raccoon/cn/raccoon-090dd3", Provider: provider.Raccoon, Scope: "cn"}
	if got := SourceReasoning(raccoonPlain, config.ModelPolicy{}); got != nil {
		t.Fatalf("expected nil capability for undeclared Raccoon model, got %+v", got)
	}
	raccoonAdmin := SourceReasoning(raccoonPlain, config.ModelPolicy{DeclaredEffortLevels: "low,high", DeclaredAt: "2026-12-09"})
	if raccoonAdmin == nil || raccoonAdmin.Controls[provider.ChatProtocol].Status != "declared" || raccoonAdmin.Controls[provider.ChatProtocol].Evidence.Kind != "admin_declared" || strings.Join(raccoonAdmin.Controls[provider.ChatProtocol].EffortLevels, ",") != "low,high" {
		t.Fatalf("unexpected Raccoon admin declared control: %+v", raccoonAdmin)
	}
}
