package kiro

import (
	"encoding/json"
	"fmt"
	"strings"
)

type wireTurn struct {
	User      *userMessage      `json:"userInputMessage,omitempty"`
	Assistant *assistantMessage `json:"assistantResponseMessage,omitempty"`
}
type messageContext struct {
	Tools   []any `json:"tools,omitempty"`
	Results []any `json:"toolResults,omitempty"`
}
type userMessage struct {
	Content string         `json:"content"`
	Model   string         `json:"modelId"`
	Origin  string         `json:"origin"`
	Context messageContext `json:"userInputMessageContext"`
	Images  []any          `json:"images,omitempty"`
}
type assistantMessage struct {
	Content string `json:"content"`
	Tools   []any  `json:"toolUses,omitempty"`
}

// Kiro requires text on tool-result and image-only turns.
func (m userMessage) forWire() wireTurn {
	if strings.TrimSpace(m.Content) == "" {
		switch {
		case len(m.Context.Results) > 0:
			m.Content = "Tool results provided."
		case len(m.Images) > 0:
			m.Content = "Image provided."
		}
	}
	return wireTurn{User: &m}
}

func encodeTurns(messages []map[string]json.RawMessage, model string, specs []any) ([]wireTurn, wireTurn, error) {
	var systems []string
	var history []wireTurn
	var current *userMessage
	var lastAssistant *assistantMessage
	flushUser := func() {
		if current != nil {
			history = append(history, current.forWire())
			current = nil
		}
	}
	flushAssistant := func() {
		if lastAssistant != nil {
			if strings.TrimSpace(lastAssistant.Content) == "" && len(lastAssistant.Tools) > 0 {
				lastAssistant.Content = " "
			}
			history = append(history, wireTurn{Assistant: lastAssistant})
			lastAssistant = nil
		}
	}
	for _, m := range messages {
		role := field(m, "role")
		text, images, e := contentText(m["content"])
		if e != nil {
			return nil, wireTurn{}, e
		}
		switch role {
		case "system", "developer":
			if len(images) > 0 {
				return nil, wireTurn{}, invalid("系统提示词不支持图片")
			}
			systems = append(systems, "["+role+"]\n"+text+"\n[/"+role+"]")
		case "user", "tool":
			flushAssistant()
			if current == nil {
				current = &userMessage{Model: model, Origin: "AI_EDITOR"}
			}
			if role == "tool" {
				id := field(m, "tool_call_id")
				if id == "" {
					return nil, wireTurn{}, invalid("工具结果需要 tool_call_id")
				}
				if len(images) > 0 {
					// Kiro accepts images on userInputMessage, alongside its toolResults.
					// Identify their positions when several tools return images in one turn.
					first := len(current.Images) + 1
					current.Images = append(current.Images, images...)
					if text != "" {
						text += "\n"
					}
					text += fmt.Sprintf("[Attached images %d–%d]", first, len(current.Images))
				}
				current.Context.Results = append(current.Context.Results, map[string]any{"toolUseId": id, "content": []any{map[string]string{"text": text}}, "status": "success"})
			} else {
				if current.Content != "" {
					current.Content += "\n"
				}
				current.Content += text
				current.Images = append(current.Images, images...)
			}
		case "assistant":
			if len(images) > 0 {
				return nil, wireTurn{}, invalid("助手历史不支持图片")
			}
			flushUser()
			if lastAssistant == nil {
				lastAssistant = &assistantMessage{}
			}
			if lastAssistant.Content != "" {
				lastAssistant.Content += "\n"
			}
			lastAssistant.Content += text
			if refusal := field(m, "refusal"); refusal != "" {
				lastAssistant.Content += refusal
			}
			// This endpoint cannot replay historical reasoning. Encoding it as
			// <thinking> assistant text can cause context-only, empty replies.
			if lastAssistant.Content == "" && field(m, "reasoning_content") != "" {
				lastAssistant.Content = " "
			}
			var calls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			}
			if b := m["tool_calls"]; len(b) > 0 && string(b) != "null" && json.Unmarshal(b, &calls) != nil {
				return nil, wireTurn{}, invalid("历史工具调用无效")
			}
			for _, call := range calls {
				var obj map[string]json.RawMessage
				if call.ID == "" || call.Type != "function" || call.Function.Name == "" || json.Unmarshal([]byte(call.Function.Arguments), &obj) != nil || obj == nil {
					return nil, wireTurn{}, invalid("历史工具参数必须为完整 JSON 对象")
				}
				lastAssistant.Tools = append(lastAssistant.Tools, map[string]any{"toolUseId": call.ID, "name": call.Function.Name, "input": json.RawMessage(call.Function.Arguments)})
			}
		default:
			return nil, wireTurn{}, invalid("未知消息角色")
		}
	}
	if lastAssistant != nil || current == nil {
		return nil, wireTurn{}, invalid("最后一条消息必须是用户输入或工具结果")
	}
	current.Context.Tools = specs
	currentTurn := current.forWire()
	if len(systems) > 0 {
		prefix := strings.Join(systems, "\n\n") + "\n\n"
		if len(history) > 0 {
			if history[0].User == nil {
				return nil, wireTurn{}, invalid("对话历史应以用户消息开始")
			}
			history[0].User.Content = prefix + history[0].User.Content
		} else {
			currentTurn.User.Content = prefix + currentTurn.User.Content
		}
	}
	return history, currentTurn, nil
}
