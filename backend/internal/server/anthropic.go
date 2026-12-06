package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/apierr"
	"codearts2api/internal/codearts"
	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
	"codearts2api/internal/registry"
)

// Messages retains native envelopes until account selection. Compatible native
// transports preserve events; legacy transports use the existing Chat bridge.

// handleAnthropicMessages 是 POST /v1/messages 的入口。
func (s *Server) handleAnthropicMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAnthropicErr(w, http.StatusMethodNotAllowed, "invalid_request_error", "仅支持 POST")
		return
	}
	r = beginInference(w, r, "messages")
	start := time.Now()
	var req protocol.Request
	reject := func(status int, kind, message string, reason ...string) {
		s.recordRejectedInference(r, req.Model, req.Stream, start, status, message)
		writeAnthropicErr(w, status, kind, message, reason...)
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	captureConsumerInput(r.Context(), len(body))
	if err != nil {
		reject(http.StatusBadRequest, "invalid_request_error", "读取请求体失败: "+err.Error())
		return
	}
	if err := rejectUnsupportedFiles(body); err != nil {
		status, reason, message := http.StatusBadRequest, "unsupported_file_input", err.Error()
		reject(status, "invalid_request_error", message, reason)
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		reject(http.StatusBadRequest, "invalid_request_error", "请求体解析失败: "+err.Error())
		return
	}
	configureInference(r.Context(), start, req.Stream)
	if len(req.Messages) == 0 {
		reject(http.StatusBadRequest, "invalid_request_error", "messages 不能为空")
		return
	}

	settings := s.Store.Settings()
	model, err := s.resolveModelForRequest(r, settings, req.Model)
	if err != nil {
		reject(apierr.From(err).Status, apierr.From(err).Anthropic, err.Error(), apierr.Reason(err))
		return
	}
	req.Model = model.ID
	if !settings.AllowCreditModels {
		reject(http.StatusForbidden, "invalid_request_error",
			"模型 "+model.ID+" 会真实消耗积分，当前已在控制台关闭。如需使用请开启「允许计费模型」。")
		return
	}

	upBody, err := rewriteModel(body, model.ID, req.Stream)
	if err != nil {
		reject(400, "invalid_request_error", err.Error())
		return
	}
	r, upBody, err = s.prepareReasoning(r, model, upBody, provider.MessagesProtocol)
	if err != nil {
		reject(apierr.From(err).Status, apierr.From(err).Anthropic, err.Error(), apierr.Reason(err))
		return
	}
	key := extractKey(r)
	bridgeReq := messagesEffortRequest(r.Context(), req)
	if model.Source == "mapping" && protocol.RequiresNativeMessages(&bridgeReq) {
		if err := mappedPlan(r.Context()).FilterProvider(provider.Claude); err != nil {
			reject(400, "invalid_request_error", err.Error(), apierr.Reason(err))
			return
		}
	}
	requirements, err := protocol.InspectRequirements(body, string(provider.MessagesProtocol))
	if err == nil {
		err = mappedPlan(r.Context()).FilterRequirements(requirements)
	}
	if err != nil {
		reject(400, "invalid_request_error", err.Error(), apierr.Reason(err))
		return
	}
	if err := filterMappedMessages(r.Context(), len(bridgeReq.Thinking) > 0 && string(bridgeReq.Thinking) != "null"); err != nil {
		reject(400, "invalid_request_error", err.Error(), apierr.Reason(err))
		return
	}
	r = r.WithContext(withRoutingModel(withRoutingSession(r, upBody), model.ID))
	timeout := settings.TotalTimeout()
	if req.Stream {
		var stop func()
		w, r, stop = streamingResponse(w, r, settings)
		defer stop()
	}

	promptLen := protocol.EstimatePromptLen(upBody)

	if req.Stream {
		s.streamAnthropic(w, r, upBody, model, key, timeout, start, promptLen)
		return
	}
	s.blockingAnthropic(w, r, upBody, model, key, timeout, start, promptLen)
}

