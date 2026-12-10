package provider

import (
	_ "embed"
	"encoding/json"
	"slices"
)

// Exact wire-field identifiers and upstream schema references for declared effort controls.
const (
	ReasoningFieldOutputConfig = "output_config"
	ReasoningFieldReasoning    = "reasoning"

	KiroOutputConfigEffortRef = "ListAvailableModels#additionalModelRequestFieldsSchema.output_config.effort"
	KiroReasoningEffortRef    = "ListAvailableModels#additionalModelRequestFieldsSchema.reasoning.effort"
	RaccoonThinkingLevelsRef  = "model_catalog#params.raccoon_thinking"
)

// ReasoningCapability describes this transport, not a similarly named base model.
// Published values are immutable. Unknown controls are deliberately absent.
type ReasoningCapability struct {
	Output   string                        `json:"output"`
	Controls map[Protocol]ReasoningControl `json:"controls"`
}
type ReasoningControl struct {
	Sources       []ReasoningEvidence `json:"sources,omitempty"`
	Note          string              `json:"note,omitempty"`
	Status        string              `json:"status"`
	EffortLevels  []string            `json:"effort_levels"`
	Disable       string              `json:"disable"`
	DisableEffort string              `json:"disable_effort,omitempty"`
	Adaptive      string              `json:"adaptive"`
	Evidence      ReasoningEvidence   `json:"evidence"`
}
type ReasoningEvidence struct {
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	CheckedAt string `json:"checked_at"`
	Revision  string `json:"adapter_revision"`
}

// ReasoningIntent keeps explicit absence separate from disabling or defaults.
type ReasoningIntent struct {
	Protocol     Protocol
	Present      bool
	Effort       string
	Thinking     string
	Budget       int
	NativeSwitch bool
}

func (c *ReasoningCapability) Supports(i ReasoningIntent) bool {
	if !i.Present {
		return true
	}
	if c == nil {
		return false
	}
	v, ok := c.Controls[i.Protocol]
	if !ok || v.Status != "supported" {
		return false
	}
	if i.Budget != 0 || i.Thinking == "enabled" || i.NativeSwitch {
		return false
	}
	if i.Thinking == "adaptive" && v.Adaptive != "supported" {
		return false
	}
	if i.Thinking == "disabled" {
		return v.Disable == "supported"
	}
	if i.Effort == "none" {
		return v.DisableEffort == "none"
	}
	return slices.Contains(v.EffortLevels, i.Effort)
}

// VerifiedReasoning is the versioned, exact transport contract. It is shared by
// catalog projection and atomic admission, so stale/foreign metadata cannot
// expand the executor's supported controls. Effort levels describe successful
// requests; they do not assert measured quality differences between levels.
func VerifiedReasoning(id string) *ReasoningCapability {
	c := verifiedTransportReasoning(id)
	if c != nil {
		if chat, ok := c.Controls[ChatProtocol]; ok && len(chat.EffortLevels) > 0 {
			messages := c.Controls[MessagesProtocol]
			messages.Status = "supported"
			messages.EffortLevels = slices.Clone(chat.EffortLevels)
			messages.Adaptive = "supported" // Only adaptive accompanied by an explicit effort.
			messages.Evidence = ReasoningEvidence{Kind: "protocol_conversion", Reference: "docs/CLIENTS.md", Revision: "messages-effort-v1"}
			c.Controls[MessagesProtocol] = messages
			// The Responses-to-Chat bridge preserves explicit effort. Keep native
			// Responses contracts (including their disable rules) authoritative.
			if _, exists := c.Controls[ResponsesProtocol]; !exists {
				c.Controls[ResponsesProtocol] = ReasoningControl{
					Status: "supported", EffortLevels: slices.Clone(chat.EffortLevels),
					Disable: "unsupported", Adaptive: "unsupported",
					Evidence: ReasoningEvidence{Kind: "protocol_conversion", Reference: "docs/CLIENTS.md", Revision: "responses-effort-v1"},
				}
			}
		}
	}
	return c
}

