package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"codearts2api/internal/catalog"
	"codearts2api/internal/provider"
)

// Use the same group-visible snapshot and export eligibility as GET /v1/models.
func serveCodexCatalog(w http.ResponseWriter, r *http.Request, entries []catalog.ClientModel) {
	models := make([]map[string]any, 0, len(entries))
	skipped := []map[string]string{}
	for _, entry := range entries {
		if entry.Policy == nil || !entry.Compatibility.Exportable || entry.Policy.ContextWindow <= 0 {
			skipped = append(skipped, map[string]string{"model": entry.Model.ID, "reason": "缺少客户端参数或不适合对话客户端"})
			continue
		}
		models = append(models, codexModel(entry))
	}
	body, err := json.Marshal(map[string]any{"models": models, "codearts_skipped": skipped})
	if err != nil {
		writeErr(w, 500, "无法生成 Codex 模型目录", "server_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", fmt.Sprintf("\"%x\"", sha256.Sum256(body)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func codexModel(entry catalog.ClientModel) map[string]any {
	m, p := entry.Model, entry.Policy
	var levels []string
	if cap := clientReasoningCapability(m); p.ReasoningPolicy.Mode == "validated" && cap != nil {
		if c := cap.Controls[provider.ResponsesProtocol]; c.Status == "supported" {
			levels = c.EffortLevels
		}
	}
	options := make([]map[string]string, 0, len(levels))
	for _, level := range levels {
		options = append(options, map[string]string{"effort": level, "description": "使用网关 " + level + " 档位"})
	}
	var defaultLevel *string
	summary := "none"
	if len(levels) > 0 {
		level := p.ReasoningPolicy.DefaultEffort
		if !slices.Contains(levels, level) {
			level = levels[0]
			if slices.Contains(levels, "medium") {
				level = "medium"
			}
		}
		defaultLevel = &level
		summary = "auto"
	}
	input := m.InputModalities()
	if len(input) == 0 {
		input = []string{"text"}
	}
	priority := 1
	if m.ID == "kimi-k3" {
		priority = 0
	}
	return map[string]any{
		"slug": m.ID, "display_name": m.ID, "description": "", "visibility": "list", "supported_in_api": true, "priority": priority,
		"context_window": p.ContextWindow, "max_context_window": p.ContextWindow,
		"auto_compact_token_limit": min(p.TriggerTokens, p.ContextWindow*95/100), "effective_context_window_percent": 95,
		"base_instructions": "You are a coding assistant. Follow the user's instructions and the workspace guidance.",
		"shell_type":        "unified_exec", "apply_patch_tool_type": "freeform", "input_modalities": input,
		"truncation_policy": map[string]any{"mode": "bytes", "limit": 10000}, "experimental_supported_tools": []string{},
		"supports_search_tool": true, "support_verbosity": false, "default_reasoning_level": defaultLevel,
		"supported_reasoning_levels": options, "supports_reasoning_summaries": len(levels) > 0,
		"supports_reasoning_summary_parameter": len(levels) > 0, "default_reasoning_summary": summary,
	}
}