// blockingAnthropic 收集完整回复后按 Anthropic message 结构返回。
func (s *Server) blockingAnthropic(w http.ResponseWriter, r *http.Request, body []byte, model registry.Model, key string, timeout time.Duration, start time.Time, promptLen int) {
	var (
		out    protocol.Reply
		outLen int
	)
	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *accounts.Account) error {
		collector := &protocol.MessagesCollector{}
		if handled, err := s.tryNative(ctx, acct, model, body, provider.MessagesProtocol, collector.Consume); handled {
			if err != nil {
				return err
			}
			raw, err := collector.Result()
			if err != nil {
				return err
			}
			var payload map[string]any
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.UseNumber()
			if err = decoder.Decode(&payload); err != nil {
				return err
			}
			var message struct {
				Content []struct{ Text, Thinking string }
			}
			_ = json.Unmarshal(raw, &message)
			var text, thinking strings.Builder
			for _, block := range message.Content {
				text.WriteString(block.Text)
				thinking.WriteString(block.Thinking)
			}
			out = protocol.Reply{Payload: payload, Text: text.String(), Thinking: thinking.String()}
			return nil
		}
		chatBody, err := s.messagesChatBody(ctx, acct, model, body)
		if err != nil {
			return err
		}
		res, err := s.chatOnce(ctx, acct, model, chatBody)
		if err != nil {
			return err
		}
		out = protocol.FromOpenAI(res, model.ID)
		if out.Payload == nil {
			return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游回复或工具参数无效，未替换为空参数"}
		}
		return nil
	})
	if err != nil {
		e := apierr.From(err)
		s.record(r.Context(), key, acct, model.ID, false, e.Status, start, promptLen, 0, err)
		writeAPIErr(w, errAnthropic, err)
		return
	}

	outLen = len([]rune(out.Text)) + len([]rune(out.Thinking))
	s.record(r.Context(), key, acct, model.ID, false, http.StatusOK, start, promptLen, outLen, nil)
	writeJSON(w, http.StatusOK, out.Payload)
}

// streamAnthropic 把上游 OpenAI SSE 转换为 Anthropic SSE 事件流。
func (s *Server) streamAnthropic(w http.ResponseWriter, r *http.Request, body []byte, model registry.Model, key string, timeout time.Duration, start time.Time, promptLen int) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAnthropicErr(w, http.StatusInternalServerError, "api_error", "服务端不支持流式响应")
		return
	}

	msgID := "msg_" + codearts.RandomHex(12)
	var (
		started   bool
		outLen    int
		streamErr error
	)

	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *accounts.Account) error {
		if handled, err := s.tryNative(ctx, acct, model, body, provider.MessagesProtocol, func(raw []byte) error {
			outLen += nativeDeltaLen(raw)
			var event struct{ Type string }
			if err := json.Unmarshal(raw, &event); err != nil {
				return err
			}
			if !started {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(200)
				started = true
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, raw); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}); handled {
			return stopAfterOutput(err, started)
		}
		chatBody, err := s.messagesChatBody(ctx, acct, model, body)
		if err != nil {
			return err
		}
		st := newAnthropicStream(w, flusher, msgID, model.ID, promptLen)
		err = s.streamOnce(ctx, acct, model, chatBody, func(chunk []byte) error {
			if !started {
				h := w.Header()
				h.Set("Content-Type", "text/event-stream; charset=utf-8")
				h.Set("Cache-Control", "no-cache")
				h.Set("Connection", "keep-alive")
				h.Set("X-Accel-Buffering", "no")
				h.Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				started = true
				st.start()
			}
			n, err := st.consume(chunk)
			outLen += n
			return err
		})
		if err == nil {
			reason := ""
			switch requestFinish(ctx) {
			case "length":
				reason = "max_tokens"
			case "content_filter":
				reason = "refusal"
			}
			if u := currentAttemptUsage(ctx); u.Known {
				st.inTok = max(0, int(u.InputTokens-u.CachedTokens)-st.cacheWriteTok)
				st.outTok = int(u.OutputTokens)
				st.cachedTok = int(u.CachedTokens)
			}
			err = st.finish(reason)
		}
		return stopAfterOutput(err, started)
	})
	streamErr = err

	if !started {
		e := apierr.From(err)

		s.record(r.Context(), key, acct, model.ID, true, e.Status, start, promptLen, outLen, err)
		if err == nil {
			writeAnthropicErr(w, e.Status, e.Anthropic, "全部账号均不可用")
		} else {
			writeAPIErr(w, errAnthropic, err)
		}
		return
	}
	if streamErr != nil {
		writeSSE(w, flusher, "error", map[string]any{
			"type":  "error",
			"error": map[string]any{"type": apierr.From(streamErr).Anthropic, "message": streamErr.Error()},
		})
	}
	s.record(r.Context(), key, acct, model.ID, true, apierr.From(streamErr).Status, start, promptLen, outLen, streamErr)
}

