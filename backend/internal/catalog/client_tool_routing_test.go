package catalog

import (
	"testing"

	"codearts2api/internal/access"
	"codearts2api/internal/provider"
)

const streamFunction = `{"stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}]}`

func TestNewModelClientToolRouting(t *testing.T) {
	for _, platform := range []string{"kiro", "trae", "codearts", "workbuddy", "mobileclaw", "teleagent", "qoder", "deepseek", "zhipu", "kimi", "minimax", "claude", "chatgpt", "bedrock", "grok", "opencode", "commandcode", "cline", "officeace", "raccoon", "awsquick", "typesafe", "vertex", "antigravity", "gemini"} {
		t.Run(platform, func(t *testing.T) {
			id := provider.ModelID(platform, "test", "new-fixture")
			m := provider.Model{ID: id, Name: "new-fixture", Provider: platform, Source: "upstream"}
			plan := ModelPlan{Public: "fixture", Selection: access.UnifiedSelection{ID: "fixture"}, IDs: []string{id}, Models: map[string]provider.Model{id: m}}
			err := plan.FilterCapabilities([]byte(streamFunction))
			want := true
			switch platform {
			case "typesafe", "awsquick", "gemini", "vertex", "antigravity":
				want = false
			}
			if (err == nil) != want || (len(plan.IDs) == 1) != want {
				t.Fatalf("routed=%v want=%v: %v", len(plan.IDs) == 1, want, err)
			}
			if want && plan.PublicModel().ToolCalling != "" {
				t.Fatal("transport changed model capability evidence")
			}
		})
	}
}

func TestStreamingToolRequestNeedsOneEligibleSource(t *testing.T) {
	models := map[string]provider.Model{
		"workbuddy/cn/a":        {ID: "workbuddy/cn/a", Provider: provider.WorkBuddy, ImageInput: "supported", ToolCalling: "unsupported", MaxOutput: 2048},
		"workbuddy/cn/b":        {ID: "workbuddy/cn/b", Provider: provider.WorkBuddy, MaxOutput: 128},
		"awsquick/global/smart": {ID: "awsquick/global/smart", Provider: provider.AWSQuick, ToolCalling: "unsupported"},
	}
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"functions", streamFunction, 1},
		{"functions and image", `{"stream":true,"messages":[{"role":"tool","content":[{"type":"image_url"}]}]}`, 0},
		{"functions and output", `{"stream":true,"messages":[{"role":"tool","content":"ok"}],"max_tokens":256}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ModelPlan{Public: "example", Selection: access.UnifiedSelection{ID: "fixture"}, IDs: []string{"workbuddy/cn/a", "workbuddy/cn/b", "awsquick/global/smart"}, Models: models}
			err := p.FilterCapabilities([]byte(tc.body))
			if len(p.IDs) != tc.want || (err == nil) != (tc.want > 0) || tc.want > 0 && p.IDs[0] != "workbuddy/cn/b" {
				t.Fatal(p.IDs, err)
			}
		})
	}
}

func TestNewModelImagePassthrough(t *testing.T) {
	for _, tc := range []struct {
		platform, image string
		allowed         bool
	}{
		{provider.Kiro, "", true}, {provider.ChatGPT, "unknown", true}, {provider.WorkBuddy, "unsupported", false}, {provider.Trae, "", false},
	} {
		m := provider.Model{ID: provider.ModelID(tc.platform, "test", "future-vision"), Provider: tc.platform, Name: "newly discovered", ImageInput: tc.image}
		p := ModelPlan{Public: "future-vision", Selection: access.UnifiedSelection{ID: "grant"}, Models: map[string]provider.Model{m.ID: m}, IDs: []string{m.ID}}
		public := p.PublicModel()
		if public.ImagePassthrough != tc.allowed || (len(public.InputModalities()) == 2) != tc.allowed || public.ImageInput == "supported" {
			t.Fatal(tc, public)
		}
		err := p.FilterCapabilities([]byte(`{"stream":true,"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,fixture"}}]}],"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}]}`))
		if (err == nil) != tc.allowed {
			t.Fatal(tc, err)
		}
	}
}
