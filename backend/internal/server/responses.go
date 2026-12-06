package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/apierr"
	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
	apicompat "codearts2api/internal/responsescompat"
)

// handleResponses retains the inbound request until account selection. Matching
// upstreams preserve Responses events; other transports use the Sub2API bridge.
func (s *Server) handleResponses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeErr(w, 405, "仅支持 POST（Responses WebSocket 暂不支持）", "invalid_request_error")
		return
	}
	r = beginInference(w, r, "responses")
	start := time.Now()
	var req apicompat.ResponsesRequest
	reject := func(status int, message, kind string, reason ...string) {
		s.recordRejectedInference(r, req.Model, req.Stream, start, status, message)
		writeErr(w, status, message, kind, reason...)
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	captureConsumerInput(r.Context(), len(body))
	if err != nil {
		status := 400
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = 413
		}
		reject(status, "读取请求体失败: "+err.Error(), "invalid_request_error")
		return
	}
	if err := rejectUnsupportedFiles(body); err != nil {
		status, reason, message := http.StatusBadRequest, "unsupported_file_input", err.Error()
		reject(status, message, "invalid_request_error", reason)
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		reject(400, "请求体解析失败: "+err.Error(), "invalid_request_error")
		return
	}
	requestedModel := req.Model
	// Keep the legacy Responses requirement unless a group default was explicitly
	// configured. Conversion validates a concrete model; routing still records the
	// original request and rechecks current permissions at admission.
	if strings.TrimSpace(req.Model) == "" {
		if scope, err := s.Store.AccessScope(groupKey(r.Context())); err == nil && scope.DefaultModel != "" {
			req.Model = scope.DefaultModel
		}
	}
	configureInference(r.Context(), start, req.Stream)
	if err := validateResponsesRequest(body, &req); err != nil {
		reject(400, err.Error(), "invalid_request_error")
		return
	}
	key := extractKey(r)
	scope := responsesCacheScope(key)
	s.responsesReasoning.recacheInput(scope, req.Input)
	settings := s.Store.Settings()
	model, err := s.resolveModelForRequest(r, settings, requestedModel)
	if err != nil {
		reject(apierr.From(err).Status, err.Error(), apierr.From(err).OpenAI, apierr.Reason(err))
		return
	}
	req.Model = model.ID
	if !settings.AllowCreditModels {
		reject(403, "当前已关闭允许计费模型", "invalid_request_error")
		return
	}
	tools, err := apicompat.EffectiveResponsesTools(&req)
	if err != nil {
		reject(400, err.Error(), "invalid_request_error")
		return
	}
	hostedSearch := false
	for _, tool := range tools {
		if tool.Type == "web_search" || tool.Type == "web_search_preview" {
			hostedSearch = true
			break
		}
	}
	if hostedSearch && model.Source == "mapping" {
		if err := mappedPlan(r.Context()).FilterResponsesSearch(); err != nil {
			reject(400, err.Error(), "invalid_request_error", apierr.Reason(err))
			return
		}
	}
	custom := apicompat.CustomToolNames(tools)
	functions := apicompat.FunctionToolNames(tools)
	namespaces := apicompat.NamespaceToolNames(tools)
	toolSearch := apicompat.HasToolSearchTool(tools)
	requirements, err := protocol.InspectRequirements(body, string(provider.ResponsesProtocol))
	if err == nil {
		err = mappedPlan(r.Context()).FilterRequirements(requirements)
	}
	if err != nil {
		reject(400, err.Error(), "invalid_request_error", apierr.Reason(err))
		return
	}
	upBody, err := rewriteModel(body, model.ID, req.Stream)
	if err != nil {
		reject(400, err.Error(), "invalid_request_error")
		return
	}
	r, upBody, err = s.prepareReasoning(r, model, upBody, provider.ResponsesProtocol)
	if err != nil {
		reject(apierr.From(err).Status, err.Error(), apierr.From(err).OpenAI, apierr.Reason(err))
		return
	}
	// The bridge uses the decoded request; keep its default in sync with upBody.
	if control := reasoningAdmission(r.Context()); control != nil && control.RequestedControl == "" && control.Intent.Effort != "" {
		if req.Reasoning == nil {
			req.Reasoning = &apicompat.ResponsesReasoning{}
		}
		req.Reasoning.Effort = control.Intent.Effort
	}
	r = r.WithContext(withRoutingModel(withRoutingSession(r, upBody), model.ID))
	timeout := settings.TotalTimeout()
	if req.Stream {
		var stop func()
		w, r, stop = streamingResponse(w, r, settings)
		defer stop()
	}

	promptLen := protocol.EstimatePromptLen(upBody)
	var flusher http.Flusher
	if req.Stream {
		var ok bool
		flusher, ok = w.(http.Flusher)
		if !ok {
			writeErr(w, 500, "服务端不支持流式响应", "server_error")
			return
		}
	}
	var started bool
	var state *apicompat.ChatCompletionsToResponsesStreamState
	var final *apicompat.ResponsesResponse
	var nativeFinal []byte
	outLen := 0
	writeEvents := func(events []apicompat.ResponsesStreamEvent) error {
		for _, event := range events {
			if event.Type == "response.output_item.done" && event.Item != nil {
				s.responsesReasoning.rememberOutput(scope, []apicompat.ResponsesOutput{*event.Item})
			}
			if event.Response != nil && event.Response.Status != "in_progress" {
				final = event.Response
				s.responsesReasoning.rememberOutput(scope, final.Output)
			}
			if !req.Stream {
				continue
			}
			wire, err := apicompat.ResponsesEventToSSE(event)
			if err != nil {
				return err
			}
			if !started {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("X-Accel-Buffering", "no")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(200)
				started = true
			}
			if _, err := io.WriteString(w, wire); err != nil {
				return err
			}
		}
		if req.Stream && started {
			flusher.Flush()
		}
		return nil
	}
	acct, err := s.withAccountRetry(r.Context(), timeout, func(ctx context.Context, acct *accounts.Account) error {
		state = apicompat.NewChatCompletionsToResponsesStreamState(model.ID)
		state.CustomTools, state.FunctionTools = custom, functions
		state.NamespaceTools, state.ToolSearchDeclared = namespaces, toolSearch
		final = nil
		nativeFinal = nil
		outLen = 0
		totalBytes := 0
		var prelude []byte
		emitNative := func(raw []byte) error {
			totalBytes += len(raw)
			if totalBytes > 32<<20 {
				return fmt.Errorf("upstream response exceeds 32 MiB")
			}
			outLen += nativeDeltaLen(raw)
			var event apicompat.ResponsesStreamEvent
			if err := json.Unmarshal(raw, &event); err != nil {
				return err
			}
			if event.Response != nil {
				state.ResponseID = event.Response.ID
				state.Created = event.Response.CreatedAt
			}
			state.SequenceNumber = event.SequenceNumber + 1
			if event.Response != nil && event.Response.Status != "in_progress" {
				final = event.Response
				nativeFinal = append(nativeFinal[:0], raw...)
			}
			if event.Type == "response.output_item.done" && event.Item != nil {
				s.responsesReasoning.rememberOutput(scope, []apicompat.ResponsesOutput{*event.Item})
			}
			if !req.Stream {
				return nil
			}
			if !started && (event.Type == "response.created" || event.Type == "response.in_progress") && len(prelude)+len(raw)+64 <= 64<<10 {
				prelude = fmt.Appendf(prelude, "event: %s\ndata: %s\n\n", event.Type, raw)
				return nil
			}
			if !started {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(200)
				started = true
				if len(prelude) > 0 {
					if _, err := w.Write(prelude); err != nil {
						return err
					}
					prelude = nil
				}
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, raw); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}
		// Grok's ordinary completions also accept terminal-only streams via its Chat bridge.
		if acct.ProviderID() != provider.Grok || hostedSearch {
			if handled, err := s.tryNative(ctx, acct, model, upBody, provider.ResponsesProtocol, emitNative); handled {
				return stopAfterOutput(err, started)
			}
		}
		if hostedSearch {
			return &provider.Error{Status: 400, Message: "此上游没有原生 Responses 网页搜索入口"}
		}
		chat, err := apicompat.ResponsesToChatCompletionsRequestWithOptions(&req, &apicompat.ResponsesToChatOptions{ReasoningContentByID: func(id string) string { return s.responsesReasoning.get(scope, id, time.Now()) }})
		if err != nil {
			return &provider.Error{Status: 400, Message: err.Error()}
		}
		if len(chat.Messages) == 0 {
			return &provider.Error{Status: 400, Message: "input 不能为空"}
		}
		chat.Model = model.ID
		chat.MaxTokens, chat.MaxCompletionTokens = chat.MaxCompletionTokens, nil
		chat.Stream = true
		chat.StreamOptions = &apicompat.ChatStreamOptions{IncludeUsage: true}
		chatBody, err := json.Marshal(chat)
		if err != nil {
			return err
		}
		err = s.streamOnce(ctx, acct, model, chatBody, func(raw []byte) error {
			totalBytes += len(raw)
			if totalBytes > 32<<20 {
				return fmt.Errorf("upstream response exceeds 32 MiB")
			}
			var chunk apicompat.ChatCompletionsChunk
			if err := json.Unmarshal(raw, &chunk); err != nil {
				return fmt.Errorf("invalid upstream Chat chunk: %w", err)
			}
			if len(chunk.Choices) == 0 && chunk.Usage == nil {
				return fmt.Errorf("upstream returned neither choices nor usage")
			}
			outLen += deltaLen(raw)
			return writeEvents(apicompat.ChatCompletionsChunkToResponsesEvents(&chunk, state))
		})
		if err == nil && state.FinishReason == "" {
			err = fmt.Errorf("upstream stream ended without finish_reason")
		}
		if err == nil {
			err = state.ValidateToolCallArguments()
		}
		if err == nil {
			err = writeEvents(apicompat.FinalizeChatCompletionsResponsesStream(state))
		}
		return stopAfterOutput(err, started)
	})
	if err != nil {
		e := apierr.From(err)
		s.record(r.Context(), key, acct, model.ID, req.Stream, e.Status, start, promptLen, outLen, err)
		if !started {
			writeAPIErr(w, errOpenAI, err)
			return
		}
		// Do not manufacture a successful terminal event or replay partial tool calls.
		failed := apicompat.ResponsesStreamEvent{Type: "response.failed", SequenceNumber: state.SequenceNumber,
			Response: &apicompat.ResponsesResponse{ID: state.ResponseID, Object: "response", CreatedAt: state.Created,
				Model: model.ID, Status: "failed", Output: []apicompat.ResponsesOutput{},
				Error: &apicompat.ResponsesError{Code: e.OpenAI, Message: err.Error()}},
		}
		_ = writeEvents([]apicompat.ResponsesStreamEvent{failed})
		return
	}
	if final == nil {
		writeErr(w, 502, "upstream returned no response", "upstream_error")
		return
	}
	s.responsesReasoning.rememberOutput(scope, final.Output)
	s.record(r.Context(), key, acct, model.ID, req.Stream, 200, start, promptLen, outLen, nil)
	if req.Stream {
		// Matches Sub2API's Chat fallback terminal sentinel.
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		flusher.Flush()
	} else {
		if len(nativeFinal) > 0 {
			var envelope map[string]json.RawMessage
			_ = json.Unmarshal(nativeFinal, &envelope)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write(envelope["response"])
		} else {
			writeJSON(w, 200, final)
		}
	}
}

