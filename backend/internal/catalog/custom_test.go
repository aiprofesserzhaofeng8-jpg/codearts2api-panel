package catalog

import (
	"testing"

	"codearts2api/internal/access"
	"codearts2api/internal/provider"
)

func TestChannelNamesDoNotImplyNativeCapabilities(t *testing.T) {
	for _, name := range []string{"glm-5.3", "glm-5.3-flash"} {
		id := provider.ModelID(provider.Custom, "c_a", name)
		raw := provider.Model{ID: id, Provider: provider.Custom, Scope: "c_a", Name: name, UpstreamID: name}
		if NativeModelContract(provider.Model{ID: id}) != nil {
			t.Fatal("missing channel inherited native limits")
		}
		if _, ok, evidence := sourceClientPolicy(raw, nil); ok || evidence.Basis != "unknown" || evidence.OfficialReference != "" {
			t.Fatal(evidence)
		}
		for _, public := range []string{name, "research-chat"} {
			plan := ModelPlan{Public: public, Selection: access.UnifiedSelection{ID: "fixture"}, IDs: []string{id}, Models: map[string]provider.Model{id: raw}}
			m := plan.PublicModel()
			if m.NativeModel != nil || m.ImageInput != "" || m.ImagePassthrough || m.ToolCalling != "" || m.Context != 0 || m.MaxOutput != 0 {
				t.Fatal("inherited unrelated model metadata", m)
			}
		}
	}
}