func verifiedTransportReasoning(id string) *ReasoningCapability {
	switch id {
	case "awsquick/global/fast", "awsquick/global/balanced", "awsquick/global/smart":
		return &ReasoningCapability{Output: "unknown", Controls: map[Protocol]ReasoningControl{
			ChatProtocol: {Status: "supported", EffortLevels: []string{"low", "medium", "high"}, Disable: "unknown", Adaptive: "unsupported",
				Evidence: ReasoningEvidence{Kind: "live_request_compatibility", Reference: "docs/AWS-QUICK.md", CheckedAt: "2026-12-02", Revision: "quick-thinking-effort-v1"}},
		}}
	case "deepseek-v4.1-flash", "workbuddy/cn/deepseek-v4.1-flash", "mobileclaw/cn/deepseek-v4.1-flash":
		evidence := ReasoningEvidence{Kind: "live_parameter_validation", Reference: "docs/acceptance/REASONING-CONTROL-R4-2026-11-27.md", CheckedAt: "2026-11-27", Revision: "deepseek-effort-v1"}
		chat := ReasoningControl{Status: "supported", EffortLevels: []string{"low", "medium", "high", "xhigh", "max"}, Disable: "supported", Adaptive: "unsupported", Evidence: evidence}
		if id != "deepseek-v4.1-flash" {
			chat.DisableEffort = "none"
		}
		if id == "mobileclaw/cn/deepseek-v4.1-flash" {
			return &ReasoningCapability{Output: "supported", Controls: map[Protocol]ReasoningControl{ChatProtocol: chat}}
		}
		responses := chat
		responses.Disable = "unsupported" // Responses uses effort, not Chat's native switch.
		messages := ReasoningControl{Status: "supported", EffortLevels: []string{}, Disable: "supported", Adaptive: "unsupported", Evidence: evidence}
		return &ReasoningCapability{Output: "supported", Controls: map[Protocol]ReasoningControl{ChatProtocol: chat, ResponsesProtocol: responses, MessagesProtocol: messages}}
	case "teleagent/cn/chat-pro", "teleagent/cn/chat-flagship", "teleagent/cn/chat-nano":
		disable := "unsupported"
		if id == "teleagent/cn/chat-pro" {
			disable = "supported"
		}
		return &ReasoningCapability{Output: "supported", Controls: map[Protocol]ReasoningControl{
			ChatProtocol: {Status: "supported", EffortLevels: []string{"low", "medium", "high", "xhigh", "max"}, Disable: disable, Adaptive: "unknown", Evidence: ReasoningEvidence{Kind: "live_parameter_validation", Reference: "docs/acceptance/REASONING-CONTROL-R4-2026-11-27.md", CheckedAt: "2026-11-27", Revision: "teleagent-chat-effort-v2"}},
		}}
	case "teleagent/cn/chat-flash", "mobileclaw/cn/glm-5.3":
		return &ReasoningCapability{Output: "supported", Controls: map[Protocol]ReasoningControl{
			ChatProtocol: {Status: "supported", EffortLevels: []string{"low", "high", "max"}, Disable: "unsupported", Adaptive: "unsupported", Evidence: ReasoningEvidence{Kind: "live_parameter_validation", Reference: "REASONING-CONTROL-PLAN#2026-11-27", CheckedAt: "2026-11-27", Revision: "chat-effort-v1"}},
		}}
	}
	if levels, ok := normalReasoningSources[id]; ok {
		return &ReasoningCapability{Output: "unknown", Controls: map[Protocol]ReasoningControl{
			ChatProtocol: {Status: "supported", EffortLevels: slices.Clone(levels), Disable: "unknown", Adaptive: "unknown",
				Evidence: ReasoningEvidence{Kind: "live_request_compatibility", Reference: "docs/acceptance/REASONING-LEVELS-ALL-2026-11-27.csv", CheckedAt: "2026-11-27", Revision: "normal-sources-v1"}},
		}}
	}
	return nil
}

// This exact-source list is the accepted batch result. Existing per-protocol
// contracts above retain their independently tested disable and bridge support.
//
//go:embed reasoning_sources.json
var normalReasoningJSON []byte

var normalReasoningSources = func() map[string][]string {
	var sources map[string][]string
	if err := json.Unmarshal(normalReasoningJSON, &sources); err != nil {
		panic(err)
	}
	return sources
}()
