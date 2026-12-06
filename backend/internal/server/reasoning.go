package server

import (
	"codearts2api/internal/catalog"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/requestpolicy"
	"context"
	"fmt"
	"net/http"
)

type reasoningKey struct{}

func reasoningAdmission(ctx context.Context) *config.ReasoningAdmission {
	v, _ := ctx.Value(reasoningKey{}).(*config.ReasoningAdmission)
	return v
}
func (s *Server) prepareReasoning(r *http.Request, model provider.Model, body []byte, p provider.Protocol) (*http.Request, []byte, error) {
	policyKey := model.ID
	if plan := mappedPlan(r.Context()); plan != nil && plan.Selection.ID != "" {
		policyKey = config.UnifiedPolicyKey(plan.Selection.ID)
	}
	policy, _ := s.Store.ModelPolicy(policyKey)
	if policy.ReasoningPolicy.Mode != "validated" {
		return r, body, nil
	}
	intent, err := requestpolicy.ParseReasoning(body, p)
	if err != nil {
		return r, nil, config.ModelFailure(400, "invalid_reasoning_control", err.Error())
	}
	requestedControl := intent.Effort
	if requestedControl == "" {
		requestedControl = intent.Thinking
	}
	// Summary control remains independent, including legacy model-specific hooks.
	if !intent.Present && policy.ReasoningPolicy.DefaultEffort != "" && !requestpolicy.IsProtocolSummary(body, p, r.Header.Get("X-CodeArts-Request-Kind") == "summary") {
		intent.Present = true
		intent.Effort = policy.ReasoningPolicy.DefaultEffort
		body, err = requestpolicy.WithDefaultReasoning(body, p, intent.Effort)
		if err != nil {
			return r, nil, err
		}
	}
	if intent.Present {
		plan := mappedPlan(r.Context())
		if plan != nil {
			ids := make([]string, 0, len(plan.IDs))
			for _, id := range plan.IDs {
				if provider.VerifiedReasoning(id).Supports(intent) {
					ids = append(ids, id)
				}
			}
			if len(ids) == 0 {
				return r, nil, unsupportedReasoning(intent)
			}
			plan.IDs = ids
		} else if !provider.VerifiedReasoning(model.ID).Supports(intent) {
			return r, nil, unsupportedReasoning(intent)
		}
	}
	control := &config.ReasoningAdmission{RequestedControl: requestedControl, PolicyKey: policyKey, Policy: policy.ReasoningPolicy, Intent: intent}
	return r.WithContext(context.WithValue(r.Context(), reasoningKey{}, control)), body, nil
}
func unsupportedReasoning(i provider.ReasoningIntent) error {
	return config.ModelFailure(400, "unsupported_reasoning_control", fmt.Sprintf("没有支持 %s 思考控制 effort=%q、thinking=%q、budget=%d 的授权来源；可用控制见该模型 reasoning_control 元数据", i.Protocol, i.Effort, i.Thinking, i.Budget))
}

// Public metadata contains only the model projection already scoped by routing.
func clientReasoningCapability(model provider.Model) *provider.ReasoningCapability {
	cap := model.Reasoning
	if model.Source != "mapping" {
		cap = provider.VerifiedReasoning(model.ID)
	}
	return cap
}

func addReasoningProfile(out map[string]any, model provider.Model, p *config.ModelPolicy) {
	cap := clientReasoningCapability(model)
	if model.Source != "mapping" && p != nil {
		cap = catalog.SourceReasoning(model, *p)
	}
	mode := "legacy"
	effort := ""
	if p != nil && p.ReasoningPolicy.Mode == "validated" {
		mode = "validated"
		effort = p.ReasoningPolicy.DefaultEffort
	}
	if mode == "validated" && cap != nil {
		messages := cap.Controls[provider.MessagesProtocol]
		out["claude_code"] = map[string]any{"thinking_control": false, "effort_control": len(messages.EffortLevels) > 0, "effort_levels": messages.EffortLevels}
	}
	out["reasoning_control"] = map[string]any{"version": 1, "mode": mode, "default_effort": effort, "capability": cap}
}

// Encoded means passed to the transport, not proof that a remote model used it.
func captureReasoningEncoding(ctx context.Context, model string) {
	control := reasoningAdmission(ctx)
	if control == nil || !control.Intent.Present {
		return
	}
	if c, ok := ctx.Value(usageContextKey{}).(*usageCapture); ok {
		if cap := provider.VerifiedReasoning(model); cap != nil {
			c.reasoningEncoded = control.Intent.Effort
			if c.reasoningEncoded == "" {
				c.reasoningEncoded = control.Intent.Thinking
			}
			c.reasoningRevision = cap.Controls[control.Intent.Protocol].Evidence.Revision
		}
	}
}
