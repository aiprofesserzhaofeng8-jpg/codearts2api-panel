package config

import "codearts2api/internal/provider"

type ModelPolicyStore interface {
	ModelPolicy(string) (ModelPolicy, bool)
	ModelPolicies() map[string]ModelPolicy
}

type ModelPolicyDirectory interface {
	List(map[string]string) []provider.Model
}

// ModelPolicies borrows current configured policies and the single directory.
// Recommendations never infer native capabilities from a model's name.
type ModelPolicies struct {
	store     ModelPolicyStore
	directory ModelPolicyDirectory
	recommend func(provider.Model) (ModelPolicy, bool)
}

func NewModelPolicies(store ModelPolicyStore, directory ModelPolicyDirectory, recommend ...func(provider.Model) (ModelPolicy, bool)) *ModelPolicies {
	fn := RecommendModelPolicy
	if len(recommend) > 0 && recommend[0] != nil {
		fn = recommend[0]
	}
	return &ModelPolicies{store: store, directory: directory, recommend: fn}
}

func (s *ModelPolicies) For(m provider.Model) (ModelPolicy, bool) {
	if p, ok := s.store.ModelPolicy(m.ID); ok {
		return p.EffectiveClientBudget(), true
	}
	return s.recommend(m)
}

// Older reasoning setup saved a complete generated recommendation with its effort policy.
// Recognize the original full tuple and provenance: a custom budget is authoritative.
func (p ModelPolicy) LegacyCollapsedRecommendation() bool {
	if p.ReasoningPolicy.Mode != "validated" || p.ContextWindow < 8192 ||
		p.MaxOutputTokens != p.ContextWindow-5120 || p.ReserveTokens != p.ContextWindow-1024 ||
		p.TriggerTokens != 1024 || p.KeepRecentTokens != 512 || p.SummaryMaxTokens != min(8192, p.MaxOutputTokens) ||
		p.SummaryEnabled || p.SummaryRetry || p.DisableSummaryThinking || p.SummaryFallbackModel != "" {
		return false
	}
	switch p.Source {
	case "按 models.dev 的模型规格推荐", "基于上游目录的保守客户端建议",
		"统一模型各授权来源的保守公共建议；实际能力以所选上游为准",
		"分组内各来源的保守公共建议；实际能力以所选上游为准":
		return true
	}
	return false
}

func (p ModelPolicy) EffectiveClientBudget() ModelPolicy {
	if !p.LegacyCollapsedRecommendation() {
		return p
	}
	updated, ok := RecommendModelPolicy(provider.Model{Provider: "client_template", Context: p.ContextWindow, MaxOutput: p.MaxOutputTokens})
	if !ok {
		return p
	}
	updated.Source, updated.ReasoningPolicy = p.Source, p.ReasoningPolicy
	return updated
}

// RecommendModelPolicy derives conservative limits only from directory data.
// Callers with a configuration snapshot can avoid rereading mutable policies.
func RecommendModelPolicy(m provider.Model) (ModelPolicy, bool) {
	if m.Provider == "" || m.Provider == provider.CodeArts || m.Context < 8192 || m.MaxOutput < 256 {
		return ModelPolicy{}, false
	}
	window := min(m.Context, 2097152)
	ceiling := window - window/3
	output := min(m.MaxOutput, 65536, ceiling-4096)
	reserve := max(min(16384, ceiling), output+4096)
	trigger := window - reserve
	keep := min(12000, trigger/2)
	p := ModelPolicy{DirectoryOutputLimit: m.MaxOutput, ContextWindow: window, MaxOutputTokens: output, ReserveTokens: reserve, KeepRecentTokens: keep, TriggerTokens: trigger, SummaryMaxTokens: min(output, 8192), Source: "基于上游目录的保守建议；此上游未启用服务端摘要适配"}
	return p, p.Validate() == nil
}

func (s *ModelPolicies) All() map[string]ModelPolicy {
	out := s.store.ModelPolicies()
	for _, m := range s.directory.List(nil) {
		if p, ok := s.For(m); ok {
			out[m.ID] = p
		}
	}
	return out
}

// CommonModelPolicy reads each source exactly once in order and stops at the
// first unavailable policy. Mapping/permission resolution belongs to its caller.
func CommonModelPolicy(ids []string, lookup func(string) (ModelPolicy, bool)) (ModelPolicy, bool) {
	if len(ids) == 0 {
		return ModelPolicy{}, false
	}
	var combined ModelPolicy
	for i, id := range ids {
		p, ok := lookup(id)
		if !ok {
			return ModelPolicy{}, false
		}
		if i == 0 {
			combined = p
		} else {
			combined.DirectoryOutputLimit = min(combined.DirectoryOutputLimit, p.DirectoryOutputLimit)
			combined.ContextWindow = min(combined.ContextWindow, p.ContextWindow)
			combined.MaxOutputTokens = min(combined.MaxOutputTokens, p.MaxOutputTokens)
			combined.TriggerTokens = min(combined.TriggerTokens, p.TriggerTokens)
			combined.KeepRecentTokens = min(combined.KeepRecentTokens, p.KeepRecentTokens)
			combined.ReserveTokens = max(combined.ReserveTokens, p.ReserveTokens)
		}
	}
	combined.ReasoningPolicy = ReasoningPolicy{} // Never inherit a source default into a public name.
	combined.ReserveTokens = min(combined.ReserveTokens, combined.ContextWindow-combined.TriggerTokens)
	combined.SummaryEnabled, combined.SummaryRetry = false, false
	combined.SummaryFallbackModel = ""
	combined.SummaryMaxTokens = min(combined.MaxOutputTokens, 8192)
	combined.Source = "分组内各来源的保守公共建议；实际能力以所选上游为准"
	return combined, combined.Validate() == nil
}
