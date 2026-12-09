package kiro

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"codearts2api/internal/provider"
)

// AWS EventStream validates both CRCs before allocating or exposing payloads.
// No resynchronization: a damaged stream must never be reported as completed.
func readFrame(r io.Reader) (map[string]string, []byte, error) {
	var pre [12]byte
	n, e := io.ReadFull(r, pre[:])
	if e == io.EOF && n == 0 {
		return nil, nil, io.EOF
	}
	if e != nil {
		return nil, nil, provider.NewTransportError("Kiro", e)
	}
	total, hlen := binary.BigEndian.Uint32(pre[:4]), binary.BigEndian.Uint32(pre[4:8])
	if crc32.ChecksumIEEE(pre[:8]) != binary.BigEndian.Uint32(pre[8:]) || total < 16 || total > 8<<20 || hlen > 128<<10 || hlen > total-16 {
		return nil, nil, brokenStream("帧长度或前导校验错误")
	}
	data := make([]byte, total-12)
	if _, e = io.ReadFull(r, data); e != nil {
		return nil, nil, provider.NewTransportError("Kiro", e)
	}
	hash := crc32.NewIEEE()
	_, _ = hash.Write(pre[:])
	_, _ = hash.Write(data[:len(data)-4])
	if hash.Sum32() != binary.BigEndian.Uint32(data[len(data)-4:]) {
		return nil, nil, brokenStream("帧校验错误")
	}
	headers := map[string]string{}
	b := data[:hlen]
	for len(b) > 0 {
		size := int(b[0])
		b = b[1:]
		if size == 0 || len(b) < size+1 {
			return nil, nil, brokenStream("头字段长度无效")
		}
		name := string(b[:size])
		typ := b[size]
		b = b[size+1:]
		length := 0
		switch typ {
		case 0, 1:
			length = 0
		case 2:
			length = 1
		case 3:
			length = 2
		case 4:
			length = 4
		case 5, 8:
			length = 8
		case 9:
			length = 16
		case 6, 7:
			if len(b) < 2 {
				return nil, nil, brokenStream("头字段被截断")
			}
			length = int(binary.BigEndian.Uint16(b[:2]))
			b = b[2:]
		default:
			return nil, nil, brokenStream("头字段类型无效")
		}
		if len(b) < length {
			return nil, nil, brokenStream("头字段值被截断")
		}
		if typ == 7 {
			if !utf8.Valid(b[:length]) {
				return nil, nil, brokenStream("头字段文本无效")
			}
			if _, ok := headers[name]; ok {
				return nil, nil, brokenStream("重复头字段")
			}
			headers[name] = string(b[:length])
		}
		b = b[length:]
	}
	return headers, data[hlen : len(data)-4], nil
}

type streamTool struct {
	index    int
	name     string
	input    strings.Builder
	stopped  bool
	hasInput bool
}

