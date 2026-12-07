package kiro

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"codearts2api/internal/provider"
)

type modelRequestFieldsSchema struct {
	Properties struct {
		OutputConfig struct {
			Properties struct {
				Effort struct {
					Enum []string `json:"enum"`
				} `json:"effort"`
			} `json:"properties"`
		} `json:"output_config"`
		Reasoning struct {
			Properties struct {
				Effort struct {
					Enum []string `json:"enum"`
				} `json:"effort"`
			} `json:"properties"`
		} `json:"reasoning"`
	} `json:"properties"`
}

func declaredEffortLevels(raw []string) []string {
	var levels []string
	for _, value := range raw {
		switch value {
		case "low", "medium", "high", "xhigh", "max":
			if !slices.Contains(levels, value) {
				levels = append(levels, value)
			}
		}
	}
	return levels
}

func modelReasoningFromSchema(schema modelRequestFieldsSchema, checkedAt string) *provider.ReasoningCapability {
	outputLevels := declaredEffortLevels(schema.Properties.OutputConfig.Properties.Effort.Enum)
	reasoningLevels := declaredEffortLevels(schema.Properties.Reasoning.Properties.Effort.Enum)
	if len(outputLevels) > 0 && len(reasoningLevels) > 0 {
		// Mutually exclusive wire schemas; refuse to guess if a model declares both.
		return nil
	}
	var levels []string
	var reference string
	switch {
	case len(outputLevels) > 0:
		levels = outputLevels
		reference = provider.KiroOutputConfigEffortRef
	case len(reasoningLevels) > 0:
		levels = reasoningLevels
		reference = provider.KiroReasoningEffortRef
	default:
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
					Reference: reference,
					CheckedAt: checkedAt,
				},
			},
		},
	}
}

func (c *Client) Models(ctx context.Context, raw json.RawMessage) ([]provider.Model, error) {
	a, e := decode(raw)
	if e != nil {
		return nil, e
	}
	r, ok := c.Regions[a.Region]
	if !ok {
		return nil, invalid("region 无效")
	}
	catalog := r.Catalog
	if a.APIKey != "" {
		// API keys use the regional Q service, not the OAuth metadata host.
		catalog = r.Runtime
	}
	checkedAt := time.Now().UTC().Format(time.DateOnly)
	out := map[string]provider.Model{}
	next := ""
	seen := map[string]bool{}
	for page := 0; page < 20; page++ {
		body := map[string]any{"origin": "AI_EDITOR"}
		if a.ProfileARN != "" {
			body["profileArn"] = a.ProfileARN
		}
		if next != "" {
			body["nextToken"] = next
		}
		resp, e := c.request(ctx, http.MethodPost, catalog+"/", a, "AmazonCodeWhispererService.ListAvailableModels", body)
		if e != nil {
			return nil, e
		}
		o, e := readJSON(resp)
		if e != nil {
			return nil, e
		}
		var models []struct {
			ID     string `json:"modelId"`
			Name   string `json:"modelName"`
			Limits struct {
				Input  int `json:"maxInputTokens"`
				Output int `json:"maxOutputTokens"`
			} `json:"tokenLimits"`
			Schema modelRequestFieldsSchema `json:"additionalModelRequestFieldsSchema"`
		}
		if json.Unmarshal(o["models"], &models) != nil {
			return nil, broken()
		}
		for _, m := range models {
			if m.ID == "" || len(m.ID) > 200 || strings.ContainsAny(m.ID, "/\r\n\x00") || m.Limits.Input < 0 || m.Limits.Output < 0 {
				continue
			}
			if m.Name == "" {
				m.Name = m.ID
			}
			out[m.ID] = provider.Model{
				ID:         m.ID,
				Name:       m.Name,
				Context:    m.Limits.Input,
				MaxOutput:  m.Limits.Output,
				Provider:   provider.Kiro,
				Scope:      a.Region,
				UpstreamID: m.ID,
				Source:     "Kiro",
				StreamOnly: true,
				Reasoning:  modelReasoningFromSchema(m.Schema, checkedAt),
			}
		}
		next = field(o, "nextToken")
		if next == "" {
			result := make([]provider.Model, 0, len(out))
			for _, m := range out {
				result = append(result, m)
			}
			sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
			return result, nil
		}
		if seen[next] || len(next) > 32768 {
			return nil, broken()
		}
		seen[next] = true
	}
	return nil, broken()
}