// --- OpenAI SSE → Anthropic SSE ---

// anthropicStream 把上游 OpenAI SSE 分片转换为 Anthropic SSE 事件。
type anthropicStream struct {
	cachedTok     int
	cacheWriteTok int
	w             http.ResponseWriter
	flusher       http.Flusher
	msgID         string
	model         string
	inTok         int

	index     int
	kind      string // current text/thinking block; tool blocks have independent lifetimes
	tools     map[int]*anthropicToolBlock
	toolIDs   map[string]int
	toolOrder []*anthropicToolBlock
	outTok    int
	// sawToolUse 记录是否出现过工具调用，用于决定 stop_reason
	sawToolUse bool
}

type anthropicToolBlock struct {
	extraContent json.RawMessage
	index        int // downstream block index; -1 until ID and name are available
	id, name     string
	args         strings.Builder
	sent         int
}

func newAnthropicStream(w http.ResponseWriter, f http.Flusher, msgID, model string, promptLen int) *anthropicStream {
	return &anthropicStream{w: w, flusher: f, msgID: msgID, model: model, inTok: promptLen, index: -1}
}

// start 发送 message_start 事件。
func (a *anthropicStream) start() {
	a.send("message_start", map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id": a.msgID, "type": "message", "role": "assistant", "model": a.model,
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": a.inTok, "output_tokens": 0},
		},
	})
}

// openBlock 在需要时切换内容块。
func (a *anthropicStream) openBlock(kind string) {
	if a.kind == kind {
		return
	}
	a.closeBlock()
	a.index++
	a.kind = kind
	var block map[string]any
	switch kind {
	case "thinking":
		block = map[string]any{"type": "thinking", "thinking": ""}
	default:
		block = map[string]any{"type": "text", "text": ""}
	}
	a.send("content_block_start", map[string]any{
		"type": "content_block_start", "index": a.index, "content_block": block,
	})
}

func (a *anthropicStream) closeBlock() {
	if a.kind != "" {
		a.send("content_block_stop", map[string]any{"type": "content_block_stop", "index": a.index})
		a.kind = ""
	}
}

// Keep each tool block open until finish: upstream argument fragments may
// alternate between tools even after a different tool or text block starts.
func (a *anthropicStream) flushTool(tool *anthropicToolBlock) {
	if tool.index < 0 {
		a.closeBlock()
		a.index++
		tool.index = a.index
		a.send("content_block_start", map[string]any{
			"type": "content_block_start", "index": tool.index,
			"content_block": tool.contentBlock(),
		})
	}
	if tool.sent < tool.args.Len() {
		a.send("content_block_delta", map[string]any{
			"type": "content_block_delta", "index": tool.index,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": tool.args.String()[tool.sent:]},
		})
		tool.sent = tool.args.Len()
	}
}

func (tool *anthropicToolBlock) contentBlock() map[string]any {
	block := map[string]any{"type": "tool_use", "id": tool.id, "name": tool.name, "input": map[string]any{}}
	if len(tool.extraContent) > 0 {
		block["extra_content"] = tool.extraContent
	}
	return block
}

