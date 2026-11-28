package config

import (
	"codearts2api/internal/provider"
	"fmt"
)

// Value fields keep ModelPolicy snapshots comparable and immutable.
type ReasoningPolicy struct {
	Mode          string `json:"mode,omitempty"`
	DefaultEffort string `json:"default_effort,omitempty"`
}

func (p ReasoningPolicy) Validate() error {
	if p.Mode != "" && p.Mode != "legacy" && p.Mode != "validated" {
		return fmt.Errorf("思考控制模式无效")
	}
	if p.DefaultEffort != "" && p.Mode != "validated" {
		return fmt.Errorf("默认思考档位须启用已验证控制")
	}
	if p.DefaultEffort != "" {
		switch p.DefaultEffort {
		case "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return fmt.Errorf("默认思考档位无效")
		}
	}
	return nil
}
func ValidateReasoningSources(p ReasoningPolicy, ids []string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.Mode != "validated" {
		return nil
	}
	for _, id := range ids {
		c := provider.VerifiedReasoning(RawSource(id))
		if c == nil {
			continue
		}
		if p.DefaultEffort == "" || c.Supports(provider.ReasoningIntent{Protocol: provider.ChatProtocol, Present: true, Effort: p.DefaultEffort}) {
			return nil
		}
	}
	return ModelFailure(400, "unsupported_reasoning_control", "没有支持此思考设置的已验证来源；可用档位取决于精确来源")
}

// ReasoningAdmission is a request-local policy snapshot, rechecked under the
// existing storage lock before account selection. No alternate permission cache.
type ReasoningAdmission struct {
	RequestedControl string
	PolicyKey        string
	Policy           ReasoningPolicy
	Intent           provider.ReasoningIntent
}
