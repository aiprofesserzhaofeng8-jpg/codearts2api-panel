package raccoon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

func parseIntAny(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int(n)
		}
	case string:
		s := strings.TrimSpace(x)
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int(f)
		}
	}
	return 0
}

func parseFloatAny(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f, true
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func declaredThinkingLevels(params map[string]any) []string {
	if params == nil {
		return nil
	}
	rt, ok := params["raccoon_thinking"].(map[string]any)
	if !ok || rt == nil {
		return nil
	}
	var levels []string
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" || len(s) > 64 || strings.ContainsAny(s, "\r\n\x00,") {
			return
		}
		if strings.EqualFold(s, "off") || strings.EqualFold(s, "disabled") || strings.EqualFold(s, "none") {
			return
		}
		if !slices.Contains(levels, s) {
			levels = append(levels, s)
		}
	}
	for _, key := range []string{"levels", "options", "supported_levels", "choices"} {
		arr, ok := rt[key].([]any)
		if !ok {
			continue
		}
		for _, item := range arr {
			switch v := item.(type) {
			case string:
				add(v)
			case map[string]any:
				for _, k := range []string{"value", "level", "id", "key"} {
					if sv, ok := v[k].(string); ok {
						add(sv)
						break
					}
				}
			}
		}
	}
	return levels
}

func modelReasoningFromParams(params map[string]any, checkedAt string) *provider.ReasoningCapability {
	levels := declaredThinkingLevels(params)
	if len(levels) == 0 {
		return nil
	}
	return &provider.ReasoningCapability{
		Output: "unknown",
		Controls: map[provider.Protocol]provider.ReasoningControl{
			provider.ChatProtocol: {
				Status:       "declared",
				EffortLevels: levels,
				Disable:      "unknown",
				Adaptive:     "unknown",
				Evidence: provider.ReasoningEvidence{
					Kind:      "upstream_declared",
					Reference: provider.RaccoonThinkingLevelsRef,
					CheckedAt: checkedAt,
				},
			},
		},
	}
}

func (c *Client) Models(ctx context.Context, raw json.RawMessage) ([]provider.Model, error) {
	norm, _, err := c.Normalize(raw)
	if err != nil {
		return nil, err
	}
	var cred Credentials
	if err := json.Unmarshal(norm, &cred); err != nil {
		return nil, err
	}

	u := c.originBase() + LLMPrefix + CatalogPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.effectiveUA())
	c.applyDesktopHeaders(req.Header, ensureDeviceID(&cred))

	resp, err := egress.Do(c.HTTP, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, provider.NewTransportError(ProviderName, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, &provider.Error{
			Status:       resp.StatusCode,
			AccountFault: true,
			Message:      "商汤小浣熊登录态已失效，无法读取模型目录",
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, providerhttp.Failure(ProviderName, resp.StatusCode)
	}

	checkedAt := time.Now().UTC().Format(time.DateOnly)
	models, err := parseModelCatalog(body, checkedAt)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, providerhttp.Broken(ProviderName)
	}
	return models, nil
}