func (a *anthropicStream) consumeTool(index int, id, name, args string, metadata ...json.RawMessage) error {
	if index < 0 {
		return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游工具索引无效"}
	}
	if a.tools == nil {
		a.tools = make(map[int]*anthropicToolBlock)
		a.toolIDs = make(map[string]int)
	}
	tool := a.tools[index]
	if tool == nil {
		tool = &anthropicToolBlock{index: -1}
		a.tools[index] = tool
		a.toolOrder = append(a.toolOrder, tool)
	}
	if id != "" {
		if owner, ok := a.toolIDs[id]; ok && owner != index || tool.id != "" && tool.id != id {
			return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游工具调用 ID 冲突"}
		}
		tool.id, a.toolIDs[id] = id, index
	}
	if name != "" {
		if tool.name != "" && tool.name != name {
			return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游工具名称发生变化"}
		}
		tool.name = name
	}
	if len(metadata) > 0 && len(metadata[0]) > 0 && string(metadata[0]) != "null" {
		if tool.index >= 0 && string(tool.extraContent) != string(metadata[0]) {
			return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游在工具开始后改变元数据，无法完整转换"}
		}
		tool.extraContent = append(json.RawMessage(nil), metadata[0]...)
	}
	tool.args.WriteString(args)
	a.sawToolUse = true
	if tool.id != "" && tool.name != "" {
		a.flushTool(tool)
	}
	return nil
}

func (a *anthropicStream) textDelta(text string) int {
	if text == "" {
		return 0
	}
	a.openBlock("text")
	n := len([]rune(text))
	a.outTok += n
	a.send("content_block_delta", map[string]any{
		"type": "content_block_delta", "index": a.index,
		"delta": map[string]any{"type": "text_delta", "text": text},
	})
	return n
}

