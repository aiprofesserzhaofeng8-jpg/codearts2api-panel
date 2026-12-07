package raccoon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"codearts2api/internal/egress"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
)

type fallbackModelDef struct {
	Name      string
	Context   int
	MaxOutput int
	Images    bool
	Rate      float64
	Free      bool
}

var FallbackModels = map[string]fallbackModelDef{
	"raccoon-090dd3":              {Name: "Raccoon-Work", Context: 1000000, MaxOutput: 100000, Images: true, Rate: 1},
	"raccoon-19b265":              {Name: "Raccoon-Work-260817-A", Context: 1000000, MaxOutput: 100000, Images: false, Rate: 1},
	"raccoon-405a1c":              {Name: "Raccoon-Work-260817-B", Context: 1000000, MaxOutput: 100000, Images: false, Rate: 1},
	"raccoon-chat-ml-5-5":         {Name: "Raccoon Chat (默认)", Context: 180000, MaxOutput: 80000, Images: false, Rate: 1},
	"sn-sensenova-6-8-flash":      {Name: "SenseNova-6.8-Flash", Context: 256000, MaxOutput: 63999, Images: true, Rate: 0, Free: true},
	"sn-sensenova-6-8-flash-lite": {Name: "SenseNova-6.8-Flash-Lite", Context: 256000, MaxOutput: 63999, Images: true, Rate: 0, Free: true},
	"sn-qwen4-max":                {Name: "Qwen4-Max", Context: 256000, MaxOutput: 64000, Images: true, Rate: 1},
	"sn-glm-5-3":                  {Name: "GLM-5.3", Context: 1000000, MaxOutput: 100000, Images: true, Rate: 0.75},
	"sn-glm-5-3-flash":            {Name: "GLM-5.3-Flash", Context: 1000000, MaxOutput: 100000, Images: false, Rate: 0.2},
	"sn-kimi-k3-1-pro":            {Name: "Kimi-K3.1-Pro", Context: 1000000, MaxOutput: 100000, Images: true, Rate: 1},
	"sn-deepseek-v4-1-flash-1017": {Name: "DeepSeek-V4.1-Flash-1017", Context: 1000000, MaxOutput: 100000, Images: false, Rate: 0.25},
}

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

func parseLevelNumber(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(s, "level_") {
		if n, err := strconv.Atoi(strings.TrimPrefix(s, "level_")); err == nil && n >= 1 && n <= 5 {
			return n
		}
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= 5 {
		return n
	}
	return 0
}

func parseThinkingSpec(raw map[string]any) (ThinkingSpec, bool) {
	if raw == nil {
		return ThinkingSpec{}, false
	}
	rt, ok := raw["raccoon_thinking"].(map[string]any)
	if !ok || rt == nil {
		return ThinkingSpec{}, false
	}
	var spec ThinkingSpec
	if b, ok := rt["can_disable"].(bool); ok {
		spec.CanDisable = b
	}
	if def, ok := rt["default"].(string); ok {
		if strings.EqualFold(strings.TrimSpace(def), "off") || strings.EqualFold(strings.TrimSpace(def), "disabled") {
			spec.DefaultOff = true
			spec.CanDisable = true
		}
	}
	seen := map[int]bool{}
	addLevel := func(val any) {
		switch v := val.(type) {
		case string:
			if n := parseLevelNumber(v); n > 0 && !seen[n] {
				seen[n] = true
				spec.Levels = append(spec.Levels, n)
			} else if strings.EqualFold(strings.TrimSpace(v), "off") {
				spec.CanDisable = true
			}
		case map[string]any:
			for _, k := range []string{"value", "level", "id", "key"} {
				if sv, ok := v[k].(string); ok {
					if n := parseLevelNumber(sv); n > 0 && !seen[n] {
						seen[n] = true
						spec.Levels = append(spec.Levels, n)
					} else if strings.EqualFold(strings.TrimSpace(sv), "off") {
						spec.CanDisable = true
					}
					break
				}
			}
		}
	}
	for _, key := range []string{"levels", "options", "supported_levels", "choices"} {
		if arr, ok := rt[key].([]any); ok {
			for _, item := range arr {
				addLevel(item)
			}
		}
	}
	sort.Ints(spec.Levels)
	return spec, len(spec.Levels) > 0 || spec.CanDisable
}

// mapEffortToLevel maps an OpenAI reasoning_effort value to the nearest
// supported raccoon_thinking_level (rounding up, capping at highest available).
// Returns ("", false) when thinking should be omitted (e.g. "off"/"none").
func mapEffortToLevel(effort string, spec ThinkingSpec) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(effort))
	if e == "" || e == "off" || e == "none" || e == "disabled" {
		return "", false
	}
	target := 0
	switch e {
	case "minimal":
		target = 1
	case "low":
		target = 2
	case "medium":
		target = 3
	case "high":
		target = 4
	case "max", "xhigh":
		target = 5
	default:
		if n := parseLevelNumber(e); n > 0 {
			target = n
		} else {
			return "", false
		}
	}
	if len(spec.Levels) == 0 {
		return fmt.Sprintf("level_%d", target), true
	}
	for _, lvl := range spec.Levels {
		if lvl >= target {
			return fmt.Sprintf("level_%d", lvl), true
		}
	}
	return fmt.Sprintf("level_%d", spec.Levels[len(spec.Levels)-1]), true
}

