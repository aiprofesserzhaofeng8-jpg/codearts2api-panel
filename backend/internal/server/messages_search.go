package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"codearts2api/internal/catalog"
	"codearts2api/internal/protocol"
	"codearts2api/internal/provider"
	apicompat "codearts2api/internal/responsescompat"
	"codearts2api/internal/storage"
)

// Dispatch before reserving a model budget: external search owns its reservation.
// Ordinary function tools, including WebSearch, continue through the normal handler.
func (s *Server) handleMessagesEndpoint(w http.ResponseWriter, r *http.Request) {
	ordinary := s.withKeyBudget(errAnthropic, s.handleAnthropicMessages)
	if r.Method != http.MethodPost {
		ordinary(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		writeAnthropicErr(w, 413, "invalid_request_error", "读取请求体失败")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var req struct {
		Model  string
		Stream bool
		Tools  []map[string]json.RawMessage
	}
	if json.Unmarshal(body, &req) != nil {
		ordinary(w, r)
		return
	}
	hosted := false
	for _, tool := range req.Tools {
		var typ string
		_ = json.Unmarshal(tool["type"], &typ)
		hosted = hosted || strings.HasPrefix(typ, "web_search")
	}
	if !hosted {
		ordinary(w, r)
		return
	}
	model, plan, err := s.Routing.Resolve(groupKey(r.Context()), s.Store.Settings(), req.Model)
	if err != nil {
		writeAPIErr(w, errAnthropic, err)
		return
	}
	// Preserve the native protocol implementations. Only Chat-only adapters need emulation.
	native := func(m provider.Model) bool {
		if s.Providers == nil {
			return false
		}
		a, ok := s.Providers.Get(catalog.ModelProvider(m))
		if !ok {
			return false
		}
		_, ok = a.(provider.NativeStreaming)
		return ok
	}
	if plan != nil {
		for _, id := range plan.IDs {
			if native(plan.Models[id]) {
				ordinary(w, r)
				return
			}
		}
	} else if native(model) {
		ordinary(w, r)
		return
	}
	reject := func(message string) {
		writeAnthropicErr(w, 400, "invalid_request_error", message, "unsupported_search_control")
	}
	if len(req.Tools) != 1 {
		reject("当前兼容搜索仅支持单独声明 web_search 的请求")
		return
	}
	tool := req.Tools[0]
	var typ, name string
	_ = json.Unmarshal(tool["type"], &typ)
	_ = json.Unmarshal(tool["name"], &name)
	if typ != "web_search_20250305" || name != "web_search" {
		reject("当前兼容搜索支持 web_search_20250305 / web_search")
		return
	}
	for k := range tool {
		if k != "type" && k != "name" && k != "max_uses" {
			reject("当前搜索服务不支持搜索选项：" + k)
			return
		}
	}
	if raw, ok := tool["max_uses"]; ok {
		var n int
		if json.Unmarshal(raw, &n) != nil || n < 1 {
			reject("max_uses 须为正整数")
			return
		}
	}
	var search protocol.SearchMessagesRequest
	if json.Unmarshal(body, &search) != nil {
		reject("搜索请求格式无效")
		return
	}
	// This is a standalone search request, not a conversation/tool execution loop.
	if len(search.Messages) == 0 || search.Messages[len(search.Messages)-1].Role != "user" {
		reject("搜索请求最后一条消息须为 user")
		return
	}
	// Validate the final query instead of falling back to an older user turn.
	last := search.Messages[len(search.Messages)-1]
	var text string
	if json.Unmarshal(last.Content, &text) != nil {
		var blocks []struct {
			Type string
			Text string
		}
		if json.Unmarshal(last.Content, &blocks) != nil {
			reject("搜索消息须为文本")
			return
		}
		for _, b := range blocks {
			if b.Type != "text" {
				reject("独立搜索请求只支持文本内容")
				return
			}
		}
	}
	search.Messages = search.Messages[len(search.Messages)-1:]
	query := protocol.SearchQuery(search)
	if utf8.RuneCountInString(query) < 2 || utf8.RuneCountInString(query) > 4096 {
		reject("搜索词须为 2–4096 个字符")
		return
	}
	if req.Stream {
		if _, ok := w.(http.Flusher); !ok {
			writeAnthropicErr(w, 500, "api_error", "服务端不支持流式响应")
			return
		}
	}
	s.serveExternalSearch(w, r, query, 5, "", errAnthropic, func(id string, _ storage.SearchService, out *provider.SearchOutcome) {
		results := make([]apicompat.WebSearchResult, 0, len(out.Results))
		for _, v := range out.Results {
			results = append(results, apicompat.WebSearchResult{URL: v.URL, Title: v.Title, Snippet: v.Snippet})
		}
		msg := apicompat.WebSearchMessage("msg_ws_"+id, "srvtoolu_ws_"+id, req.Model, query, results)
		w.Header().Set("X-Request-ID", id)
		if !req.Stream {
			writeJSON(w, 200, msg)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		// Abort on the first write error; the search has already been recorded once.
		_ = apicompat.StreamWebSearchMessage(msg, func(event string, value any) error {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw); err != nil {
				return err
			}
			w.(http.Flusher).Flush()
			return nil
		})
	})
}
