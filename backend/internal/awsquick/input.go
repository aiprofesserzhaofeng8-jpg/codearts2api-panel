package awsquick

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"codearts2api/internal/providerhttp"
)

type chatInput struct {
	effort string
	text   string
	images []imageFile
	bridge toolBridge
}
type imageFile struct {
	name, mime string
	data       []byte
}
type functionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}
type toolBridge struct {
	marker   string
	allowed  map[string]bool
	required string
	single   bool
}
type requestMessage struct {
	Role       string
	Content    json.RawMessage
	ToolCalls  json.RawMessage `json:"tool_calls"`
	ToolCallID string          `json:"tool_call_id"`
}

func parseInput(raw []byte) (chatInput, error) {
	var in chatInput
	var req struct {
		Effort   json.RawMessage `json:"reasoning_effort"`
		Messages []requestMessage
		Tools    []struct {
			Type     string
			Function functionSpec
		}
		Functions  []json.RawMessage
		ToolChoice json.RawMessage `json:"tool_choice"`
		Parallel   *bool           `json:"parallel_tool_calls"`
		N          int
	}
	if json.Unmarshal(raw, &req) != nil || len(req.Messages) == 0 || req.N > 1 || len(req.Functions) > 0 {
		return in, invalid("Quick 请求需要单份对话和 function 类型工具")
	}
	if len(req.Effort) > 0 {
		if err := json.Unmarshal(req.Effort, &in.effort); err != nil {
			return in, invalid("Quick 思考档位必须为字符串")
		}
		switch in.effort {
		case "low", "medium", "high":
		default:
			return in, invalid("Quick 思考档位须为 low、medium 或 high")
		}
	}
	var lines []string
	for _, m := range req.Messages {
		text, err := in.content(m.Content)
		if err != nil {
			return in, err
		}
		switch m.Role {
		case "system", "developer", "user":
		case "assistant":
			if len(m.ToolCalls) > 0 && !bytes.Equal(m.ToolCalls, []byte("null")) {
				text += "\nPrevious assistant tool calls: " + string(m.ToolCalls)
			}
		case "tool":
			if m.ToolCallID == "" {
				return in, invalid("工具结果缺少 tool_call_id")
			}
			text = "Result for " + m.ToolCallID + ": " + text
		default:
			return in, invalid("Quick 不支持此消息角色")
		}
		if len(req.Messages) == 1 && m.Role == "user" {
			lines = append(lines, text)
		} else {
			lines = append(lines, m.Role+": "+text)
		}
	}
	in.text = strings.Join(lines, "\n\n")
	specs := make([]functionSpec, 0, len(req.Tools))
	names := map[string]bool{}
	for _, tool := range req.Tools {
		n := tool.Function.Name
		if tool.Type != "function" || n == "" || names[n] {
			return in, invalid("Quick 工具须为唯一命名的 function")
		}
		names[n] = true
		specs = append(specs, tool.Function)
	}
	choice := "auto"
	if len(req.ToolChoice) > 0 && string(req.ToolChoice) != "null" {
		if json.Unmarshal(req.ToolChoice, &choice) != nil {
			var named struct {
				Type     string
				Function functionSpec
			}
			if json.Unmarshal(req.ToolChoice, &named) != nil || named.Type != "function" || !names[named.Function.Name] {
				return in, invalid("无效的 tool_choice")
			}
			in.bridge.required = named.Function.Name
			choice = "required"
		}
	}
	switch choice {
	case "none":
		return in, nil
	case "auto":
	case "required":
		if len(specs) == 0 {
			return in, invalid("tool_choice 需要已声明的工具")
		}
		if in.bridge.required == "" {
			in.bridge.required = "*"
		}
	default:
		return in, invalid("无效的 tool_choice")
	}
	if len(specs) > 0 {
		b := &in.bridge
		b.marker = "quick_calls_" + uuid()
		b.allowed = names
		b.single = req.Parallel != nil && !*req.Parallel
		data, _ := json.Marshal(specs)
		rule := "When the user asks you to use one of the client functions below, issue its call now. Otherwise answer normally or use a function if needed."
		if b.required == "*" {
			rule = "Request a client tool."
		} else if b.required != "" {
			rule = "Request only the client tool named " + b.required + "."
		}
		if b.single {
			rule += " Request at most one call."
		}
		in.text = "Client tool protocol. " + rule + " To request tools, return ONLY a JSON object of this exact shape: {\"" + b.marker + "\":[{\"name\":\"TOOL_NAME\",\"arguments\":{}}]}. Use only the following definitions. The JSON object is the actual call. The client executes it and supplies the result in a tool message.\n" + string(data) + "\n\n" + in.text
		if req.Messages[len(req.Messages)-1].Role == "tool" {
			in.text += "\n\nContinue from the tool result above. Use its actual returned value to answer the original user request. If the result completes the task, give the final answer now."
		}
	}
	return in, nil
}
func (in *chatInput) content(raw json.RawMessage) (string, error) {
	var plain string
	if len(raw) == 0 || json.Unmarshal(raw, &plain) == nil {
		return plain, nil
	}
	var parts []struct {
		Type, Text string
		ImageURL   struct{ URL string } `json:"image_url"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return "", invalid("无效的 Quick 消息内容")
	}
	var s strings.Builder
	for _, p := range parts {
		switch p.Type {
		case "text":
			s.WriteString(p.Text)
		case "image_url":
			if len(in.images) >= 20 {
				return "", invalid("每次最多 20 张图片")
			}
			header, data, ok := strings.Cut(p.ImageURL.URL, ",")
			if !ok || (header != "data:image/jpeg;base64" && header != "data:image/png;base64") {
				return "", invalid("Quick 需要内嵌的 JPEG 或 PNG 图片")
			}
			const limit = 10 * 1024 * 1024
			if len(data) > base64.StdEncoding.EncodedLen(limit) {
				return "", invalid("图片超过 10 MiB")
			}
			image, err := base64.StdEncoding.DecodeString(data)
			mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
			if err != nil || len(image) > limit || http.DetectContentType(image) != mime {
				return "", invalid("图片格式或数据无效")
			}
			filename := fmt.Sprintf("image-%d.%s", len(in.images)+1, strings.TrimPrefix(mime, "image/"))
			in.images = append(in.images, imageFile{filename, mime, image})
			s.WriteString(" [attached " + filename + "] ")
		default:
			return "", invalid("Quick 仅支持文本、JPEG 和 PNG")
		}
	}
	return s.String(), nil
}

func (b toolBridge) reply(text string) ([]object, error) {
	body := strings.TrimSpace(text)
	if strings.HasPrefix(body, "```json") && strings.HasSuffix(body, "```") {
		body = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body, "```json"), "```"))
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &envelope) != nil || envelope[b.marker] == nil {
		if b.required != "" || strings.Contains(body, b.marker) {
			return nil, providerhttp.Broken(name)
		}
		return nil, nil
	}
	var parsed []struct {
		Name      string
		Arguments json.RawMessage
	}
	if len(envelope) != 1 || json.Unmarshal(envelope[b.marker], &parsed) != nil || len(parsed) == 0 || (b.single && len(parsed) > 1) {
		return nil, providerhttp.Broken(name)
	}
	calls := make([]object, 0, len(parsed))
	for i, p := range parsed {
		if !b.allowed[p.Name] || (b.required != "" && b.required != "*" && b.required != p.Name) || len(p.Arguments) == 0 || p.Arguments[0] != '{' {
			return nil, providerhttp.Broken(name)
		}
		calls = append(calls, object{"index": i, "id": "call_" + uuid(), "type": "function", "function": object{"name": p.Name, "arguments": string(p.Arguments)}})
	}
	return calls, nil
}
