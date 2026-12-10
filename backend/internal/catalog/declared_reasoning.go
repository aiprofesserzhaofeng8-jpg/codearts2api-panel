package catalog

import (
	"codearts2api/internal/catalog/modelmeta"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"slices"
	"strings"
)

// SourceReasoning projects evidence for one resolved source. Admission uses VerifiedReasoning.
func SourceReasoning(m provider.Model, p config.ModelPolicy) *provider.ReasoningCapability {
	if verified := provider.VerifiedReasoning(config.RawSource(m.ID)); verified != nil {
		return verified
	}
	var control provider.ReasoningControl
	switch {
	case p.DeclaredEffortLevels != "":
		control = provider.ReasoningControl{EffortLevels: p.DeclaredEffortLevels.Values(), Evidence: provider.ReasoningEvidence{Kind: "admin_declared", Reference: m.ID, CheckedAt: p.DeclaredAt}}
	case m.Reasoning != nil && m.Reasoning.Controls[provider.ChatProtocol].Evidence.Kind == "upstream_declared":
		control = m.Reasoning.Controls[provider.ChatProtocol]
	case m.ClientReference != nil && m.ClientReference.Declared != nil:
		control = *m.ClientReference.Declared
	default:
		return nil
	}
	control.Status = "declared"
	// Older cached registry declarations omitted Disable and never exported off.
	if control.Evidence.Kind == "public_registry" && control.Disable == "" {
		control.Disable = "unsupported"
	} else if control.Disable != "unsupported" {
		control.Disable = "unknown"
	}
	control.Adaptive = "unknown"
	control.EffortLevels = slices.Clone(control.EffortLevels)
	control.DisableEffort = ""
	if len(control.EffortLevels) > 0 && !forwardsDeclaredEffort(m) {
		control.Status = "unknown"
		control.Note = "该适配器路径未确认转发思考档位"
		control.EffortLevels = []string{}
	}
	if len(control.EffortLevels) == 0 && control.Note == "" {
		control.EffortLevels = []string{}
		control.Note = "上游声明支持思考，未声明档位"
	}
	return &provider.ReasoningCapability{Output: "unknown", Controls: map[provider.Protocol]provider.ReasoningControl{provider.ChatProtocol: control}}
}
func forwardsDeclaredEffort(m provider.Model) bool {
	platform, _, _ := provider.ParseModel(m.ID)
	switch platform {
	case provider.Trae, provider.WorkBuddy, provider.Qoder, provider.TeleAgent, provider.MobileClaw, provider.Cline, provider.CodeArts, provider.Kiro, provider.Raccoon:
		return true
	}
	return false
}

func lookupReference(reg *modelmeta.Registry, name string) (modelmeta.UpstreamModelMetadata, bool) {
	ref, ok := reg.Lookup(name, referenceProviders)
	if !ok {
		if alias, found := clientReferenceAliases[strings.ToLower(name)]; found {
			ref, ok = reg.Lookup(alias, referenceProviders)
		}
	}
	return ref, ok
}
func declarationFromReference(ref modelmeta.UpstreamModelMetadata, date string) *provider.ReasoningControl {
	if ref.Reasoning == nil || !*ref.Reasoning {
		return nil
	}
	c := provider.ReasoningControl{Evidence: provider.ReasoningEvidence{Kind: "public_registry", Reference: modelmeta.RegistryURL + "#" + ref.ID, CheckedAt: date}}
	c.Disable = "unsupported"
	if slices.Contains(ref.SupportedReasoningLevels, "none") {
		// A registry option alone does not verify the transport's off encoding.
		c.Disable = "unknown"
	}
	for _, level := range ref.SupportedReasoningLevels {
		switch level {
		case "minimal", "low", "medium", "high", "xhigh", "max":
			c.EffortLevels = append(c.EffortLevels, level)
		}
	}
	return &c
}