func (c *Client) thinkingSpecFor(modelID string) (ThinkingSpec, bool) {
	c.thinkingMu.RLock()
	defer c.thinkingMu.RUnlock()
	s, ok := c.thinkingSpecs[modelID]
	return s, ok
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
	defer resp.Body.Close()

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

	models, specs, err := parseModelCatalog(body)
	if err != nil {
		return nil, err
	}
	if len(specs) > 0 {
		c.thinkingMu.Lock()
		c.thinkingSpecs = specs
		c.thinkingMu.Unlock()
	}
	if len(models) == 0 {
		return c.staticFallbackModels(), nil
	}
	return models, nil
}

func parseModelCatalog(body []byte) ([]provider.Model, map[string]ThinkingSpec, error) {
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
		return nil, nil, providerhttp.Broken(ProviderName)
	}

	var rawItems []map[string]any
	for _, cat := range env.Data.Categories {
		rawItems = append(rawItems, cat.Models...)
	}
	rawItems = append(rawItems, env.Data.Models...)

	seen := map[string]bool{}
	specs := map[string]ThinkingSpec{}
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
		if ctxWin <= 0 {
			if def, ok := FallbackModels[id]; ok {
				ctxWin = def.Context
			} else {
				ctxWin = 256000
			}
		}

		maxOut := parseIntAny(item["max_tokens"])
		if maxOut <= 0 {
			maxOut = parseIntAny(item["max_output_tokens"])
		}
		if maxOut <= 0 && params != nil {
			maxOut = parseIntAny(params["max_tokens"])
		}
		if maxOut <= 0 {
			if def, ok := FallbackModels[id]; ok {
				maxOut = def.MaxOutput
			} else {
				maxOut = 64000
			}
		}

		if spec, ok := parseThinkingSpec(params); ok {
			specs[id] = spec
		}

		imageInput := "unsupported"
		if supportsVision(item, params, id) {
			imageInput = "supported"
		}

		credit := ""
		billingStatus := strings.ToLower(strings.TrimSpace(stringAny(item["billing_status"])))
		if effRate, ok := parseFloatAny(item["billing_effective_multiplier"]); ok {
			if billingStatus == "limited_free" || effRate == 0 {
				credit = "x0"
			} else {
				credit = fmt.Sprintf("x%g", effRate)
			}
		} else if rate, ok := parseFloatAny(item["billing_multiplier"]); ok {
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
			ToolCalling: "supported",
		})
	}

	// Ensure default_model is always included even if unlisted.
	if defID := strings.TrimSpace(env.Data.DefaultModel); defID != "" && !seen[defID] && providerhttp.ModelID(defID) {
		seen[defID] = true
		out = append(out, provider.Model{
			ID:          defID,
			Name:        "Raccoon Chat (默认)",
			Provider:    ProviderID,
			Scope:       "cn",
			UpstreamID:  defID,
			Context:     180000,
			MaxOutput:   80000,
			Source:      "upstream",
			Credit:      "x1",
			StreamOnly:  true,
			ImageInput:  "unsupported",
			ToolCalling: "supported",
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, specs, nil
}

func stringAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func supportsVision(item, params map[string]any, id string) bool {
	if b, ok := item["support_image"].(bool); ok {
		return b
	}
	if b, ok := item["vision"].(bool); ok {
		return b
	}
	if params != nil {
		if b, ok := params["support_image"].(bool); ok {
			return b
		}
		if b, ok := params["vision"].(bool); ok {
			return b
		}
		if mods, ok := params["input_modalities"].([]any); ok {
			for _, m := range mods {
				if strings.EqualFold(stringAny(m), "image") {
					return true
				}
			}
		}
	}
	if tags, ok := item["tags"].([]any); ok {
		for _, t := range tags {
			tl := strings.ToLower(stringAny(t))
			if strings.Contains(tl, "vision") || strings.Contains(tl, "视觉") || strings.Contains(tl, "多模态") || strings.Contains(tl, "image") {
				return true
			}
		}
	}
	if mods, ok := item["modalities"].([]any); ok {
		for _, m := range mods {
			if strings.EqualFold(stringAny(m), "image") {
				return true
			}
		}
	}
	if def, ok := FallbackModels[id]; ok {
		return def.Images
	}
	return false
}

func (c *Client) staticFallbackModels() []provider.Model {
	out := make([]provider.Model, 0, len(FallbackModels))
	for id, def := range FallbackModels {
		img := "unsupported"
		if def.Images {
			img = "supported"
		}
		credit := fmt.Sprintf("x%g", def.Rate)
		if def.Free {
			credit = "x0"
		}
		out = append(out, provider.Model{
			ID:          id,
			Name:        def.Name,
			Provider:    ProviderID,
			Scope:       "cn",
			UpstreamID:  id,
			Context:     def.Context,
			MaxOutput:   def.MaxOutput,
			Source:      "商汤小浣熊预置目录",
			Credit:      credit,
			StreamOnly:  true,
			ImageInput:  img,
			ToolCalling: "supported",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