func validateResponsesRequest(body []byte, req *apicompat.ResponsesRequest) error {
	input := strings.TrimSpace(string(req.Input))
	if input == "" || input == "null" || input == "[]" || input == `""` {
		return fmt.Errorf("input 不能为空")
	}

	if strings.TrimSpace(req.Model) == "" {
		return fmt.Errorf("model is required")
	}
	if req.PreviousResponseID != "" {
		return fmt.Errorf("previous_response_id is not supported by the Chat upstream; send the full conversation in input")
	}
	if req.Store != nil && *req.Store {
		return fmt.Errorf("store=true is not supported; use store=false and send history in input")
	}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens <= 0 {
		return fmt.Errorf("max_output_tokens must be positive")
	}
	var extra map[string]json.RawMessage
	if err := json.Unmarshal(body, &extra); err != nil {
		return err
	}
	for _, field := range []string{"background", "conversation", "context_management"} {
		v := strings.TrimSpace(string(extra[field]))
		if v != "" && v != "null" && v != "false" && v != "[]" {
			return fmt.Errorf("%s is not supported by the Chat upstream", field)
		}
	}
	tools, err := apicompat.EffectiveResponsesTools(req)
	if err != nil {
		return err
	}
	for _, tool := range tools {
		switch tool.Type {
		case "function", "custom", "namespace", "tool_search", "web_search", "web_search_preview":
		default:
			return fmt.Errorf("tool type %q is not supported by CodeArts; use client-executed function/custom tools", tool.Type)
		}
	}
	return nil
}
