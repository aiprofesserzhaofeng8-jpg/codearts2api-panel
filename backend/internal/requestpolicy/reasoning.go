package requestpolicy

import (
	"bytes"
	"codearts2api/internal/provider"
	"encoding/json"
	"fmt"
)

// ParseReasoning is called only on the opted-in path. Legacy requests retain
// their original adapter validation and unknown-field behavior.
func ParseReasoning(body []byte, p provider.Protocol) (provider.ReasoningIntent, error) {
	i := provider.ReasoningIntent{Protocol: p}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return i, err
	}
	field := func(raw json.RawMessage, name string) (string, error) {
		var s string
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &s) != nil || s == "" {
			return "", fmt.Errorf("%s 必须为非空字符串", name)
		}
		return s, nil
	}
	// Do not let an unrecognized native switch silently trigger a default.
	if raw, ok := obj["enable_thinking"]; ok {
		var enabled bool
		if string(raw) == "null" || json.Unmarshal(raw, &enabled) != nil {
			return i, fmt.Errorf("enable_thinking 必须为布尔值")
		}
		i.Present = true
		i.NativeSwitch = true
		i.Thinking = "disabled"
		if enabled {
			i.Thinking = "enabled"
		}
		if _, other := obj["thinking"]; other {
			return i, fmt.Errorf("思考控制字段冲突")
		}
	}
	effort := obj["reasoning_effort"]
	if p == provider.ResponsesProtocol || p == provider.MessagesProtocol {
		name := "reasoning"
		if p == provider.MessagesProtocol {
			name = "output_config"
		}
		if raw, ok := obj[name]; ok {
			var nested map[string]json.RawMessage
			if json.Unmarshal(raw, &nested) != nil || nested == nil {
				return i, fmt.Errorf("%s 必须为对象", name)
			}
			if e, ok := nested["effort"]; ok {
				if effort != nil {
					return i, fmt.Errorf("思考控制字段冲突")
				}
				effort = e
			}
		}
	}
	if effort != nil {
		i.Present = true
		var err error
		i.Effort, err = field(effort, "effort")
		if err != nil {
			return i, err
		}
	}
	if i.Thinking != "" && i.Effort != "" {
		return i, fmt.Errorf("思考控制字段冲突")
	}
	if raw, ok := obj["thinking"]; ok {
		i.Present = true
		var thinking map[string]json.RawMessage
		if json.Unmarshal(raw, &thinking) != nil || thinking == nil {
			return i, fmt.Errorf("thinking 必须为对象")
		}
		var err error
		i.Thinking, err = field(thinking["type"], "thinking.type")
		if err != nil {
			return i, err
		}
		switch i.Thinking {
		case "disabled", "enabled", "adaptive":
		default:
			return i, fmt.Errorf("thinking.type 无效")
		}
		for key := range thinking {
			if key != "type" && key != "budget_tokens" {
				return i, fmt.Errorf("不支持 thinking.%s", key)
			}
		}
		if budget, ok := thinking["budget_tokens"]; ok {
			if json.Unmarshal(budget, &i.Budget) != nil || i.Budget <= 0 || i.Thinking != "enabled" {
				return i, fmt.Errorf("thinking.budget_tokens 必须为 enabled 模式下的正整数")
			}
		}
		if i.Effort != "" && !(p == provider.MessagesProtocol && i.Thinking == "adaptive") {
			return i, fmt.Errorf("思考控制字段冲突")
		}
	}
	return i, nil
}
func WithDefaultReasoning(body []byte, p provider.Protocol, effort string) ([]byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	value, _ := json.Marshal(effort)
	switch p {
	case provider.ChatProtocol:
		obj["reasoning_effort"] = value
	case provider.ResponsesProtocol, provider.MessagesProtocol:
		name := "reasoning"
		if p == provider.MessagesProtocol {
			name = "output_config"
		}
		nested := map[string]json.RawMessage{}
		if len(obj[name]) > 0 {
			if err := json.Unmarshal(obj[name], &nested); err != nil {
				return nil, err
			}
		}
		nested["effort"] = value
		obj[name], _ = json.Marshal(nested)
	}
	return json.Marshal(obj)
}
