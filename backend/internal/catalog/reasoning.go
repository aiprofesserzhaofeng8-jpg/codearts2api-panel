package catalog

import (
	"codearts2api/internal/provider"
	"slices"
)

func (p *ModelPlan) reasoningCapability() *provider.ReasoningCapability {
	var result *provider.ReasoningCapability
	for _, id := range p.IDs {
		c := provider.VerifiedReasoning(id)
		if c == nil {
			continue
		}
		if result == nil {
			result = c
			continue
		}
		for protocol, incoming := range c.Controls {
			current, exists := result.Controls[protocol]
			if !exists {
				result.Controls[protocol] = incoming
				continue
			}
			for _, level := range incoming.EffortLevels {
				if !slices.Contains(current.EffortLevels, level) {
					current.EffortLevels = append(current.EffortLevels, level)
				}
			}
			if incoming.Disable == "supported" {
				current.Disable = incoming.Disable
			}
			if incoming.DisableEffort != "" {
				current.DisableEffort = incoming.DisableEffort
			}
			if incoming.Adaptive == "supported" {
				current.Adaptive = incoming.Adaptive
			}
			current.Evidence = provider.ReasoningEvidence{Kind: "authorized_source_union", Reference: "authorized_sources", Revision: "source-union-v1"}
			result.Controls[protocol] = current
		}
	}
	if result != nil {
		order := []string{"minimal", "low", "medium", "high", "xhigh", "max"}
		for protocol, control := range result.Controls {
			slices.SortFunc(control.EffortLevels, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
			result.Controls[protocol] = control
		}
	}
	return result
}