// consume 处理一个上游分片，返回新增的输出字符数。
func (a *anthropicStream) consume(chunk []byte) (int, error) {
	var c struct {
		Usage struct {
			PromptDetails struct {
				Creation *int `json:"cache_creation_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
		Choices []struct {
			Delta struct {
				Content            string            `json:"content"`
				ReasoningContent   string            `json:"reasoning_content"`
				ReasoningSignature string            `json:"reasoning_signature"`
				NativeThinking     []json.RawMessage `json:"anthropic_thinking_blocks"`
				ReasoningDetails   []json.RawMessage `json:"reasoning_details"`
				Refusal            string            `json:"refusal"`
				ToolCalls          []struct {
					ExtraContent json.RawMessage `json:"extra_content"`
					Index        int             `json:"index"`
					ID           string          `json:"id"`
					Function     struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(chunk, &c); err != nil {
		return 0, nil
	}
	if c.Usage.PromptDetails.Creation != nil {
		a.cacheWriteTok = max(0, *c.Usage.PromptDetails.Creation)
	}
	n := 0
	for _, ch := range c.Choices {
		if len(ch.Delta.ReasoningDetails) > 0 {
			a.closeBlock()
			a.index++
			a.send("content_block_start", map[string]any{"type": "content_block_start", "index": a.index, "content_block": map[string]any{"type": "thinking", "thinking": "", "reasoning_details": ch.Delta.ReasoningDetails}})
			a.send("content_block_stop", map[string]any{"type": "content_block_stop", "index": a.index})
		}
		if ch.Delta.ReasoningContent != "" {
			a.openBlock("thinking")
			n += len([]rune(ch.Delta.ReasoningContent))
			a.outTok += len([]rune(ch.Delta.ReasoningContent))
			a.send("content_block_delta", map[string]any{
				"type": "content_block_delta", "index": a.index,
				"delta": map[string]any{"type": "thinking_delta", "thinking": ch.Delta.ReasoningContent},
			})
		}
		if ch.Delta.ReasoningSignature != "" {
			a.openBlock("thinking")
			a.send("content_block_delta", map[string]any{"type": "content_block_delta", "index": a.index, "delta": map[string]string{"type": "signature_delta", "signature": ch.Delta.ReasoningSignature}})
		}
		for _, raw := range ch.Delta.NativeThinking {
			var block map[string]any
			if json.Unmarshal(raw, &block) != nil {
				return n, fmt.Errorf("原生思考块无效")
			}
			if block["type"] == "redacted_thinking" {
				a.closeBlock()
				a.index++
				a.send("content_block_start", map[string]any{"type": "content_block_start", "index": a.index, "content_block": block})
				a.send("content_block_stop", map[string]any{"type": "content_block_stop", "index": a.index})
			} else {
				a.closeBlock()
			}
		}
		n += a.textDelta(ch.Delta.Content)
		n += a.textDelta(ch.Delta.Refusal)
		for _, tc := range ch.Delta.ToolCalls {
			if err := a.consumeTool(tc.Index, tc.ID, tc.Function.Name, tc.Function.Arguments, tc.ExtraContent); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// finish 发送收尾事件。stopReason 为空时按是否出现工具调用自动判定。
func (a *anthropicStream) finish(stopReason string) error {
	// Validate only at completion, never per fragment. Preserve legitimate
	// max_tokens truncation rather than turning partial arguments into success.
	for _, tool := range a.toolOrder {
		if stopReason != "max_tokens" && (tool.name == "" || tool.args.Len() > 0 && !json.Valid([]byte(tool.args.String()))) {
			return &codearts.UpstreamError{Status: http.StatusBadGateway, Message: "上游工具调用未完整结束：名称缺失或参数不是有效 JSON"}
		}
	}
	for _, tool := range a.toolOrder {
		if tool.id == "" {
			tool.id = "call_" + codearts.RandomHex(12)
		}
		a.flushTool(tool)
	}
	if stopReason == "" {
		if a.sawToolUse {
			stopReason = "tool_use"
		} else {
			stopReason = "end_turn"
		}
	}
	a.closeBlock()
	for _, tool := range a.toolOrder {
		a.send("content_block_stop", map[string]any{"type": "content_block_stop", "index": tool.index})
	}
	usage := map[string]any{"input_tokens": a.inTok, "cache_read_input_tokens": a.cachedTok, "output_tokens": a.outTok}
	if a.cacheWriteTok > 0 {
		usage["cache_creation_input_tokens"] = a.cacheWriteTok
	}
	a.send("message_delta", map[string]any{
		"type":  "message_delta",
		"delta": map[string]any{"stop_reason": stopReason, "stop_sequence": nil},
		"usage": usage,
	})
	a.send("message_stop", map[string]any{"type": "message_stop"})
	return nil
}

func (a *anthropicStream) send(event string, payload map[string]any) {
	writeSSE(a.w, a.flusher, event, payload)
}

// writeSSE 输出一个 Anthropic SSE 事件。
func writeSSE(w http.ResponseWriter, f http.Flusher, event string, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
	f.Flush()
}

// writeAnthropicErr 按 Anthropic 的错误结构返回。
func writeAnthropicErr(w http.ResponseWriter, code int, typ, msg string, reason ...string) {
	err := map[string]any{"type": typ, "message": msg}
	if len(reason) > 0 && reason[0] != "" {
		err["reason"], err["code"] = reason[0], code
	}
	writeJSON(w, code, map[string]any{
		"type":  "error",
		"error": err,
	})
}

func (s *Server) messagesChatBody(ctx context.Context, acct *accounts.Account, model registry.Model, body []byte) ([]byte, error) {
	var req protocol.Request
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	bridgeReq := messagesEffortRequest(ctx, req)
	convert := protocol.ToOpenAI
	if acct.ProviderID() == provider.Claude {
		convert = protocol.ToOpenAINativeMessages
	}
	up, err := convert(&bridgeReq, model.ID)
	if err != nil {
		return nil, &provider.Error{Status: 400, Message: err.Error()}
	}
	if acct.ProviderID() == provider.Trae && up["thinking"] != nil {
		return nil, &provider.Error{Status: 400, Message: "当前网关暂不支持 Trae 的 Messages 思考控制映射，请省略 thinking 参数"}
	}
	if control := reasoningAdmission(ctx); control != nil && control.Intent.Effort != "" {
		up["reasoning_effort"] = control.Intent.Effort
	}
	return json.Marshal(up)
}

// Admission has already checked the exact source and policy. Strip only the
// controls represented by that effort; native signed history remains intact.
func messagesEffortRequest(ctx context.Context, req protocol.Request) protocol.Request {
	control := reasoningAdmission(ctx)
	if control == nil || control.Intent.Effort == "" {
		return req
	}
	var output map[string]json.RawMessage
	if json.Unmarshal(req.OutputConfig, &output) == nil {
		delete(output, "effort")
		req.OutputConfig = nil
		if len(output) > 0 {
			req.OutputConfig, _ = json.Marshal(output)
		}
	}
	if control.Intent.Thinking == "adaptive" {
		req.Thinking = nil
	}
	return req
}
