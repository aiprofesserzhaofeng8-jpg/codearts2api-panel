package kiro

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

func contentText(raw json.RawMessage) (string, []any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil, nil
	}
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil, invalid("消息 content 必须为文本或内容块数组")
	}
	var parts []string
	var images []any
	for _, b := range blocks {
		switch field(b, "type") {
		case "text":
			parts = append(parts, field(b, "text"))
		case "image_url":
			var v struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(b["image_url"], &v) != nil {
				return "", nil, invalid("图片格式无效")
			}
			prefix, data, ok := strings.Cut(v.URL, ",")
			if !ok || !strings.HasPrefix(prefix, "data:image/") || !strings.HasSuffix(prefix, ";base64") {
				return "", nil, invalid("图片仅支持 base64 data URL，不读取外部地址")
			}
			format := strings.TrimSuffix(strings.TrimPrefix(prefix, "data:image/"), ";base64")
			if format == "jpg" {
				format = "jpeg"
			}
			if format != "png" && format != "jpeg" && format != "webp" && format != "gif" {
				return "", nil, invalid("不支持该图片类型")
			}
			if len(data) > 6<<20 {
				return "", nil, invalid("图片过大")
			}
			decoded, e := base64.StdEncoding.DecodeString(data)
			if e != nil || len(decoded) == 0 || len(decoded) > 4<<20 {
				return "", nil, invalid("图片 base64 无效或过大")
			}
			images = append(images, map[string]any{"format": format, "source": map[string]string{"bytes": data}})
		default:
			return "", nil, invalid("暂不支持该消息内容块")
		}
	}
	return strings.Join(parts, "\n"), images, nil
}
func chatBody(a Credentials, r provider.Request) (any, error) {
	if r.Model == "" || len(r.Model) > 200 || strings.ContainsAny(r.Model, "/\r\n\x00") {
		return nil, invalid("型号无效")
	}
	var input map[string]json.RawMessage
	if json.Unmarshal(r.Body, &input) != nil || input == nil {
		return nil, invalid("请求必须为 JSON 对象")
	}
	for _, key := range []string{"response_format", "thinking", "reasoning_effort"} {
		if b := input[key]; len(b) > 0 && string(b) != "null" {
			return nil, invalid("暂不支持 " + key + " 控制，请移除此参数")
		}
	}
	if b := input["parallel_tool_calls"]; len(b) > 0 && string(b) != "null" {
		var parallel bool
		if json.Unmarshal(b, &parallel) != nil || !parallel {
			return nil, invalid("原生端点不支持禁止并行工具调用")
		}
	}
	for _, key := range []string{"temperature", "top_p", "seed", "stop", "frequency_penalty", "presence_penalty"} {
		if b := input[key]; len(b) > 0 && string(b) != "null" {
			return nil, invalid("原生端点不支持 " + key + " 控制")
		}
	}
	var n int
	if b := input["n"]; len(b) > 0 && (json.Unmarshal(b, &n) != nil || n != 1) {
		return nil, invalid("仅支持 n=1")
	}
	// Kiro has no native max_tokens field. The upstream controls the output limit;
	// accept the mandatory Anthropic compatibility parameter, without claiming it
	// is enforced. See docs/KIRO.md for this protocol limitation.
	var tools []map[string]json.RawMessage
	if b := input["tools"]; len(b) > 0 && string(b) != "null" && json.Unmarshal(b, &tools) != nil {
		return nil, invalid("tools 格式无效")
	}
	choice := field(input, "tool_choice")
	if b := input["tool_choice"]; len(b) > 0 && string(b) != "null" && choice != "auto" && choice != "none" {
		return nil, invalid("tool_choice 仅支持 auto / none")
	}
	if choice == "none" {
		tools = nil
	}
	var specs []any
	for _, tool := range tools {
		if field(tool, "type") != "function" {
			return nil, invalid("仅支持 function 工具")
		}
		var f map[string]json.RawMessage
		if json.Unmarshal(tool["function"], &f) != nil || field(f, "name") == "" {
			return nil, invalid("工具定义无效")
		}
		schema := f["parameters"]
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(schema, &obj) != nil || obj == nil {
			return nil, invalid("工具 parameters 必须为 JSON 对象")
		}
		desc := field(f, "description")
		if len(desc) > 10000 {
			return nil, invalid("工具描述过长，请缩短到 10000 字节以内")
		}
		specs = append(specs, map[string]any{"toolSpecification": map[string]any{"name": field(f, "name"), "description": desc, "inputSchema": map[string]any{"json": schema}}})
	}
	var messages []map[string]json.RawMessage
	if json.Unmarshal(input["messages"], &messages) != nil || len(messages) == 0 {
		return nil, invalid("缺少 messages")
	}
	history, current, e := encodeTurns(messages, r.Model, specs)
	if e != nil {
		return nil, e
	}
	id, e := uuid()
	if e != nil {
		return nil, e
	}
	session := r.SessionID
	if session == "" {
		session = id
	}
	state := map[string]any{"conversationId": session, "agentContinuationId": id, "agentTaskType": "vibe", "chatTriggerType": "MANUAL", "currentMessage": current}
	if len(history) > 0 {
		state["history"] = history
	}
	body := map[string]any{"conversationState": state}
	if a.ProfileARN != "" {
		body["profileArn"] = a.ProfileARN
	}
	return body, nil
}
func (c *Client) Stream(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	a, e := decode(raw)
	if e != nil {
		return e
	}
	region, ok := c.Regions[a.Region]
	if !ok {
		return invalid("region 无效")
	}
	body, e := chatBody(a, r)
	if e != nil {
		return e
	}
	endpoint, target := region.Runtime+"/generateAssistantResponse", ""
	if a.APIKey != "" {
		endpoint = region.Runtime + "/"
		target = "AmazonCodeWhispererStreamingService.GenerateAssistantResponse"
	}
	resp, e := c.request(ctx, http.MethodPost, endpoint, a, target, body)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return providerhttp.FailureResponse("Kiro", resp)
	}
	model := provider.ModelID(provider.Kiro, a.Region, r.Model)
	report := streamReport{contextWindow: r.ContextWindow}
	err := report.convertResponse(ctx, resp.Body, model, func(chunk []byte) error {
		err := emit(chunk)
		if err == nil {
			report.delivered = true
		}
		return err
	})
	if err != nil && ctx.Err() == nil {
		report.logFailure(r.RequestID, model)
	}
	return err
}