func tokenValue(o map[string]json.RawMessage, keys ...string) (int64, bool) {
	for _, key := range keys {
		if b := o[key]; len(b) > 0 {
			v, e := strconv.ParseInt(string(b), 10, 64)
			return v, e == nil && v >= 0 && v < 1<<50
		}
	}
	return 0, false
}
func (report *streamReport) convertStream(ctx context.Context, r io.Reader, model string, emit func([]byte) error) error {
	id, e := uuid()
	if e != nil {
		return e
	}
	created := time.Now().Unix()
	started := false
	var turn streamTurn
	tools := map[string]*streamTool{}
	toolBytes := 0

	send := func(delta any, finish any) error {
		b, e := json.Marshal(map[string]any{"id": "chatcmpl-" + id, "object": "chat.completion.chunk", "created": created, "model": model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		if e != nil {
			return e
		}
		return emit(b)
	}
	start := func() error {
		if !started {
			started = true
			return send(map[string]string{"role": "assistant"}, nil)
		}
		return nil
	}
	for {
		if e := ctx.Err(); e != nil {
			return e
		}
		h, p, e := readFrame(r)
		if e == io.EOF {
			break
		}
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return e
		}
		report.count(h[":event-type"])
		if h[":message-type"] == "exception" || h[":message-type"] == "error" {
			if err := effortRejectedPayload(p); err != nil {
				return err
			}
			code := h[":exception-type"]
			if code == "" {
				code = h[":error-code"]
			}
			return upstreamException(code)
		}
		if h[":message-type"] != "event" {
			return brokenStream("消息类型无效")
		}
		var o map[string]json.RawMessage
		if !utf8.Valid(p) || json.Unmarshal(p, &o) != nil || o == nil {
			return brokenStream("事件正文格式无效")
		}
		switch h[":event-type"] {
		case "invalidStateEvent":
			// Only documented request-specific reasons can bypass account health.
			switch field(o, "reason") {
			case "CONTENT_LENGTH_EXCEEDS_THRESHOLD":
				return &provider.Error{Status: 400, Code: "context_length_exceeded", Message: "Kiro: prompt is too long，请压缩对话后继续"}
			case "INVALID_TASK_ASSIST_PLAN", "TOOL_CONFIG_MISSING":
				return &provider.Error{Status: 400, Code: "kiro_invalid_state", Message: "Kiro 拒绝当前请求的会话状态：" + field(o, "reason")}
			}
			return &provider.Error{Status: 502, Code: "kiro_invalid_state", Message: "Kiro 报告会话状态异常"}
		case "metadataEvent":
			turn.recognized = true
			var tokens map[string]json.RawMessage
			if raw := o["tokenUsage"]; len(raw) > 0 && json.Unmarshal(raw, &tokens) == nil {
				if receipt := tokenReceipt(tokens); receipt != nil {
					turn.usage = receipt
				}
			}
			finish, err := metadataFinish(o)
			if err != nil {
				return err
			}
			if finish != "" {
				if report.finish != "" && report.finish != finish {
					return brokenStream("结束原因冲突")
				}
				report.finish = finish
			}
		case "assistantResponseEvent", "codeEvent":
			turn.recognized = true
			fields := []string{"content"}
			if h[":event-type"] == "assistantResponseEvent" {
				if isFollowup(o["followupPrompt"]) {
					continue
				}
				fields = []string{"content", "refusal", "reasoning_content"}
			}
			delta := map[string]any{}
			for _, key := range fields {
				if b, ok := o[key]; ok {
					var s string
					if json.Unmarshal(b, &s) != nil {
						return brokenStream("助手内容格式无效")
					}
					delta[key] = s
					if s != "" {
						turn.hasOutput = true
					}
				}
			}
			if len(delta) > 0 && turn.hasOutput {
				if e = start(); e != nil {
					return e
				}
				if e = send(delta, nil); e != nil {
					return e
				}
			}
		case "reasoningContentEvent":
			turn.recognized = true
			for _, key := range []string{"text", "content", "reasoningText"} {
				if b, ok := o[key]; ok {
					var text string
					if string(b) == "null" || json.Unmarshal(b, &text) != nil {
						return brokenStream("思考内容格式无效")
					}
				}
			}
			text := field(o, "text", "content", "reasoningText")
			if text != "" {
				turn.hasOutput = true
				if e = start(); e != nil {
					return e
				}
				if e = send(map[string]string{"reasoning_content": text}, nil); e != nil {
					return e
				}
			}
		case "toolUseEvent":
			tid, name := field(o, "toolUseId", "tool_use_id"), field(o, "name")
			if tid == "" && o["toolUseId"] == nil && o["tool_use_id"] == nil && name == "" {
				for id, candidate := range tools {
					if candidate.stopped {
						continue
					}
					if tid != "" {
						return brokenStream("并行工具分片缺少调用 ID")
					}
					tid = id
				}
			} else if alias := field(o, "tool_use_id"); alias != "" && tid != alias {
				return brokenStream("工具调用 ID 冲突")
			}
			if tid == "" || len(tid) > 256 {
				return brokenStream("工具调用 ID 无效")
			}
			tool := tools[tid]
			fresh := tool == nil
			if fresh {
				if name == "" || len(name) > 256 || len(tools) >= 128 {
					return brokenStream("工具名称或数量无效")
				}
				tool = &streamTool{index: len(tools), name: name}
				tools[tid] = tool
			} else if tool.stopped || name != "" && name != tool.name {
				return brokenStream("工具调用顺序无效")
			}
			fragment := ""
			if b := o["input"]; len(b) > 0 {
				switch b[0] {
				case '{':
					if tool.hasInput {
						return brokenStream("工具参数对象与分片冲突")
					}
					fragment = string(b)
				case '"':
					if json.Unmarshal(b, &fragment) != nil {
						return brokenStream("工具参数分片格式无效")
					}
				default:
					return brokenStream("工具参数分片格式无效")
				}
				tool.hasInput = true
			}
			var stopped bool
			if b := o["stop"]; len(b) > 0 && (string(b) == "null" || json.Unmarshal(b, &stopped) != nil) {
				return brokenStream("工具结束标志无效")
			}
			if stopped && !tool.hasInput {
				fragment = "{}"
			}
			if tool.input.Len()+len(fragment) > 4<<20 || toolBytes+len(fragment) > 8<<20 {
				return brokenStream("工具参数超过限制")
			}
			toolBytes += len(fragment)
			tool.input.WriteString(fragment)
			fn := map[string]any{"arguments": fragment}
			call := map[string]any{"index": tool.index, "function": fn}
			if fresh {
				call["id"] = tid
				call["type"] = "function"
				fn["name"] = name
			}
			if stopped {
				var obj map[string]json.RawMessage
				if json.Unmarshal([]byte(tool.input.String()), &obj) != nil || obj == nil {
					return brokenStream("工具参数不完整")
				}
				tool.stopped = true
			}
			turn.hasOutput = true
			if e = start(); e != nil {
				return e
			}
			if e = send(map[string]any{"tool_calls": []any{call}}, nil); e != nil {
				return e
			}
		case "meteringEvent", "tokenUsageEvent":
			turn.recognized = true
			if receipt := tokenReceipt(o); receipt != nil {
				turn.usage = receipt
			}
		// Kiro's context percentage / credits are not token counts. Never fabricate
		// usage from these informational events or translate credits into USD.
		case "contextUsageEvent":
			turn.hasContext = true
			var pct *float64
			if json.Unmarshal(o["contextUsagePercentage"], &pct) == nil && pct != nil && *pct >= 0 && *pct <= 100 {
				report.contextPercent = pct
			}
		case "initial-response", "messageMetadataEvent":
			turn.recognized = true
		case "codeReferenceEvent", "followupPromptEvent", "citationEvent", "supplementaryWebLinksEvent":
			// Supplemental information alone cannot complete a generation.
		default:
			turn.unhandled = true
		}
	}
	finish, err := turn.conclude(report.finish, tools)
	if err != nil {
		return err
	}
	if !started {
		if err := start(); err != nil {
			return err
		}
	}
	usage := turn.usage
	if usage == nil {
		usage = report.contextEstimate()
	}
	if usage != nil {
		b, e := json.Marshal(map[string]any{"id": "chatcmpl-" + id, "object": "chat.completion.chunk", "created": created, "model": model, "choices": []any{}, "usage": usage})
		if e != nil {
			return e
		}
		if e = emit(b); e != nil {
			return e
		}
	}
	return send(map[string]any{}, finish)
}

func brokenStream(detail string) error {
	return &provider.Error{Status: 502, Code: "kiro_invalid_stream", Message: "Kiro 返回了无效或不完整的响应：" + detail}
}