func parseModelCatalog(body []byte, checkedAt string) ([]provider.Model, error) {
	var env struct {
		Code int `json:"code"`
		Data struct {
			DefaultModel string `json:"default_model"`
			Categories   []struct {
				Type   string           `json:"type"`
				Models []map[string]any `json:"models"`
			} `json:"categories"`
			Models []map[string]any `json:"models"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, providerhttp.Broken(ProviderName)
	}

	var rawItems []map[string]any
	for _, cat := range env.Data.Categories {
		rawItems = append(rawItems, cat.Models...)
	}
	rawItems = append(rawItems, env.Data.Models...)

	seen := map[string]bool{}
	out := make([]provider.Model, 0, len(rawItems))

	for _, item := range rawItems {
		id := strings.TrimSpace(stringAny(item["model"]))
		if id == "" {
			id = strings.TrimSpace(stringAny(item["id"]))
		}
		if id == "" {
			id = strings.TrimSpace(stringAny(item["name"]))
		}
		if id == "" || seen[id] || !providerhttp.ModelID(id) {
			continue
		}
		seen[id] = true

		params, _ := item["params"].(map[string]any)
		displayName := strings.TrimSpace(stringAny(item["display_name"]))
		if displayName == "" {
			displayName = strings.TrimSpace(stringAny(item["title"]))
		}
		if displayName == "" {
			displayName = strings.TrimSpace(stringAny(item["name"]))
		}
		if displayName == "" {
			displayName = id
		}

		ctxWin := parseIntAny(item["context_window"])
		if ctxWin <= 0 && params != nil {
			ctxWin = parseIntAny(params["context_window"])
		}
		if ctxWin < 0 {
			ctxWin = 0
		}

		maxOut := parseIntAny(item["max_tokens"])
		if maxOut <= 0 {
			maxOut = parseIntAny(item["max_output_tokens"])
		}
		if maxOut <= 0 && params != nil {
			maxOut = parseIntAny(params["max_tokens"])
		}
		if maxOut <= 0 && params != nil {
			maxOut = parseIntAny(params["max_output_tokens"])
		}
		if maxOut < 0 {
			maxOut = 0
		}

		imageInput := declaredImageInput(item, params)
		toolCalling := declaredToolCalling(item, params)
		reasoning := modelReasoningFromParams(params, checkedAt)

		credit := ""
		billingStatus := strings.ToLower(strings.TrimSpace(stringAny(item["billing_status"])))
		if effRate, ok := parseFloatAny(item["billing_effective_multiplier"]); ok && effRate >= 0 {
			if billingStatus == "limited_free" || effRate == 0 {
				credit = "x0"
			} else {
				credit = fmt.Sprintf("x%g", effRate)
			}
		} else if rate, ok := parseFloatAny(item["billing_multiplier"]); ok && rate >= 0 {
			credit = fmt.Sprintf("x%g", rate)
		}

		out = append(out, provider.Model{
			ID:          id,
			Name:        displayName,
			Provider:    ProviderID,
			Scope:       "cn",
			UpstreamID:  id,
			Context:     ctxWin,
			MaxOutput:   maxOut,
			Desc:        strings.TrimSpace(stringAny(item["description"])),
			Source:      "upstream",
			Credit:      credit,
			StreamOnly:  true,
			ImageInput:  imageInput,
			ToolCalling: toolCalling,
			Reasoning:   reasoning,
		})
	}

	// Include default_model when declared by upstream, without fabricating limits or capabilities.
	if defID := strings.TrimSpace(env.Data.DefaultModel); defID != "" && !seen[defID] && providerhttp.ModelID(defID) {
		seen[defID] = true
		out = append(out, provider.Model{
			ID:         defID,
			Name:       defID,
			Provider:   ProviderID,
			Scope:      "cn",
			UpstreamID: defID,
			Source:     "upstream",
			StreamOnly: true,
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func stringAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolCapability(b bool) string {
	if b {
		return "supported"
	}
	return "unsupported"
}

func hasImageModality(raw any) bool {
	mods, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, m := range mods {
		if strings.EqualFold(strings.TrimSpace(stringAny(m)), "image") {
			return true
		}
	}
	return false
}

// declaredImageInput reads only structured boolean/modality fields from /model_catalog.
// Missing fields remain "" (unknown); tags and model names are never inspected.
func declaredImageInput(item, params map[string]any) string {
	for _, key := range []string{"support_image", "vision"} {
		if b, ok := item[key].(bool); ok {
			return boolCapability(b)
		}
	}
	if params != nil {
		for _, key := range []string{"support_image", "vision"} {
			if b, ok := params[key].(bool); ok {
				return boolCapability(b)
			}
		}
		if hasImageModality(params["input_modalities"]) || hasImageModality(params["modalities"]) {
			return "supported"
		}
	}
	if hasImageModality(item["input_modalities"]) || hasImageModality(item["modalities"]) {
		return "supported"
	}
	return ""
}

// declaredToolCalling reads only explicit structured boolean fields from /model_catalog.
// Missing fields remain "" (unknown) rather than assuming support.
func declaredToolCalling(item, params map[string]any) string {
	keys := []string{"support_tool", "support_tools", "support_function_call", "tool_calling", "function_calling"}
	for _, key := range keys {
		if b, ok := item[key].(bool); ok {
			return boolCapability(b)
		}
	}
	if params != nil {
		for _, key := range keys {
			if b, ok := params[key].(bool); ok {
				return boolCapability(b)
			}
		}
	}
	return ""
}
