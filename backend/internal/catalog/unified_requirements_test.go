package catalog

import (
	"errors"
	"strings"
	"testing"

	"codearts2api/internal/config"
	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
)

func TestUnifiedRequirementsExplainOnlyAuthorizedCandidates(t *testing.T) {
	for _, tc := range []struct {
		name        string
		req         protocol.Requirements
		image, tool []string
		want        string
	}{
		{"tools", protocol.Requirements{Tools: true}, []string{""}, []string{"unsupported"}, "均不支持客户端工具"},
		{"unknown", protocol.Requirements{Image: true}, []string{""}, []string{""}, "没有来源声明支持图片"},
		{"output", protocol.Requirements{MaxOutput: 128}, []string{""}, []string{""}, "128 token 超过"},
		{"combination", protocol.Requirements{Image: true, Tools: true}, []string{"supported", "unsupported"}, []string{"unsupported", "supported"}, "同时满足图片、客户端工具"},
		{"eligible", protocol.Requirements{Image: true, Tools: true}, []string{"supported", "unsupported"}, []string{"supported", "supported"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ModelPlan{Public: "fixture", Models: map[string]provider.Model{}}
			p.Selection.ID = "fixture"
			for i, v := range tc.image {
				id := []string{"workbuddy/cn/fixture", "trae/cn/fixture"}[i]
				p.IDs = append(p.IDs, id)
				p.Models[id] = provider.Model{ID: id, ImageInput: v, ToolCalling: tc.tool[i], MaxOutput: 64}
			}
			p.Models["hidden"] = provider.Model{ID: "hidden", ImageInput: "supported", ToolCalling: "supported", MaxOutput: 2048}
			err := p.FilterRequirements(tc.req)
			if tc.want == "" {
				if err != nil || len(p.IDs) != 1 {
					t.Fatal(err, p.IDs)
				}
				return
			}
			var problem *config.ModelError
			if !errors.As(err, &problem) || problem.Status != 400 || problem.Reason != "model_capability_unavailable" || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "hidden") {
				t.Fatal(err)
			}
		})
	}
}
