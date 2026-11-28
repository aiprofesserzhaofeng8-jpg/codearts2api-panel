// Derived from Wei-Shaw/sub2api, ba81c7fd758e425d67f856d601147ef0c5263d3f.
// Copyright Wei-Shaw and Sub2API contributors. LGPL-3.0; see LICENSE and COPYING.
package apicompat

import (
	"fmt"
	"strings"
)

type WebSearchResult struct{ URL, Title, Snippet, PageAge string }

// WebSearchMessage preserves Sub2API's server tool/result/text envelope.
// Token counts are compatibility values; search accounting stays with the caller.
func WebSearchMessage(id, toolID, model, query string, results []WebSearchResult) map[string]any {
	return map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": model,
		"content": []any{
			map[string]any{"type": "server_tool_use", "id": toolID, "name": "web_search", "input": map[string]string{"query": query}},
			map[string]any{"type": "web_search_tool_result", "tool_use_id": toolID, "content": buildSearchResultBlocks(results)},
			map[string]any{"type": "text", "text": buildTextSummary(query, results)},
		},
		"stop_reason": "end_turn", "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 0, "output_tokens": 0, "server_tool_use": map[string]int{"web_search_requests": 1}},
	}
}

// StreamWebSearchMessage adapts the upstream SSE sequence to a transport-free emitter.
func StreamWebSearchMessage(message map[string]any, emit func(string, any) error) error {
	start := map[string]any{}
	for k, v := range message {
		start[k] = v
	}
	start["content"] = []any{}
	start["stop_reason"] = nil
	start["usage"] = map[string]int{"input_tokens": 0, "output_tokens": 0}
	if err := emit("message_start", map[string]any{"type": "message_start", "message": start}); err != nil {
		return err
	}
	for i, raw := range message["content"].([]any) {
		block := raw.(map[string]any)
		if block["type"] == "text" {
			if err := emit("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]string{"type": "text", "text": ""}}); err != nil {
				return err
			}
			if err := emit("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "text_delta", "text": block["text"]}}); err != nil {
				return err
			}
		} else {
			if err := emit("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": block}); err != nil {
				return err
			}
		}
		if err := emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": i}); err != nil {
			return err
		}
	}
	if err := emit("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": message["usage"]}); err != nil {
		return err
	}
	return emit("message_stop", map[string]string{"type": "message_stop"})
}

func buildSearchResultBlocks(results []WebSearchResult) []map[string]string {
	blocks := make([]map[string]string, 0, len(results))
	for _, r := range results {
		block := map[string]string{
			"type":  "web_search_result",
			"url":   r.URL,
			"title": r.Title,
		}
		if r.Snippet != "" {
			block["page_content"] = r.Snippet
		}
		if r.PageAge != "" {
			block["page_age"] = r.PageAge
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func buildTextSummary(query string, results []WebSearchResult) string {
	if len(results) == 0 {
		return "No search results found for: " + query
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Here are the search results for \"%s\":\n\n", query)
	for i, r := range results {
		fmt.Fprintf(&sb, "%d. **%s**\n   %s\n   %s\n\n", i+1, r.Title, r.URL, r.Snippet)
	}
	return sb.String()
}
